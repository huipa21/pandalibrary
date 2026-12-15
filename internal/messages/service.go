// Package messages stores the persistent in-app notification center for system
// events such as submission review outcomes.
//
// Every message is addressed to explicit recipients through message_recipients,
// which also records when each recipient read it. Messages are never edited, so
// the stored title and body survive the deletion of the entity they refer to.
package messages

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"pandalibrary/internal/catalog"
	"pandalibrary/internal/db"
)

// Message kinds and system events. The notification center only carries system
// events; there is no administrator broadcast.
const (
	KindSystem = "system"

	EventSubmissionPending  = "submission_pending"
	EventSubmissionApproved = "submission_approved"
	EventSubmissionRejected = "submission_rejected"
	EventImportFailed       = "import_failed"
	EventBackupFailed       = "backup_failed"
	EventRoleChanged        = "role_changed"
)

// maxDeleteMany is the largest batch DeleteMany accepts.
const maxDeleteMany = 500

// Message is one notification as seen by a recipient.
type Message struct {
	ID         int64      `json:"id"`
	Kind       string     `json:"kind"`
	Event      string     `json:"event"`
	Title      string     `json:"title"`
	Body       string     `json:"body"`
	EntityKind *string    `json:"entity_kind"`
	EntityID   *int64     `json:"entity_id"`
	CreatedAt  time.Time  `json:"created_at"`
	ReadAt     *time.Time `json:"read_at"`
}

// Page is a keyset-paginated batch of messages, newest first.
type Page struct {
	Items      []Message `json:"items"`
	NextCursor *string   `json:"next_cursor"`
	Unread     int64     `json:"unread"`
}

// CreateInput describes a notification to store. An empty Recipients slice
// addresses nobody and is rejected.
type CreateInput struct {
	Kind       string
	Event      string
	Title      string
	Body       string
	EntityKind string
	EntityID   *int64
	Recipients []int64
}

// Service reads and writes messages.
type Service struct {
	writer *sql.DB
	reader *sql.DB
	now    func() time.Time
}

// New returns a Service. Both handles are required.
func New(writer, reader *sql.DB) (*Service, error) {
	if writer == nil || reader == nil {
		return nil, errors.New("messages requires a writer and a reader database")
	}
	return &Service{writer: writer, reader: reader, now: time.Now}, nil
}

func validate(input CreateInput) (CreateInput, error) {
	input.Title = strings.TrimSpace(input.Title)
	input.Body = strings.TrimSpace(input.Body)
	if input.Title == "" || len([]rune(input.Title)) > 200 {
		return input, fmt.Errorf("%w: a message title of 1 to 200 characters is required", catalog.ErrInvalid)
	}
	if len([]rune(input.Body)) > 10000 {
		return input, fmt.Errorf("%w: the message body is too long", catalog.ErrInvalid)
	}
	if input.Kind != KindSystem {
		return input, fmt.Errorf("%w: message kind is invalid", catalog.ErrInvalid)
	}
	switch input.Event {
	case EventSubmissionPending, EventSubmissionApproved, EventSubmissionRejected,
		EventImportFailed, EventBackupFailed, EventRoleChanged:
	default:
		return input, fmt.Errorf("%w: message event is invalid", catalog.ErrInvalid)
	}
	if len(input.Recipients) == 0 {
		return input, fmt.Errorf("%w: at least one recipient is required", catalog.ErrInvalid)
	}
	return input, nil
}

// Create stores a message and its recipients inside tx, or in its own
// transaction when tx is nil. Duplicate recipient IDs are collapsed.
func (s *Service) Create(ctx context.Context, tx *sql.Tx, input CreateInput) (int64, error) {
	input, err := validate(input)
	if err != nil {
		return 0, err
	}
	if tx == nil {
		var id int64
		err = db.WithTx(ctx, s.writer, func(tx *sql.Tx) error {
			id, err = s.createTx(ctx, tx, input)
			return err
		})
		return id, err
	}
	return s.createTx(ctx, tx, input)
}

