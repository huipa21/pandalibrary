package messages

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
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

func mustNotifyUser(t *testing.T, service *Service, userID int64, title string) {
	t.Helper()
	if err := service.NotifyUser(context.Background(), nil, userID, CreateInput{
		Event: EventSubmissionApproved, Title: title, Body: "Body of " + title,
	}); err != nil {
		t.Fatalf("notify user %d: %v", userID, err)
	}
}

func messageIDs(items []Message) []int64 {
	ids := make([]int64, len(items))
	for index, item := range items {
		ids[index] = item.ID
	}
	return ids
}

func TestRecipientIsolationAndReadState(t *testing.T) {
	service, _ := newTestService(t)
	ctx := context.Background()
	reader := catalog.Viewer{UserID: 2}
	other := catalog.Viewer{UserID: 3}
	admin := catalog.Viewer{UserID: 1, IsAdmin: true}

	if err := service.NotifyUser(ctx, nil, 2, CreateInput{
		Event: EventSubmissionApproved, Title: "Submission Approved", Body: "\"Book\" was added.",
		EntityKind: "book",
	}); err != nil {
		t.Fatal(err)
	}
	if err := service.NotifyAdmins(ctx, nil, CreateInput{
		Event: EventSubmissionPending, Title: "New Submission Pending Review", Body: "reader submitted \"Book\".",
	}); err != nil {
		t.Fatal(err)
	}

	page, err := service.List(ctx, reader, 10, "")
	if err != nil || len(page.Items) != 1 || page.Unread != 1 {
		t.Fatalf("reader list = %+v, %v", page, err)
	}
	got := page.Items[0]
	if got.Kind != KindSystem || got.Event != EventSubmissionApproved || got.Title != "Submission Approved" {
		t.Fatalf("reader message = %+v", got)
	}
	if got.ReadAt != nil || got.CreatedAt.IsZero() {
		t.Fatalf("reader message state = %+v", got)
	}

	if page, err := service.List(ctx, other, 10, ""); err != nil || len(page.Items) != 0 || page.Unread != 0 {
		t.Fatalf("non-recipient list = %+v, %v", page, err)
	}
	adminPage, err := service.List(ctx, admin, 10, "")
	if err != nil || len(adminPage.Items) != 1 || adminPage.Items[0].Event != EventSubmissionPending {
		t.Fatalf("admin list = %+v, %v", adminPage, err)
	}

	id := got.ID
	for range 2 {
		read, err := service.MarkRead(ctx, reader, id)
		if err != nil {
			t.Fatalf("mark read: %v", err)
		}
		if read.ReadAt == nil {
			t.Fatalf("read_at not set: %+v", read)
		}
	}
	if page, err := service.List(ctx, reader, 10, ""); err != nil || page.Unread != 0 || page.Items[0].ReadAt == nil {
		t.Fatalf("list after read = %+v, %v", page, err)
	}
	if count, err := service.UnreadCount(ctx, reader); err != nil || count != 0 {
		t.Fatalf("unread after read = %d, %v", count, err)
	}
	if _, err := service.MarkRead(ctx, other, id); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("cross-user mark read = %v", err)
	}
}

