package uploads

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"pandalibrary/internal/bookheap"
	"pandalibrary/internal/catalog"
	"pandalibrary/internal/db"
	"pandalibrary/internal/db/migrations"
	"pandalibrary/internal/messages"
)

func newTestService(t *testing.T) (*Service, *db.DB) {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "uploads.db")
	databases, err := db.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = databases.Close() })
	runner, err := migrations.NewRunner(databases.Writer, path, migrations.Files(), migrations.DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	if err := runner.Run(ctx); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`INSERT INTO users (id, username, password_hash, role, created_at, updated_at) VALUES
			(1, 'admin', 'x', 'admin', 1, 1), (2, 'reader', 'x', 'user', 1, 1), (3, 'pending', 'x', 'user', 1, 1)`,
		`INSERT INTO libraries (id, name, slug, kind, created_at, updated_at) VALUES (10, 'Main', 'main', 'public', 1, 1)`,
	} {
		if _, err := databases.Writer.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	msgService, err := messages.New(databases.Writer, databases.Reader)
	if err != nil {
		t.Fatal(err)
	}
	service, err := New(databases.Writer, databases.Reader, msgService)
	if err != nil {
		t.Fatal(err)
	}
	service.now = func() time.Time { return time.UnixMilli(1_000_000_000) }
	return service, databases
}

func TestLimitsRoundTripAndValidation(t *testing.T) {
	service, _ := newTestService(t)
	ctx := context.Background()
	admin := catalog.Viewer{UserID: 1, IsAdmin: true}
	if limits := service.GetLimits(ctx); limits != DefaultLimits() {
		t.Fatalf("defaults = %+v", limits)
	}
	custom := DefaultLimits()
	custom.Public.Hour = WindowLimit{Books: 2, SizeMiB: 10}
	custom.Public.SixHour = WindowLimit{Books: 4, SizeMiB: 20}
	custom.PendingReviewMax = 5
	stored, err := service.UpdateLimits(ctx, admin, custom)
	if err != nil || stored.Public.Hour.Books != 2 || stored.PendingReviewMax != 5 {
		t.Fatalf("update = %+v, %v", stored, err)
	}
	if limits := service.GetLimits(ctx); limits.Public.SixHour.SizeMiB != 20 {
		t.Fatalf("reload = %+v", limits)
	}
	invalid := custom
	invalid.Public.SixHour = WindowLimit{Books: 1, SizeMiB: 5}
	if _, err := service.UpdateLimits(ctx, admin, invalid); !errors.Is(err, catalog.ErrInvalid) {
		t.Fatalf("six-hour below hourly = %v", err)
	}
	if _, err := service.UpdateLimits(ctx, catalog.Viewer{UserID: 2}, custom); !errors.Is(err, catalog.ErrForbidden) {
		t.Fatalf("non-admin update = %v", err)
	}
}

func TestCheckWindowsPendingCapAndAdminExemption(t *testing.T) {
	service, databases := newTestService(t)
	ctx := context.Background()
	admin := catalog.Viewer{UserID: 1, IsAdmin: true}
	reader := catalog.Viewer{UserID: 2}
	for range 10 {
		if _, err := databases.Writer.ExecContext(ctx,
			`INSERT INTO upload_events (user_id, scope, size_bytes, created_at) VALUES (2, 'public', 1, 999999000)`); err != nil {
			t.Fatal(err)
		}
	}
	var limitError *LimitError
	err := db.WithTx(ctx, databases.Writer, func(tx *sql.Tx) error {
		return service.Check(ctx, tx, reader, bookheap.ScopePublic, 1)
	})
	if !errors.As(err, &limitError) || limitError.Window != "hour" {
		t.Fatalf("eleventh upload = %v", err)
	}
	if err := db.WithTx(ctx, databases.Writer, func(tx *sql.Tx) error {
		return service.Check(ctx, tx, admin, bookheap.ScopePublic, 1)
	}); err != nil {
		t.Fatalf("admin exemption = %v", err)
	}
	if err := db.WithTx(ctx, databases.Writer, func(tx *sql.Tx) error {
		return service.Check(ctx, tx, reader, bookheap.ScopePersonal, 1)
	}); err != nil {
		t.Fatalf("personal scope shares the public count: %v", err)
	}
	// Ten pending submissions block an eleventh public submission for a fresh user.
	pendingViewer := catalog.Viewer{UserID: 3}
	for index := range 10 {
		if _, err := databases.Writer.ExecContext(ctx,
			`INSERT INTO bookheap_items (rel_path, file_name, size_bytes, mtime_ns, title, source, visibility, added_by, created_at, updated_at, approval_state)
			 VALUES (?, ?, 1, 1, 'Pending', 'upload', 'library', 3, 1, 1, 'pending_review')`,
			"pending-"+string(rune('a'+index))+".epub", "pending.epub"); err != nil {
			t.Fatal(err)
		}
	}
	err = db.WithTx(ctx, databases.Writer, func(tx *sql.Tx) error {
		return service.Check(ctx, tx, pendingViewer, bookheap.ScopePublic, 1)
	})
	if !errors.As(err, &limitError) || limitError.Window != "pending" {
		t.Fatalf("pending cap = %v", err)
	}
}

