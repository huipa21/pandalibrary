// Package uploads owns the per-user upload policy, the immutable upload ledger
// and the review queue that sits between a reader submission and the importer.
package uploads

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"pandalibrary/internal/bookheap"
	"pandalibrary/internal/catalog"
	"pandalibrary/internal/messages"
)

// SettingsKey is the server_settings row holding the upload policy.
const SettingsKey = "upload.limits.v1"

// Review statuses used by the Uploads history list.
const (
	StatusPending   = "pending_review"
	StatusImporting = "importing"
	StatusImported  = "imported"
	StatusRejected  = "rejected"
	StatusFailed    = "failed"
	StatusDuplicate = "duplicate"
	StatusReceived  = "received"
	StatusDeleted   = "deleted"
)

const (
	hourMillis     = int64(time.Hour / time.Millisecond)
	sixHourMillis  = int64(6 * time.Hour / time.Millisecond)
	mebibyte       = int64(1024 * 1024)
	maxLimitBooks  = 100000
	maxLimitSizeMB = 10_000_000
)

// WindowLimit is one sliding-window allowance. Bytes travel as MiB.
type WindowLimit struct {
	Books   int   `json:"books"`
	SizeMiB int64 `json:"size_mib"`
}

// ScopeLimits holds the short and medium windows for one upload scope.
type ScopeLimits struct {
	Hour    WindowLimit `json:"hour"`
	SixHour WindowLimit `json:"six_hour"`
}

// Limits is the complete upload policy.
type Limits struct {
	Version          int         `json:"version"`
	Public           ScopeLimits `json:"public"`
	Personal         ScopeLimits `json:"personal"`
	PendingReviewMax int         `json:"pending_review_max"`
}

// DefaultLimits returns the shipped policy.
func DefaultLimits() Limits {
	return Limits{
		Version: 1,
		Public: ScopeLimits{
			Hour:    WindowLimit{Books: 10, SizeMiB: 200},
			SixHour: WindowLimit{Books: 30, SizeMiB: 500},
		},
		Personal: ScopeLimits{
			Hour:    WindowLimit{Books: 10, SizeMiB: 200},
			SixHour: WindowLimit{Books: 30, SizeMiB: 500},
		},
		PendingReviewMax: 10,
	}
}

// LimitError reports a refused upload with the numbers the UI needs.
type LimitError struct {
	Scope      string
	Window     string
	Limit      int64
	Used       int64
	Requested  int64
	RetryAfter int64
}

func (e *LimitError) Error() string {
	return fmt.Sprintf("upload limit exceeded for %s %s: used %d of %d", e.Scope, e.Window, e.Used, e.Limit)
}

// UploadLimit exposes the structured details to the HTTP layer.
func (e *LimitError) UploadLimit() (scope, window string, limit, used, requested, retryAfter int64) {
	return e.Scope, e.Window, e.Limit, e.Used, e.Requested, e.RetryAfter
}

// Service implements bookheap.Policy and bookheap.Notifier.
type Service struct {
	writer *sql.DB
	reader *sql.DB
	msgs   *messages.Service
	now    func() time.Time
}

var (
	_ bookheap.Policy   = (*Service)(nil)
	_ bookheap.Notifier = (*Service)(nil)
)

// New returns a Service.
func New(writer, reader *sql.DB, msgs *messages.Service) (*Service, error) {
	if writer == nil || reader == nil {
		return nil, errors.New("uploads requires a writer and a reader database")
	}
	if msgs == nil {
		return nil, errors.New("uploads requires a message service")
	}
	return &Service{writer: writer, reader: reader, msgs: msgs, now: time.Now}, nil
}

// GetLimits returns the stored policy, falling back to defaults when the row is
// absent or unreadable.
func (s *Service) GetLimits(ctx context.Context) Limits {
	var value string
	err := s.reader.QueryRowContext(ctx, `SELECT value FROM server_settings WHERE key = ?`, SettingsKey).Scan(&value)
	if err != nil {
		return DefaultLimits()
	}
	var limits Limits
	if err := json.Unmarshal([]byte(value), &limits); err != nil {
		return DefaultLimits()
	}
	if err := validateLimits(limits); err != nil {
		return DefaultLimits()
	}
	limits.Version = 1
	return limits
}