func TestListPagination(t *testing.T) {
	service, _ := newTestService(t)
	ctx := context.Background()
	reader := catalog.Viewer{UserID: 2}
	other := catalog.Viewer{UserID: 3}
	for index := 1; index <= 5; index++ {
		mustNotifyUser(t, service, 2, fmt.Sprintf("Message %d", index))
	}

	all, err := service.List(ctx, reader, 100, "")
	if err != nil || len(all.Items) != 5 || all.Unread != 5 || all.NextCursor != nil {
		t.Fatalf("full list = %+v, %v", all, err)
	}

	first, err := service.List(ctx, reader, 2, "")
	if err != nil || !slices.Equal(messageIDs(first.Items), messageIDs(all.Items[0:2])) {
		t.Fatalf("first page = %+v, %v", first, err)
	}
	if first.NextCursor == nil || *first.NextCursor != strconv.FormatInt(all.Items[1].ID, 10) {
		t.Fatalf("first next cursor = %+v", first.NextCursor)
	}

	second, err := service.List(ctx, reader, 2, *first.NextCursor)
	if err != nil || !slices.Equal(messageIDs(second.Items), messageIDs(all.Items[2:4])) {
		t.Fatalf("second page = %+v, %v", second, err)
	}
	if second.NextCursor == nil || *second.NextCursor != strconv.FormatInt(all.Items[3].ID, 10) {
		t.Fatalf("second next cursor = %+v", second.NextCursor)
	}

	third, err := service.List(ctx, reader, 2, *second.NextCursor)
	if err != nil || !slices.Equal(messageIDs(third.Items), messageIDs(all.Items[4:5])) {
		t.Fatalf("third page = %+v, %v", third, err)
	}
	if third.NextCursor != nil {
		t.Fatalf("third next cursor = %+v", third.NextCursor)
	}

	if _, err := service.List(ctx, reader, 2, "zero"); !errors.Is(err, catalog.ErrInvalid) {
		t.Fatalf("invalid cursor = %v", err)
	}
	if page, err := service.List(ctx, other, 2, ""); err != nil || len(page.Items) != 0 || page.Unread != 0 {
		t.Fatalf("non-recipient page = %+v, %v", page, err)
	}
}

func TestDeleteManyOnlyRemovesViewerCopies(t *testing.T) {
	service, databases := newTestService(t)
	ctx := context.Background()
	reader := catalog.Viewer{UserID: 2}

	shared, err := service.Create(ctx, nil, CreateInput{
		Kind: KindSystem, Event: EventSubmissionPending, Title: "Shared", Body: "For reader and other.",
		Recipients: []int64{2, 3},
	})
	if err != nil {
		t.Fatal(err)
	}
	mustNotifyUser(t, service, 2, "Reader only")
	mustNotifyUser(t, service, 3, "Other only")

	readerPage, err := service.List(ctx, reader, 10, "")
	if err != nil || len(readerPage.Items) != 2 {
		t.Fatalf("reader list = %+v, %v", readerPage, err)
	}
	readerIDs := messageIDs(readerPage.Items)
	var ownID, otherOwnID int64
	for _, id := range readerIDs {
		if id != shared {
			ownID = id
		}
	}
	otherPage, err := service.List(ctx, catalog.Viewer{UserID: 3}, 10, "")
	if err != nil || len(otherPage.Items) != 2 {
		t.Fatalf("other list = %+v, %v", otherPage, err)
	}
	for _, id := range messageIDs(otherPage.Items) {
		if id != shared {
			otherOwnID = id
		}
	}

	// Duplicates collapse; the other recipient's message ID is not the reader's.
	deleted, err := service.DeleteMany(ctx, reader, []int64{shared, ownID, ownID, otherOwnID})
	if err != nil || deleted != 2 {
		t.Fatalf("delete many = %d, %v", deleted, err)
	}
	if page, err := service.List(ctx, reader, 10, ""); err != nil || len(page.Items) != 0 || page.Unread != 0 {
		t.Fatalf("reader list after delete = %+v, %v", page, err)
	}

	remaining, err := service.List(ctx, catalog.Viewer{UserID: 3}, 10, "")
	if err != nil || len(remaining.Items) != 2 {
		t.Fatalf("other list after delete = %+v, %v", remaining, err)
	}
	if !slices.Contains(messageIDs(remaining.Items), shared) {
		t.Fatalf("shared message vanished for the other recipient: %+v", remaining.Items)
	}

	var stored int
	if err := databases.Reader.QueryRowContext(ctx, `SELECT count(*) FROM messages`).Scan(&stored); err != nil || stored != 3 {
		t.Fatalf("message rows = %d, %v", stored, err)
	}

	if deleted, err := service.DeleteMany(ctx, reader, []int64{shared}); err != nil || deleted != 0 {
		t.Fatalf("second delete = %d, %v", deleted, err)
	}
}

