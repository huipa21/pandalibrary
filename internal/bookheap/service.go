package bookheap

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"pandalibrary/internal/blobstore"
	"pandalibrary/internal/catalog"
	"pandalibrary/internal/db/sqlc"
	"pandalibrary/internal/extract"
	"pandalibrary/internal/importer"
)

var (
	// ErrStopped reports that the service is shutting down.
	ErrStopped = errors.New("bookheap is stopping")
	// ErrUnsupported reports an upload whose content is not a supported, readable ebook.
	ErrUnsupported = errors.New("unsupported or corrupt ebook format")
	// ErrTooLarge reports an upload that exceeds the configured size limit.
	ErrTooLarge = errors.New("upload exceeds the size limit")
)

// DuplicateError reports an upload whose SHA-256 matches a library file or a heap item.
// Exactly one of BookID and ItemID is non-zero. BookTitle and LibraryName are
// display hints for the library case and may be empty.
type DuplicateError struct {
	BookID      int64
	ItemID      int64
	BookTitle   string
	LibraryName string
}

func (e *DuplicateError) Error() string {
	if e.BookID != 0 {
		if e.BookTitle != "" {
			return fmt.Sprintf("duplicate of library book %q", e.BookTitle)
		}
		return fmt.Sprintf("duplicate of library book %d", e.BookID)
	}
	return fmt.Sprintf("duplicate of bookheap item %d", e.ItemID)
}

// Item statuses.
const (
	StatusReady     = "ready"
	StatusDuplicate = "duplicate"
	StatusInvalid   = "invalid"
	StatusQueued    = "queued"
	StatusImporting = "importing"
	StatusFailed    = "failed"
)

// Approval states for heap items. Personal and administrator uploads are
// 'legacy' (never reviewed); reader submissions arrive as 'pending_review'.
// A successful review deletes the row, so there is no persisted 'approved'
// state; 'approving' marks an in-flight import and guards concurrent reviews.
const (
	ApprovalLegacy    = "legacy"
	ApprovalPending   = "pending_review"
	ApprovalApproving = "approving"
	ApprovalRejected  = "rejected"
)

// Policy enforces the per-user upload windows on accepted uploads and records
// each accepted upload in the immutable ledger.
type Policy interface {
	Check(ctx context.Context, tx *sql.Tx, viewer catalog.Viewer, scope Scope, sizeBytes int64) error
	Record(ctx context.Context, tx *sql.Tx, userID int64, scope Scope, sizeBytes, itemID int64) error
}

// Notifier records review outcomes for a submission's submitter.
type Notifier interface {
	SubmissionApproved(ctx context.Context, tx *sql.Tx, itemID, submitterID, bookID int64, title string) error
}

// PendingNotifier records that a publication request entered the review queue.
// It is optional and independent of the review-outcome Notifier.
type PendingNotifier interface {
	SubmissionPending(ctx context.Context, itemID, submitterID int64, title, submitter string) error
}

// jobBinder is an optional half of Policy that links a queued import to the
// upload ledger entry.
type jobBinder interface {
	BindJob(ctx context.Context, tx *sql.Tx, itemID, jobID int64) error
}

// reviewRecorder is an optional half of Policy that snapshots review outcomes
// on the upload ledger, which outlives the heap row.
type reviewRecorder interface {
	RecordReview(ctx context.Context, itemID int64, state string, reviewerID, reviewedAt *int64) error
	RecordReviewForJob(ctx context.Context, importJobID int64, state string, reviewerID, reviewedAt *int64) error
}

func (s *Service) recordReview(ctx context.Context, itemID int64, state string, reviewerID, reviewedAt *int64) {
	recorder, ok := s.policy.(reviewRecorder)
	if !ok {
		return
	}
	if err := recorder.RecordReview(ctx, itemID, state, reviewerID, reviewedAt); err != nil {
		s.logger.Error("record upload review", "item_id", itemID, "state", state, "error", s.safeError(err))
	}
}

func (s *Service) recordReviewForJob(ctx context.Context, importJobID int64, state string, reviewerID, reviewedAt *int64) {
	recorder, ok := s.policy.(reviewRecorder)
	if !ok {
		return
	}
	if err := recorder.RecordReviewForJob(ctx, importJobID, state, reviewerID, reviewedAt); err != nil {
		s.logger.Error("record upload review", "import_job_id", importJobID, "state", state, "error", s.safeError(err))
	}
}

// Options configures a Service.
type Options struct {
	SnapshotGate *sync.RWMutex
	Writer       *sql.DB
	Reader       *sql.DB
	Blobs        *blobstore.Store
	Dir          string
	MaxBytes     int64
	Logger       *slog.Logger
	// Importer and Catalog enable assignment; both are optional for heap-only use.
	Importer *importer.Service
	Catalog  *catalog.Service
	// Quota enforces private-shelf limits for personal uploads and assignments.
	Quota Quota
	// Policy enforces upload windows and writes the upload ledger when set.
	Policy Policy
	// Notifier receives review outcomes for approved submissions.
	Notifier Notifier
	// PendingNotifier receives newly queued publication submissions.
	PendingNotifier PendingNotifier
}