func TestHistoryKeepsReviewSnapshotAfterImport(t *testing.T) {
	service, databases := newTestService(t)
	ctx := context.Background()
	if _, err := databases.Writer.ExecContext(ctx, `
INSERT INTO bookheap_items (id, rel_path, file_name, size_bytes, mtime_ns, sha256, format, title,
    authors, source, status, visibility, approval_state, added_by, created_at, updated_at)
VALUES (77, '77.epub', 'Book.epub', 10, 1, NULL, 'epub', 'Book', '[]', 'upload', 'queued',
    'library', 'pending_review', 2, 1, 1)`); err != nil {
		t.Fatal(err)
	}
	if err := db.WithTx(ctx, databases.Writer, func(tx *sql.Tx) error {
		return service.Record(ctx, tx, 2, bookheap.ScopePublic, 10, 77)
	}); err != nil {
		t.Fatal(err)
	}
	reviewer, reviewedAt := int64(1), int64(2_000)
	if err := service.RecordReview(ctx, 77, bookheap.ApprovalApproving, &reviewer, &reviewedAt); err != nil {
		t.Fatal(err)
	}
	// The import hook deletes the heap row after a successful import.
	if _, err := databases.Writer.ExecContext(ctx, `DELETE FROM bookheap_items WHERE id = 77`); err != nil {
		t.Fatal(err)
	}
	page, err := service.History(ctx, catalog.Viewer{UserID: 1, IsAdmin: true}, "", 50, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 {
		t.Fatalf("history = %+v, want one event", page.Items)
	}
	event := page.Items[0]
	if event.SubmissionID != nil {
		t.Fatalf("submission id = %v, want nil after import", event.SubmissionID)
	}
	if event.ApprovalState != bookheap.ApprovalApproving {
		t.Fatalf("approval state = %q, want %q", event.ApprovalState, bookheap.ApprovalApproving)
	}
	if event.ReviewedBy != "admin" {
		t.Fatalf("reviewed by = %q, want admin", event.ReviewedBy)
	}
	if event.ReviewedAt == nil || event.ReviewedAt.UnixMilli() != reviewedAt {
		t.Fatalf("reviewed at = %v, want %d", event.ReviewedAt, reviewedAt)
	}

	// Events written before the snapshot migration fall back to the heap row.
	if _, err := databases.Writer.ExecContext(ctx, `
INSERT INTO bookheap_items (id, rel_path, file_name, size_bytes, mtime_ns, sha256, format, title,
    authors, source, status, visibility, approval_state, added_by, created_at, updated_at)
VALUES (78, '78.epub', 'Legacy.epub', 10, 1, NULL, 'epub', 'Legacy', '[]', 'upload', 'queued',
    'library', 'pending_review', 2, 1, 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := databases.Writer.ExecContext(ctx, `
INSERT INTO upload_events (user_id, scope, size_bytes, item_id, created_at, title, file_name)
VALUES (2, 'public', 10, 78, 1_000, 'Legacy', 'Legacy.epub')`); err != nil {
		t.Fatal(err)
	}
	page, err = service.History(ctx, catalog.Viewer{UserID: 1, IsAdmin: true}, "", 50, 0)
	if err != nil {
		t.Fatal(err)
	}
	var legacy *Event
	for index := range page.Items {
		if page.Items[index].SubmissionID != nil && *page.Items[index].SubmissionID == 78 {
			legacy = &page.Items[index]
			break
		}
	}
	if legacy == nil {
		t.Fatalf("history = %+v, missing legacy event", page.Items)
	}
	if legacy.ApprovalState != bookheap.ApprovalPending {
		t.Fatalf("legacy approval state = %q, want %q", legacy.ApprovalState, bookheap.ApprovalPending)
	}
}

func TestHistoryDerivesTerminalStates(t *testing.T) {
	service, databases := newTestService(t)
	ctx := context.Background()
	// Both events have lost their heap row and their import job, so the review
	// snapshot is the only evidence left of what happened to the submission.
	if _, err := databases.Writer.ExecContext(ctx, `
INSERT INTO upload_events (user_id, scope, size_bytes, created_at, title, file_name, approval_state, reviewed_by, reviewed_at)
VALUES (2, 'public', 10, 1_000, 'Imported.epub', 'Imported.epub', 'approving', 1, 2000),
       (3, 'public', 10, 3_000, 'Discarded.epub', 'Discarded.epub', 'pending_review', NULL, NULL)`); err != nil {
		t.Fatal(err)
	}
	page, err := service.History(ctx, catalog.Viewer{UserID: 1, IsAdmin: true}, "", 50, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 2 {
		t.Fatalf("history = %+v, want two events", page.Items)
	}
	events := make(map[string]Event, len(page.Items))
	for _, event := range page.Items {
		events[event.Title] = event
	}
	imported, ok := events["Imported.epub"]
	if !ok {
		t.Fatalf("history = %+v, missing imported event", page.Items)
	}
	if imported.Status != StatusImported {
		t.Fatalf("imported status = %q, want %q", imported.Status, StatusImported)
	}
	if imported.ApprovalState != bookheap.ApprovalApproving {
		t.Fatalf("imported approval state = %q, want %q", imported.ApprovalState, bookheap.ApprovalApproving)
	}
	if imported.ReviewedBy != "admin" {
		t.Fatalf("imported reviewed by = %q, want admin", imported.ReviewedBy)
	}
	if imported.ReviewedAt == nil || imported.ReviewedAt.UnixMilli() != 2000 {
		t.Fatalf("imported reviewed at = %v, want 2000", imported.ReviewedAt)
	}
	discarded, ok := events["Discarded.epub"]
	if !ok {
		t.Fatalf("history = %+v, missing discarded event", page.Items)
	}
	if discarded.ApprovalState != bookheap.ReviewDeleted {
		t.Fatalf("discarded approval state = %q, want %q", discarded.ApprovalState, bookheap.ReviewDeleted)
	}
	if discarded.Status != StatusDeleted {
		t.Fatalf("discarded status = %q, want %q", discarded.Status, StatusDeleted)
	}
}