func TestDeleteManyValidation(t *testing.T) {
	service, _ := newTestService(t)
	ctx := context.Background()
	reader := catalog.Viewer{UserID: 2}

	if _, err := service.DeleteMany(ctx, catalog.Viewer{}, []int64{1}); !errors.Is(err, catalog.ErrForbidden) {
		t.Fatalf("anonymous delete = %v", err)
	}
	for _, ids := range [][]int64{nil, {}, {0}, {-1}, {1, 0}} {
		if _, err := service.DeleteMany(ctx, reader, ids); !errors.Is(err, catalog.ErrInvalid) {
			t.Fatalf("delete %v = %v", ids, err)
		}
	}
	tooMany := make([]int64, maxDeleteMany+1)
	for index := range tooMany {
		tooMany[index] = int64(index + 1)
	}
	if _, err := service.DeleteMany(ctx, reader, tooMany); !errors.Is(err, catalog.ErrInvalid) {
		t.Fatalf("delete too many = %v", err)
	}
	atLimit := tooMany[:maxDeleteMany]
	if deleted, err := service.DeleteMany(ctx, reader, atLimit); err != nil || deleted != 0 {
		t.Fatalf("delete at limit = %d, %v", deleted, err)
	}
}

func TestCreateRejectsNonSystemInput(t *testing.T) {
	service, _ := newTestService(t)
	ctx := context.Background()
	base := CreateInput{Kind: KindSystem, Event: EventSubmissionPending, Title: "Title", Recipients: []int64{2}}
	cases := map[string]CreateInput{
		"missing kind":       {Event: EventSubmissionPending, Title: "Title", Recipients: []int64{2}},
		"admin kind":         {Kind: "admin", Event: EventSubmissionPending, Title: "Title", Recipients: []int64{2}},
		"missing event":      {Kind: KindSystem, Title: "Title", Recipients: []int64{2}},
		"announcement event": {Kind: KindSystem, Event: "announcement", Title: "Title", Recipients: []int64{2}},
		"no recipients":      {Kind: KindSystem, Event: EventSubmissionPending, Title: "Title"},
	}
	for name, input := range cases {
		if _, err := service.Create(ctx, nil, input); !errors.Is(err, catalog.ErrInvalid) {
			t.Fatalf("%s: create = %v", name, err)
		}
	}
	if _, err := service.Create(ctx, nil, base); err != nil {
		t.Fatalf("valid create = %v", err)
	}
}

func listEvents(t *testing.T, service *Service, userID int64) []string {
	t.Helper()
	page, err := service.List(context.Background(), catalog.Viewer{UserID: userID}, 100, "")
	if err != nil {
		t.Fatalf("list user %d: %v", userID, err)
	}
	events := make([]string, len(page.Items))
	for index, item := range page.Items {
		events[index] = item.Event
	}
	slices.Sort(events)
	return events
}

func TestCreateAcceptsNewEvents(t *testing.T) {
	service, _ := newTestService(t)
	ctx := context.Background()
	events := []string{EventImportFailed, EventBackupFailed, EventRoleChanged}
	for _, event := range events {
		if _, err := service.Create(ctx, nil, CreateInput{
			Kind: KindSystem, Event: event, Title: "Event " + event, Body: "Body.", Recipients: []int64{2},
		}); err != nil {
			t.Fatalf("create %s: %v", event, err)
		}
	}
	want := slices.Clone(events)
	slices.Sort(want)
	if got := listEvents(t, service, 2); !slices.Equal(got, want) {
		t.Fatalf("stored events = %v, want %v", got, want)
	}
}