// Service owns the heap folder, its index rows and the background scan.
type Service struct {
	snapshotGate    *sync.RWMutex
	writer          *sql.DB
	reader          *sql.DB
	blobs           *blobstore.Store
	dir             string
	maxBytes        int64
	logger          *slog.Logger
	registry        *extract.Registry
	importer        *importer.Service
	catalog         *catalog.Service
	quota           Quota
	policy          Policy
	notifier        Notifier
	pendingNotifier PendingNotifier

	// assigned remembers the heap file staged for each job queued by this process so
	// completion can confirm it removes the same file (os.SameFile).
	assignMu sync.Mutex
	assigned map[int64]fs.FileInfo

	// commitMu serializes duplicate checks, file naming, renames, row writes and
	// deletions so concurrent uploads, scans and deletes see a consistent heap.
	// Acquire it before any writer transaction, never while holding one.
	commitMu sync.Mutex

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	scanMu  sync.Mutex
	scan    *Scan
	nextID  int64
	stopped bool

	// now and settle are replaceable in tests.
	now    func() time.Time
	settle time.Duration
}

// New validates options, creates the heap directory and returns a Service.
func New(options Options) (*Service, error) {
	if options.Writer == nil || options.Reader == nil || options.Blobs == nil || options.Dir == "" ||
		options.MaxBytes <= 0 || options.Logger == nil {
		return nil, errors.New("bookheap requires databases, blob storage, a directory, a positive size limit and a logger")
	}
	dir, err := filepath.Abs(options.Dir)
	if err != nil {
		return nil, fmt.Errorf("resolve bookheap directory: %w", err)
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("create bookheap directory: %w", err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		return nil, fmt.Errorf("inspect bookheap directory: %w", err)
	}
	if !info.IsDir() {
		return nil, errors.New("bookheap path is not a directory")
	}
	registry, err := importer.NewRegistry()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	service := &Service{
		snapshotGate: options.SnapshotGate,
		writer:       options.Writer, reader: options.Reader, blobs: options.Blobs, dir: dir,
		maxBytes: options.MaxBytes, logger: options.Logger, registry: registry,
		importer: options.Importer, catalog: options.Catalog, quota: options.Quota,
		policy: options.Policy, notifier: options.Notifier, pendingNotifier: options.PendingNotifier,
		ctx: ctx, cancel: cancel, now: time.Now, settle: 10 * time.Second,
	}
	if options.Importer != nil {
		if err := options.Importer.SetHook(ImportSource, assignHook{service: service}); err != nil {
			cancel()
			return nil, fmt.Errorf("register bookheap import hook: %w", err)
		}
		// Attach decisions queue on the plain upload source; their occasional
		// heap rows are only ever cleaned up, never assigned.
		if err := options.Importer.SetHook(uploadSource, cleanupHook{service: service}); err != nil {
			cancel()
			return nil, fmt.Errorf("register upload cleanup hook: %w", err)
		}
	}
	return service, nil
}

// Dir returns the absolute heap directory.
func (s *Service) Dir() string { return s.dir }

// Close cancels a running scan and waits for background work to finish.
// It is safe to call more than once.
func (s *Service) Close(ctx context.Context) error {
	s.scanMu.Lock()
	s.stopped = true
	s.scanMu.Unlock()
	s.cancel()
	done := make(chan struct{})
	go func() { s.wg.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("stop bookheap: %w", ctx.Err())
	}
}

func (s *Service) isStopped() bool {
	s.scanMu.Lock()
	defer s.scanMu.Unlock()
	return s.stopped
}

func checkAdmin(viewer catalog.Viewer) error {
	if !viewer.IsAdmin || viewer.UserID < 1 {
		return catalog.ErrForbidden
	}
	return nil
}

// checkUpload allows administrators and users who own or edit at least one live
// public library. It backs every viewer-facing bookheap operation except scans.
func (s *Service) checkUpload(ctx context.Context, viewer catalog.Viewer) error {
	if viewer.UserID < 1 {
		return catalog.ErrForbidden
	}
	if viewer.IsAdmin {
		return nil
	}
	if s.catalog == nil {
		return catalog.ErrForbidden
	}
	allowed, err := s.catalog.CanUploadPublicLibrary(ctx, viewer)
	if err != nil {
		return err
	}
	if !allowed {
		return catalog.ErrForbidden
	}
	return nil
}

// uploaderScope returns the uploader filter for viewer queries and whether that
// viewer may also see legacy rows with no uploader. Legacy rows belong to the
// shared public heap, so only administrators browsing the public scope see them;
// the personal scope always filters strictly by uploader.
func uploaderScope(viewer catalog.Viewer, scope Scope) (sql.NullInt64, int64) {
	includeLegacy := int64(0)
	if scope == ScopePublic && viewer.IsAdmin {
		includeLegacy = 1
	}
	return nullID(viewer.UserID), includeLegacy
}

func boolFlag(value bool) int64 {
	if value {
		return 1
	}
	return 0
}

// Item is the public HeapItem DTO. Arrays are never null.
type Item struct {
	ID                int64    `json:"id"`
	FileName          string   `json:"file_name"`
	RelPath           string   `json:"rel_path"`
	Format            *string  `json:"format"`
	SizeBytes         int64    `json:"size_bytes"`
	SHA256            *string  `json:"sha256"`
	Title             string   `json:"title"`
	Authors           []string `json:"authors"`
	Language          *string  `json:"language"`
	Series            *string  `json:"series"`
	SeriesIndex       *float64 `json:"series_index"`
	HasCover          bool     `json:"has_cover"`
	CoverURL          *string  `json:"cover_url"`
	Source            string   `json:"source"`
	Status            string   `json:"status"`
	Error             *string  `json:"error"`
	DuplicateOfBookID *int64   `json:"duplicate_of_book_id"`
	DuplicateOfItemID *int64   `json:"duplicate_of_item_id"`
	// DuplicateOfTitle and DuplicateOfSubmitter label the identical partner:
	// its title (file name when blank) and username (empty when unknown).
	DuplicateOfTitle     string    `json:"duplicate_of_title"`
	DuplicateOfSubmitter string    `json:"duplicate_of_submitter"`
	TargetLibraryID      *int64    `json:"target_library_id"`
	TargetShelfIDs       []int64   `json:"target_shelf_ids"`
	ImportJobID          *int64    `json:"import_job_id"`
	DecisionState        string    `json:"decision_state"`
	ProposedBookIDs      []int64   `json:"proposed_book_ids"`
	AddedBy              *int64    `json:"added_by"`
	Submitter            *string   `json:"submitter"`
	ApprovalState        string    `json:"approval_state"`
	ApprovedBy           *int64    `json:"approved_by"`
	ApprovedAt           *int64    `json:"approved_at"`
	RejectedReason       *string   `json:"rejected_reason"`
	CreatedAt            time.Time `json:"created_at"`
	UpdatedAt            time.Time `json:"updated_at"`
}

func itemDTO(row sqlc.BookheapItem) Item {
	item := Item{
		ID: row.ID, FileName: row.FileName, RelPath: row.RelPath, Format: nullString(row.Format),
		SizeBytes: row.SizeBytes, SHA256: nullString(row.Sha256), Title: row.Title, Authors: []string{},
		Language: nullString(row.Language), Series: nullString(row.Series), HasCover: row.CoverSha256.Valid,
		Source: row.Source, Status: row.Status, Error: nullString(row.Error),
		DuplicateOfBookID: nullInt(row.DuplicateOfBookID), DuplicateOfItemID: nullInt(row.DuplicateOfItemID),
		TargetLibraryID: nullInt(row.TargetLibraryID), TargetShelfIDs: []int64{}, ImportJobID: nullInt(row.ImportJobID),
		DecisionState: row.DecisionState, ProposedBookIDs: []int64{},
		AddedBy: nullInt(row.AddedBy), ApprovalState: row.ApprovalState, ApprovedBy: nullInt(row.ApprovedBy),
		ApprovedAt: nullInt(row.ApprovedAt), RejectedReason: nullString(row.RejectedReason),
		CreatedAt: time.UnixMilli(row.CreatedAt).UTC(), UpdatedAt: time.UnixMilli(row.UpdatedAt).UTC(),
	}
	if row.SeriesIndex.Valid {
		value := row.SeriesIndex.Float64
		item.SeriesIndex = &value
	}
	if item.HasCover && row.Visibility != "private" {
		url := "/api/v1/admin/uploads/submissions/" + strconv.FormatInt(row.ID, 10) + "/cover"
		item.CoverURL = &url
	}
	var authors []string
	if json.Unmarshal([]byte(row.Authors), &authors) == nil && authors != nil {
		item.Authors = authors
	}
	var shelves []int64
	if json.Unmarshal([]byte(row.TargetShelfIds), &shelves) == nil && shelves != nil {
		item.TargetShelfIDs = shelves
	}
	var proposed []int64
	if json.Unmarshal([]byte(row.ProposedBookIds), &proposed) == nil && proposed != nil {
		item.ProposedBookIDs = proposed
	}
	return item
}

func nullString(value sql.NullString) *string {
	if !value.Valid {
		return nil
	}
	return &value.String
}

func nullInt(value sql.NullInt64) *int64 {
	if !value.Valid {
		return nil
	}
	return &value.Int64
}

func text(value string) sql.NullString { return sql.NullString{String: value, Valid: value != ""} }
func nullID(value int64) sql.NullInt64 { return sql.NullInt64{Int64: value, Valid: value != 0} }

// safeError returns a bounded, single-line message without server paths.
func (s *Service) safeError(err error) string {
	message := strings.ReplaceAll(err.Error(), s.dir, "[bookheap]")
	message = strings.ReplaceAll(message, filepath.ToSlash(s.dir), "[bookheap]")
	message = strings.Map(func(char rune) rune {
		if unicode.IsControl(char) {
			return ' '
		}
		return char
	}, message)
	if len(message) > 512 {
		message = strings.ToValidUTF8(message[:512], "")
	}
	return message
}
