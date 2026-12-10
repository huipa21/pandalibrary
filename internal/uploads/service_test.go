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