func TestNotifyImportFailed(t *testing.T) {
	service, _ := newTestService(t)
	ctx := context.Background()
	owner := int64(2)

	if err := service.NotifyImportFailed(ctx, nil, 42, &owner, "book.epub", "  bad checksum  "); err != nil {
		t.Fatalf("notify owner: %v", err)
	}
	page, err := service.List(ctx, catalog.Viewer{UserID: 2}, 10, "")
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("owner list = %+v, %v", page, err)
	}
	got := page.Items[0]
	if got.Kind != KindSystem || got.Event != EventImportFailed || got.Title != "Import Failed" {
		t.Fatalf("owner message = %+v", got)
	}
	if want := "\"book.epub\" could not be imported: bad checksum"; got.Body != want {
		t.Fatalf("body = %q, want %q", got.Body, want)
	}
	if got.EntityKind == nil || *got.EntityKind != "import" {
		t.Fatalf("entity kind = %+v", got.EntityKind)
	}
	if got.EntityID == nil || *got.EntityID != 42 {
		t.Fatalf("entity ID = %+v", got.EntityID)
	}
	if events := listEvents(t, service, 1); len(events) != 0 {
		t.Fatalf("admin events = %v", events)
	}
	if events := listEvents(t, service, 3); len(events) != 0 {
		t.Fatalf("other events = %v", events)
	}

	// A nil owner falls back to every enabled administrator.
	if err := service.NotifyImportFailed(ctx, nil, 43, nil, "book.epub", " "); err != nil {
		t.Fatalf("notify admins: %v", err)
	}
	adminPage, err := service.List(ctx, catalog.Viewer{UserID: 1}, 10, "")
	if err != nil || len(adminPage.Items) != 1 {
		t.Fatalf("admin list = %+v, %v", adminPage, err)
	}
	adminMessage := adminPage.Items[0]
	if want := "\"book.epub\" could not be imported."; adminMessage.Body != want {
		t.Fatalf("admin body = %q, want %q", adminMessage.Body, want)
	}
	if adminMessage.EntityID == nil || *adminMessage.EntityID != 43 {
		t.Fatalf("admin entity ID = %+v", adminMessage.EntityID)
	}
	if events := listEvents(t, service, 2); len(events) != 1 {
		t.Fatalf("owner events after admin fallback = %v", events)
	}

	for _, jobID := range []int64{0, -1} {
		if err := service.NotifyImportFailed(ctx, nil, jobID, &owner, "book.epub", ""); !errors.Is(err, catalog.ErrInvalid) {
			t.Fatalf("job %d = %v", jobID, err)
		}
	}
}

func TestNotifyBackupFailed(t *testing.T) {
	service, _ := newTestService(t)
	ctx := context.Background()

	if err := service.NotifyBackupFailed(ctx, nil); err != nil {
		t.Fatalf("notify backup failed: %v", err)
	}
	page, err := service.List(ctx, catalog.Viewer{UserID: 1}, 10, "")
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("admin list = %+v, %v", page, err)
	}
	got := page.Items[0]
	if got.Kind != KindSystem || got.Event != EventBackupFailed || got.Title != "Scheduled Backup Failed" {
		t.Fatalf("admin message = %+v", got)
	}
	if want := "The scheduled database backup did not complete. Check the server log for details."; got.Body != want {
		t.Fatalf("body = %q, want %q", got.Body, want)
	}
	for _, userID := range []int64{2, 3} {
		if events := listEvents(t, service, userID); len(events) != 0 {
			t.Fatalf("user %d events = %v", userID, events)
		}
	}
}

func TestNotifyRoleChanged(t *testing.T) {
	service, _ := newTestService(t)
	ctx := context.Background()

	cases := map[string]string{
		"admin": "Your account role is now administrator.",
		"user":  "Your account role is now reader.",
	}
	for role, want := range cases {
		if err := service.NotifyRoleChanged(ctx, nil, 2, role); err != nil {
			t.Fatalf("role %s: %v", role, err)
		}
		page, err := service.List(ctx, catalog.Viewer{UserID: 2}, 1, "")
		if err != nil || len(page.Items) != 1 {
			t.Fatalf("role %s list = %+v, %v", role, page, err)
		}
		got := page.Items[0]
		if got.Kind != KindSystem || got.Event != EventRoleChanged || got.Title != "Role Changed" {
			t.Fatalf("role %s message = %+v", role, got)
		}
		if got.Body != want {
			t.Fatalf("role %s body = %q, want %q", role, got.Body, want)
		}
	}

	before := listEvents(t, service, 2)
	for _, role := range []string{"", "moderator", "Admin", "reader"} {
		if err := service.NotifyRoleChanged(ctx, nil, 2, role); !errors.Is(err, catalog.ErrInvalid) {
			t.Fatalf("role %q = %v", role, err)
		}
	}
	if after := listEvents(t, service, 2); !slices.Equal(after, before) {
		t.Fatalf("invalid roles changed messages: %v -> %v", before, after)
	}
}