// UpdateLimits stores a validated policy. Only administrators may change it.
func (s *Service) UpdateLimits(ctx context.Context, viewer catalog.Viewer, limits Limits) (Limits, error) {
	if !viewer.IsAdmin || viewer.UserID < 1 {
		return Limits{}, catalog.ErrForbidden
	}
	limits.Version = 1
	if err := validateLimits(limits); err != nil {
		return Limits{}, err
	}
	encoded, err := json.Marshal(limits)
	if err != nil {
		return Limits{}, fmt.Errorf("encode upload limits: %w", err)
	}
	_, err = s.writer.ExecContext(ctx,
		`INSERT INTO server_settings (key, value, updated_at) VALUES (?, ?, ?)
		 ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		SettingsKey, string(encoded), s.now().UnixMilli())
	if err != nil {
		return Limits{}, fmt.Errorf("store upload limits: %w", err)
	}
	return limits, nil
}

func validateLimits(limits Limits) error {
	for _, scope := range []struct {
		name  string
		value ScopeLimits
	}{{"public", limits.Public}, {"personal", limits.Personal}} {
		for _, window := range []struct {
			name  string
			value WindowLimit
		}{{"hour", scope.value.Hour}, {"six_hour", scope.value.SixHour}} {
			if window.value.Books < 1 || window.value.Books > maxLimitBooks {
				return fmt.Errorf("%w: %s %s book limit must be between 1 and %d", catalog.ErrInvalid, scope.name, window.name, maxLimitBooks)
			}
			if window.value.SizeMiB < 1 || window.value.SizeMiB > maxLimitSizeMB {
				return fmt.Errorf("%w: %s %s size limit must be between 1 and %d MiB", catalog.ErrInvalid, scope.name, window.name, maxLimitSizeMB)
			}
		}
		if scope.value.SixHour.Books < scope.value.Hour.Books {
			return fmt.Errorf("%w: the six-hour %s book limit cannot be lower than the hourly limit", catalog.ErrInvalid, scope.name)
		}
		if scope.value.SixHour.SizeMiB < scope.value.Hour.SizeMiB {
			return fmt.Errorf("%w: the six-hour %s size limit cannot be lower than the hourly limit", catalog.ErrInvalid, scope.name)
		}
	}
	if limits.PendingReviewMax < 1 || limits.PendingReviewMax > 100 {
		return fmt.Errorf("%w: the pending review limit must be between 1 and 100", catalog.ErrInvalid)
	}
	return nil
}

// Check enforces the sliding windows and pending-review cap. Administrators are
// exempt. It runs inside the caller's transaction so a concurrent upload cannot
// slip past the count.
func (s *Service) Check(ctx context.Context, tx *sql.Tx, viewer catalog.Viewer, scope bookheap.Scope, sizeBytes int64) error {
	if viewer.IsAdmin || viewer.UserID < 1 || sizeBytes < 0 {
		return nil
	}
	limits, err := readLimitsTx(ctx, tx)
	if err != nil {
		return err
	}
	scopeName := string(scope)
	scopeLimits := limits.Public
	if scope == bookheap.ScopePersonal {
		scopeLimits = limits.Personal
	}
	now := s.now().UnixMilli()
	for _, window := range []struct {
		name   string
		millis int64
		limit  WindowLimit
	}{{"hour", hourMillis, scopeLimits.Hour}, {"six_hour", sixHourMillis, scopeLimits.SixHour}} {
		var count, used, oldest sql.NullInt64
		err := tx.QueryRowContext(ctx,
			`SELECT count(*), COALESCE(sum(size_bytes), 0), min(created_at) FROM upload_events
			 WHERE user_id = ? AND scope = ? AND created_at >= ?`,
			viewer.UserID, scopeName, now-window.millis).Scan(&count, &used, &oldest)
		if err != nil {
			return fmt.Errorf("read upload window: %w", err)
		}
		if count.Int64+1 > int64(window.limit.Books) {
			return &LimitError{Scope: scopeName, Window: window.name, Limit: int64(window.limit.Books),
				Used: count.Int64, Requested: 1, RetryAfter: retryAfter(now, oldest, window.millis)}
		}
		limitBytes := window.limit.SizeMiB * mebibyte
		if used.Int64+sizeBytes > limitBytes {
			return &LimitError{Scope: scopeName, Window: window.name, Limit: limitBytes,
				Used: used.Int64, Requested: sizeBytes, RetryAfter: retryAfter(now, oldest, window.millis)}
		}
	}
	if scope == bookheap.ScopePublic {
		var pending int64
		if err := tx.QueryRowContext(ctx,
			`SELECT count(*) FROM bookheap_items WHERE approval_state = 'pending_review' AND added_by = ?`,
			viewer.UserID).Scan(&pending); err != nil {
			return fmt.Errorf("count pending submissions: %w", err)
		}
		if pending >= int64(limits.PendingReviewMax) {
			return &LimitError{Scope: scopeName, Window: "pending", Limit: int64(limits.PendingReviewMax),
				Used: pending, Requested: 1}
		}
	}
	return nil
}

func retryAfter(now int64, oldest sql.NullInt64, windowMillis int64) int64 {
	if !oldest.Valid {
		return 0
	}
	remaining := oldest.Int64 + windowMillis - now
	if remaining <= 0 {
		return 0
	}
	return (remaining + 999) / 1000
}

// Record appends one accepted upload to the immutable ledger, snapshotting the
// title, file name and review state so history survives the sandbox row being
// consumed.
func (s *Service) Record(ctx context.Context, tx *sql.Tx, userID int64, scope bookheap.Scope, sizeBytes, itemID int64) error {
	_, err := tx.ExecContext(ctx,
		`INSERT INTO upload_events (user_id, scope, size_bytes, item_id, created_at, title, file_name, approval_state, reviewed_by, reviewed_at)
		 SELECT ?, ?, ?, ?, ?, COALESCE(title, ''), COALESCE(file_name, ''), approval_state, approved_by, approved_at
		 FROM bookheap_items WHERE id = ?`,
		userID, string(scope), sizeBytes, itemID, s.now().UnixMilli(), itemID)
	if err != nil {
		return fmt.Errorf("record upload: %w", err)
	}
	return nil
}

// RecordReview snapshots a review outcome on the upload ledger. The heap row
// is deleted after a successful import, so the ledger must carry the state.
func (s *Service) RecordReview(ctx context.Context, itemID int64, state string, reviewerID, reviewedAt *int64) error {
	_, err := s.writer.ExecContext(ctx,
		`UPDATE upload_events SET approval_state = ?, reviewed_by = ?, reviewed_at = ? WHERE item_id = ?`,
		state, reviewerID, reviewedAt, itemID)
	if err != nil {
		return fmt.Errorf("record upload review: %w", err)
	}
	return nil
}

// RecordReviewForJob snapshots a review outcome for an event already bound to
// an import job, where the heap row may no longer be addressable by item ID.
func (s *Service) RecordReviewForJob(ctx context.Context, importJobID int64, state string, reviewerID, reviewedAt *int64) error {
	_, err := s.writer.ExecContext(ctx,
		`UPDATE upload_events SET approval_state = ?, reviewed_by = ?, reviewed_at = ? WHERE import_job_id = ?`,
		state, reviewerID, reviewedAt, importJobID)
	if err != nil {
		return fmt.Errorf("record upload review: %w", err)
	}
	return nil
}

// BindJob links the ledger entry to the import job that consumed it.
func (s *Service) BindJob(ctx context.Context, tx *sql.Tx, itemID, jobID int64) error {
	if _, err := tx.ExecContext(ctx, `UPDATE upload_events SET import_job_id = ? WHERE item_id = ?`, jobID, itemID); err != nil {
		return fmt.Errorf("bind upload job: %w", err)
	}
	return nil
}

// SubmissionApproved notifies the submitter inside the importer transaction.
func (s *Service) SubmissionApproved(ctx context.Context, tx *sql.Tx, itemID, submitterID, bookID int64, title string) error {
	entityID := bookID
	return s.msgs.NotifyUser(ctx, tx, submitterID, messages.CreateInput{
		Event:      messages.EventSubmissionApproved,
		Title:      "Submission Approved",
		Body:       fmt.Sprintf("\"%s\" was added to the public library.", title),
		EntityKind: "book",
		EntityID:   &entityID,
	})
}

// NotifySubmissionPending reminds every administrator that a new submission is
// waiting in the review queue.
func (s *Service) NotifySubmissionPending(ctx context.Context, itemID, submitterID int64, title, submitter string) error {
	entityID := itemID
	return s.msgs.NotifyAdmins(ctx, nil, messages.CreateInput{
		Event:      messages.EventSubmissionPending,
		Title:      "New Submission Pending Review",
		Body:       fmt.Sprintf("%s submitted \"%s\".", submitter, title),
		EntityKind: "submission",
		EntityID:   &entityID,
	})
}

// NotifySubmissionRejected tells the submitter why their submission was refused.
func (s *Service) NotifySubmissionRejected(ctx context.Context, itemID, submitterID int64, title, reason string) error {
	entityID := itemID
	return s.msgs.NotifyUser(ctx, nil, submitterID, messages.CreateInput{
		Event:      messages.EventSubmissionRejected,
		Title:      "Submission Rejected",
		Body:       fmt.Sprintf("\"%s\" was not added to the public library: %s", title, reason),
		EntityKind: "submission",
		EntityID:   &entityID,
	})
}

// Event is one row of the Uploads history.
type Event struct {
	ID           int64     `json:"id"`
	UserID       int64     `json:"user_id"`
	Username     string    `json:"username"`
	Scope        string    `json:"scope"`
	Status       string    `json:"status"`
	Title        string    `json:"title"`
	FileName     string    `json:"file_name"`
	SizeBytes    int64     `json:"size_bytes"`
	SubmissionID *int64    `json:"submission_id"`
	ImportJobID  *int64    `json:"import_job_id"`
	BookID       *int64    `json:"book_id"`
	CreatedAt    time.Time `json:"created_at"`
	// ApprovalState is the raw approval_state: pending_review / approving /
	// rejected / legacy, empty when the event has no submission row.
	ApprovalState string `json:"approval_state"`
	// ReviewedBy is the reviewer's username, empty when unknown.
	ReviewedBy string `json:"reviewed_by"`
	// ReviewedAt is the review time, null when no record exists.
	ReviewedAt *time.Time `json:"reviewed_at"`
}

// EventPage is a cursor page of history rows.
type EventPage struct {
	Items      []Event `json:"items"`
	NextCursor *string `json:"next_cursor"`
}

// History lists every accepted upload for administrators.
func (s *Service) History(ctx context.Context, viewer catalog.Viewer, query string, limit int, cursor int64) (EventPage, error) {
	page := EventPage{Items: []Event{}}
	if !viewer.IsAdmin || viewer.UserID < 1 {
		return page, catalog.ErrForbidden
	}
	if limit < 1 {
		limit = 50
	}
	if limit > 100 {
		limit = 100
	}
	if cursor < 0 {
		return page, fmt.Errorf("%w: cursor is invalid", catalog.ErrInvalid)
	}
	rows, err := s.reader.QueryContext(ctx,
		`SELECT e.id, e.user_id, COALESCE(u.username, ''), e.scope, e.title, e.file_name, e.size_bytes,
		        e.created_at, e.item_id, e.import_job_id,
		        i.status,
		        COALESCE(NULLIF(e.approval_state, ''), i.approval_state),
		        j.status, j.book_id,
		        COALESCE(a.username, ''),
		        CASE WHEN e.approval_state <> '' THEN e.reviewed_at ELSE i.approved_at END
		 FROM upload_events e
		 LEFT JOIN users u ON u.id = e.user_id
		 LEFT JOIN bookheap_items i ON i.id = e.item_id
		 LEFT JOIN import_jobs j ON j.id = e.import_job_id
		 LEFT JOIN users a ON a.id = CASE WHEN e.approval_state <> '' THEN e.reviewed_by ELSE i.approved_by END
		 WHERE (? = 0 OR e.id < ?)
		   AND (? = '' OR instr(lower(e.title), lower(?)) > 0 OR instr(lower(e.file_name), lower(?)) > 0)
		 ORDER BY e.id DESC LIMIT ?`,
		cursor, cursor, query, query, query, limit+1)
	if err != nil {
		return page, fmt.Errorf("list upload history: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			event                           Event
			createdAt                       int64
			itemID, jobID, bookID           sql.NullInt64
			itemStatus, approval, jobStatus sql.NullString
			reviewer                        string
			approvedAt                      sql.NullInt64
		)
		if err := rows.Scan(&event.ID, &event.UserID, &event.Username, &event.Scope, &event.Title,
			&event.FileName, &event.SizeBytes, &createdAt, &itemID, &jobID,
			&itemStatus, &approval, &jobStatus, &bookID, &reviewer, &approvedAt); err != nil {
			return page, fmt.Errorf("scan upload history: %w", err)
		}
		event.CreatedAt = time.UnixMilli(createdAt).UTC()
		event.SubmissionID = nullPtr(itemID)
		event.ImportJobID = nullPtr(jobID)
		event.BookID = nullPtr(bookID)
		if approval.Valid {
			state := approval.String
			// A pending submission with no heap row left was discarded before it
			// could be imported, so the snapshot is terminal rather than pending.
			if state == bookheap.ApprovalPending && !itemStatus.Valid {
				state = bookheap.ReviewDeleted
			}
			event.ApprovalState = state
			event.ReviewedBy = reviewer
			if approvedAt.Valid {
				reviewedAt := time.UnixMilli(approvedAt.Int64).UTC()
				event.ReviewedAt = &reviewedAt
			}
			approval = sql.NullString{String: state, Valid: true}
		}
		event.Status = deriveStatus(itemStatus, approval, jobStatus)
		page.Items = append(page.Items, event)
	}
	if err := rows.Err(); err != nil {
		return page, fmt.Errorf("list upload history: %w", err)
	}
	if len(page.Items) > limit {
		page.Items = page.Items[:limit]
		next := strconv.FormatInt(page.Items[len(page.Items)-1].ID, 10)
		page.NextCursor = &next
	}
	return page, nil
}

func deriveStatus(itemStatus, approval, jobStatus sql.NullString) string {
	if jobStatus.Valid {
		switch jobStatus.String {
		case "imported":
			return StatusImported
		case "failed":
			return StatusFailed
		case "duplicate":
			return StatusDuplicate
		case "pending", "processing":
			return StatusImporting
		}
	}
	if approval.Valid {
		switch approval.String {
		case bookheap.ApprovalRejected:
			return StatusRejected
		case bookheap.ReviewDeleted:
			return StatusDeleted
		case bookheap.ApprovalApproving:
			// A successful import deletes the heap row, so a missing item row
			// means the approving snapshot reached the library.
			if !itemStatus.Valid {
				return StatusImported
			}
			return StatusPending
		case bookheap.ApprovalPending:
			return StatusPending
		}
	}
	if itemStatus.Valid {
		switch itemStatus.String {
		case bookheap.StatusQueued, bookheap.StatusImporting:
			return StatusImporting
		case bookheap.StatusFailed:
			return StatusFailed
		case bookheap.StatusDuplicate:
			return StatusDuplicate
		}
	}
	return StatusReceived
}

func nullPtr(value sql.NullInt64) *int64 {
	if !value.Valid {
		return nil
	}
	converted := value.Int64
	return &converted
}

func readLimitsTx(ctx context.Context, tx *sql.Tx) (Limits, error) {
	var value string
	err := tx.QueryRowContext(ctx, `SELECT value FROM server_settings WHERE key = ?`, SettingsKey).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultLimits(), nil
	}
	if err != nil {
		return Limits{}, fmt.Errorf("read upload limits: %w", err)
	}
	var limits Limits
	if json.Unmarshal([]byte(value), &limits) != nil {
		return DefaultLimits(), nil
	}
	if validateLimits(limits) != nil {
		return DefaultLimits(), nil
	}
	return limits, nil
}
