package messages

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"pandalibrary/internal/catalog"
	"pandalibrary/internal/db"
	"pandalibrary/internal/db/migrations"
)

func newTestService(t *testing.T) (*Service, *db.DB) {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "messages.db")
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
			(1, 'admin', 'x', 'admin', 1, 1), (2, 'reader', 'x', 'user', 1, 1), (3, 'other', 'x', 'user', 1, 1)`,
	} {
		if _, err := databases.Writer.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	service, err := New(databases.Writer, databases.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return service, databases
}

func TestAnnouncementBroadcastAndReadState(t *testing.T) {
	service, _ := newTestService(t)
	ctx := context.Background()
	admin := catalog.Viewer{UserID: 1, IsAdmin: true}
	if _, err := service.SendAnnouncement(ctx, admin, true, nil, "Maintenance", "Tonight"); err != nil {
		t.Fatal(err)
	}
	for _, userID := range []int64{2, 3} {
		page, err := service.List(ctx, catalog.Viewer{UserID: userID}, "unread", 10, "")
		if err != nil || len(page.Items) != 1 || page.Unread != 1 {
			t.Fatalf("user %d unread = %+v, %v", userID, page, err)
		}
	}
	page, err := service.List(ctx, catalog.Viewer{UserID: 2}, "all", 10, "")
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("list = %+v, %v", page, err)
	}
	id := page.Items[0].ID
	// Reading is idempotent and only the recipient can see the message.
	for range 2 {
		if _, err := service.MarkRead(ctx, catalog.Viewer{UserID: 2}, id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := service.Get(ctx, catalog.Viewer{UserID: 2}, id); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Get(ctx, catalog.Viewer{UserID: 3}, 999); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("cross-user missing = %v", err)
	}
	if count, err := service.UnreadCount(ctx, catalog.Viewer{UserID: 2}); err != nil || count != 0 {
		t.Fatalf("unread after read = %d, %v", count, err)
	}
}

func TestTargetedMessageKeepsTitleAndBody(t *testing.T) {
	service, _ := newTestService(t)
	ctx := context.Background()
	admin := catalog.Viewer{UserID: 1, IsAdmin: true}
	if _, err := service.SendAnnouncement(ctx, admin, false, []int64{3}, "Only you", "Body"); err != nil {
		t.Fatal(err)
	}
	if page, err := service.List(ctx, catalog.Viewer{UserID: 2}, "all", 10, ""); err != nil || len(page.Items) != 0 {
		t.Fatalf("non-recipient list = %+v, %v", page, err)
	}
	page, err := service.List(ctx, catalog.Viewer{UserID: 3}, "all", 10, "")
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("recipient list = %+v, %v", page, err)
	}
	if page.Items[0].Title != "Only you" || page.Items[0].Body != "Body" || page.Items[0].Kind != KindAdmin {
		t.Fatalf("message = %+v", page.Items[0])
	}
}