func (s *Service) createTx(ctx context.Context, tx *sql.Tx, input CreateInput) (int64, error) {
	var entityKind sql.NullString
	if input.EntityKind != "" {
		entityKind = sql.NullString{String: input.EntityKind, Valid: true}
	}
	result, err := tx.ExecContext(ctx,
		`INSERT INTO messages (kind, event, title, body, entity_kind, entity_id, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		input.Kind, input.Event, input.Title, input.Body, entityKind, nullableInt(input.EntityID),
		s.now().UnixMilli())
	if err != nil {
		return 0, fmt.Errorf("insert message: %w", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("read message ID: %w", err)
	}
	recipients := input.Recipients
	seen := make(map[int64]bool, len(recipients))
	statement, err := tx.PrepareContext(ctx, `INSERT OR IGNORE INTO message_recipients (message_id, user_id) VALUES (?, ?)`)
	if err != nil {
		return 0, fmt.Errorf("prepare message recipient: %w", err)
	}
	defer statement.Close()
	for _, userID := range recipients {
		if userID < 1 || seen[userID] {
			continue
		}
		seen[userID] = true
		if _, err := statement.ExecContext(ctx, id, userID); err != nil {
			return 0, fmt.Errorf("insert message recipient: %w", err)
		}
	}
	return id, nil
}

// NotifyAdmins sends a system message to every enabled administrator.
func (s *Service) NotifyAdmins(ctx context.Context, tx *sql.Tx, input CreateInput) error {
	input.Kind = KindSystem
	if input.Recipients == nil {
		return s.createForRole(ctx, tx, input, "admin")
	}
	_, err := s.Create(ctx, tx, input)
	return err
}

func (s *Service) createForRole(ctx context.Context, tx *sql.Tx, input CreateInput, role string) error {
	if tx == nil {
		return db.WithTx(ctx, s.writer, func(tx *sql.Tx) error {
			return s.createForRole(ctx, tx, input, role)
		})
	}
	rows, err := tx.QueryContext(ctx, `SELECT id FROM users WHERE role = ? AND disabled = 0 ORDER BY id`, role)
	if err != nil {
		return fmt.Errorf("list %s recipients: %w", role, err)
	}
	var recipients []int64
	for rows.Next() {
		var userID int64
		if err := rows.Scan(&userID); err != nil {
			_ = rows.Close()
			return fmt.Errorf("scan %s recipient: %w", role, err)
		}
		recipients = append(recipients, userID)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("list %s recipients: %w", role, err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close %s recipients: %w", role, err)
	}
	if len(recipients) == 0 {
		return nil
	}
	input.Recipients = recipients
	_, err = s.Create(ctx, tx, input)
	return err
}

// NotifyUser sends a system message to one user.
func (s *Service) NotifyUser(ctx context.Context, tx *sql.Tx, userID int64, input CreateInput) error {
	if userID < 1 {
		return fmt.Errorf("%w: recipient is invalid", catalog.ErrInvalid)
	}
	input.Kind = KindSystem
	input.Recipients = []int64{userID}
	_, err := s.Create(ctx, tx, input)
	return err
}

// NotifyImportFailed records a failed import for the job owner, or for every
// enabled administrator when the job has no owner.
func (s *Service) NotifyImportFailed(ctx context.Context, tx *sql.Tx, jobID int64, userID *int64, fileName, reason string) error {
	if jobID < 1 {
		return fmt.Errorf("%w: import job ID is invalid", catalog.ErrInvalid)
	}
	entityID := jobID
	input := CreateInput{
		Kind:       KindSystem,
		Event:      EventImportFailed,
		Title:      "Import Failed",
		EntityKind: "import",
		EntityID:   &entityID,
	}
	if reason = strings.TrimSpace(reason); reason != "" {
		input.Body = fmt.Sprintf("\"%s\" could not be imported: %s", fileName, reason)
	} else {
		input.Body = fmt.Sprintf("\"%s\" could not be imported.", fileName)
	}
	if userID != nil && *userID > 0 {
		return s.NotifyUser(ctx, tx, *userID, input)
	}
	return s.NotifyAdmins(ctx, tx, input)
}

// NotifyBackupFailed tells every enabled administrator that a scheduled backup
// did not complete. The failure detail stays in the server log, so no path or
// DSN leaks into the stored message.
func (s *Service) NotifyBackupFailed(ctx context.Context, tx *sql.Tx) error {
	return s.NotifyAdmins(ctx, tx, CreateInput{
		Event: EventBackupFailed,
		Title: "Scheduled Backup Failed",
		Body:  "The scheduled database backup did not complete. Check the server log for details.",
	})
}

// NotifyRoleChanged tells a user that their role was changed.
func (s *Service) NotifyRoleChanged(ctx context.Context, tx *sql.Tx, userID int64, role string) error {
	var label string
	switch role {
	case "admin":
		label = "administrator"
	case "user":
		label = "reader"
	default:
		return fmt.Errorf("%w: role is invalid", catalog.ErrInvalid)
	}
	return s.NotifyUser(ctx, tx, userID, CreateInput{
		Event: EventRoleChanged,
		Title: "Role Changed",
		Body:  fmt.Sprintf("Your account role is now %s.", label),
	})
}

// List returns a page of the viewer's messages, newest first.
func (s *Service) List(ctx context.Context, viewer catalog.Viewer, limit int, cursor string) (Page, error) {
	page := Page{Items: []Message{}}
	if viewer.UserID < 1 {
		return page, catalog.ErrForbidden
	}
	if limit < 1 {
		limit = 30
	}
	if limit > 100 {
		limit = 100
	}
	var before int64
	if cursor != "" {
		value, err := strconv.ParseInt(cursor, 10, 64)
		if err != nil || value < 1 {
			return page, fmt.Errorf("%w: message cursor is invalid", catalog.ErrInvalid)
		}
		before = value
	}
	rows, err := s.reader.QueryContext(ctx,
		`SELECT m.id, m.kind, m.event, m.title, m.body, m.entity_kind, m.entity_id,
		        m.created_at, r.read_at
		 FROM messages m JOIN message_recipients r ON r.message_id = m.id
		 WHERE r.user_id = ? AND (? = 0 OR m.id < ?)
		 ORDER BY m.id DESC LIMIT ?`,
		viewer.UserID, before, before, limit+1)
	if err != nil {
		return page, fmt.Errorf("list messages: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		message, err := scanMessage(rows)
		if err != nil {
			return page, err
		}
		page.Items = append(page.Items, message)
	}
	if err := rows.Err(); err != nil {
		return page, fmt.Errorf("list messages: %w", err)
	}
	if len(page.Items) > limit {
		page.Items = page.Items[:limit]
		next := strconv.FormatInt(page.Items[len(page.Items)-1].ID, 10)
		page.NextCursor = &next
	}
	if page.Unread, err = s.UnreadCount(ctx, viewer); err != nil {
		return page, err
	}
	return page, nil
}

// UnreadCount returns how many of the viewer's messages are unread.
func (s *Service) UnreadCount(ctx context.Context, viewer catalog.Viewer) (int64, error) {
	if viewer.UserID < 1 {
		return 0, catalog.ErrForbidden
	}
	var count int64
	err := s.reader.QueryRowContext(ctx,
		`SELECT count(*) FROM message_recipients WHERE user_id = ? AND read_at IS NULL`, viewer.UserID).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count unread messages: %w", err)
	}
	return count, nil
}

// get returns one message addressed to the viewer. It reports sql.ErrNoRows when
// the viewer is not a recipient; callers translate that into catalog.ErrNotFound.
func (s *Service) get(ctx context.Context, queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, viewer catalog.Viewer, id int64) (Message, error) {
	row := queryer.QueryRowContext(ctx,
		`SELECT m.id, m.kind, m.event, m.title, m.body, m.entity_kind, m.entity_id,
		        m.created_at, r.read_at
		 FROM messages m JOIN message_recipients r ON r.message_id = m.id
		 WHERE m.id = ? AND r.user_id = ?`, id, viewer.UserID)
	return scanMessage(row)
}

// MarkRead marks one of the viewer's messages read. It is idempotent.
func (s *Service) MarkRead(ctx context.Context, viewer catalog.Viewer, id int64) (Message, error) {
	if viewer.UserID < 1 {
		return Message{}, catalog.ErrForbidden
	}
	var message Message
	err := db.WithTx(ctx, s.writer, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx,
			`UPDATE message_recipients SET read_at = ? WHERE message_id = ? AND user_id = ? AND read_at IS NULL`,
			s.now().UnixMilli(), id, viewer.UserID); err != nil {
			return fmt.Errorf("mark message read: %w", err)
		}
		found, err := s.get(ctx, tx, viewer, id)
		if errors.Is(err, sql.ErrNoRows) {
			return catalog.ErrNotFound
		}
		if err != nil {
			return err
		}
		message = found
		return nil
	})
	return message, err
}

// DeleteMany removes the viewer's own copies of the listed messages and returns
// how many rows were deleted. It touches only message_recipients: the shared
// messages rows stay in place for their other recipients.
func (s *Service) DeleteMany(ctx context.Context, viewer catalog.Viewer, ids []int64) (int64, error) {
	if viewer.UserID < 1 {
		return 0, catalog.ErrForbidden
	}
	unique := make([]int64, 0, len(ids))
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if id < 1 {
			return 0, fmt.Errorf("%w: message ID is invalid", catalog.ErrInvalid)
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		unique = append(unique, id)
	}
	if len(unique) == 0 {
		return 0, fmt.Errorf("%w: at least one message ID is required", catalog.ErrInvalid)
	}
	if len(unique) > maxDeleteMany {
		return 0, fmt.Errorf("%w: at most %d messages can be deleted at once", catalog.ErrInvalid, maxDeleteMany)
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(unique)), ",")
	args := make([]any, 0, len(unique)+1)
	args = append(args, viewer.UserID)
	for _, id := range unique {
		args = append(args, id)
	}
	var deleted int64
	err := db.WithTx(ctx, s.writer, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx,
			`DELETE FROM message_recipients WHERE user_id = ? AND message_id IN (`+placeholders+`)`, args...) // #nosec G202 -- placeholders emits only ? characters; both user_id and message_id are bound
		if err != nil {
			return fmt.Errorf("delete messages: %w", err)
		}
		deleted, err = result.RowsAffected()
		if err != nil {
			return fmt.Errorf("count deleted messages: %w", err)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return deleted, nil
}

// EncodeCursor/DecodeCursor are intentionally absent: message cursors are the
// plain numeric message ID, which is opaque enough for the client.

type scanner interface {
	Scan(...any) error
}

func scanMessage(row scanner) (Message, error) {
	var (
		message    Message
		entityKind sql.NullString
		entityID   sql.NullInt64
		createdAt  int64
		readAt     sql.NullInt64
	)
	if err := row.Scan(&message.ID, &message.Kind, &message.Event, &message.Title, &message.Body,
		&entityKind, &entityID, &createdAt, &readAt); err != nil {
		return Message{}, err
	}
	if entityKind.Valid {
		value := entityKind.String
		message.EntityKind = &value
	}
	if entityID.Valid {
		value := entityID.Int64
		message.EntityID = &value
	}
	message.CreatedAt = time.UnixMilli(createdAt).UTC()
	if readAt.Valid {
		value := time.UnixMilli(readAt.Int64).UTC()
		message.ReadAt = &value
	}
	return message, nil
}

func nullableID(value *int64) sql.NullInt64 {
	if value == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: *value, Valid: true}
}

func nullableInt(value *int64) sql.NullInt64 { return nullableID(value) }
