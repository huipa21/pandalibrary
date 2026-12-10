package importer

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"pandalibrary/internal/blobstore"
	"pandalibrary/internal/catalog"
	"pandalibrary/internal/storage"
)

type quotaCall struct {
	userID    int64
	libraryID int64
	addBooks  int64
	addFiles  int64
	addBytes  int64
}

type recordingQuota struct {
	mu    sync.Mutex
	err   error
	calls []quotaCall
}

func (q *recordingQuota) CheckPersonal(_ context.Context, _ *sql.Tx, userID, libraryID int64, addBooks, addFiles, addBytes int64) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.calls = append(q.calls, quotaCall{userID: userID, libraryID: libraryID, addBooks: addBooks, addFiles: addFiles, addBytes: addBytes})
	return q.err
}

func (q *recordingQuota) recorded() []quotaCall {
	q.mu.Lock()
	defer q.mu.Unlock()
	return append([]quotaCall(nil), q.calls...)
}

type noopHook struct{}

func (noopHook) Started(context.Context, Job, json.RawMessage) error { return nil }
func (noopHook) Imported(context.Context, *sql.Tx, Job, int64, json.RawMessage) error {
	return nil
}
func (noopHook) Finished(context.Context, Job, json.RawMessage) error { return nil }
func (noopHook) Recover(context.Context) error                        { return nil }

func TestPersonalImportQuotaRejectionFailsJob(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	personal, err := f.service.options.Catalog.EnsurePersonalLibrary(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.service.SetHook("bookheap", noopHook{}); err != nil {
		t.Fatal(err)
	}
	quota := &recordingQuota{err: &storage.QuotaError{Resource: "books", Limit: 1, Used: 1, Requested: 1}}
	f.service.options.Quota = quota

	data := []byte(`<FictionBook><description><title-info><book-title>Quota Book</book-title></title-info></description></FictionBook>`)
	staged, err := f.service.Stage(ctx, bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	job, err := f.service.QueuePersonalHooked(ctx, admin, "bookheap", personal, "quota.fb2", staged, json.RawMessage(`{}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.service.Start(ctx); err != nil {
		t.Fatal(err)
	}
	row := f.wait(t, job.ID)
	if row.Status != "failed" || !row.Error.Valid || !strings.Contains(row.Error.String, "private shelf quota exceeded") {
		t.Fatalf("job = %+v", row)
	}
	var books int
	if err := f.db.Reader.QueryRow(`SELECT count(*) FROM books`).Scan(&books); err != nil || books != 0 {
		t.Fatalf("books after rejected import = %d, %v", books, err)
	}
	calls := quota.recorded()
	if len(calls) != 1 || calls[0].userID != 1 || calls[0].libraryID != personal || calls[0].addBooks != 1 ||
		calls[0].addFiles != 0 || calls[0].addBytes != 0 {
		t.Fatalf("quota calls = %+v", calls)
	}
}

func TestPublicImportDoesNotCheckQuota(t *testing.T) {
	f := newFixture(t)
	quota := &recordingQuota{err: errors.New("quota must not be consulted")}
	f.service.options.Quota = quota
	job := f.queue(t, testEPUB(t), "public.epub")
	if err := f.service.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if row := f.wait(t, job.ID); row.Status != "imported" {
		t.Fatalf("job = %+v", row)
	}
	if calls := quota.recorded(); len(calls) != 0 {
		t.Fatalf("public import consulted quota: %+v", calls)
	}
}

func TestQueuePersonalHookedScopesToOwnShelf(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	for _, id := range []int64{2, 3} {
		if _, err := f.db.Writer.Exec(`INSERT INTO users (id,username,password_hash,role,created_at,updated_at)
			VALUES (?,?,'x','user',1,1)`, id, "user"+string(rune('0'+id))); err != nil {
			t.Fatal(err)
		}
	}
	personalTwo, err := f.service.options.Catalog.EnsurePersonalLibrary(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	personalThree, err := f.service.options.Catalog.EnsurePersonalLibrary(ctx, 3)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.service.SetHook("bookheap", noopHook{}); err != nil {
		t.Fatal(err)
	}
	viewer := catalog.Viewer{UserID: 2}
	payload := json.RawMessage(`{"source":"test"}`)
	stage := func() blobstore.StagedBook {
		t.Helper()
		staged, err := f.service.Stage(ctx, strings.NewReader(`<FictionBook/>`))
		if err != nil {
			t.Fatal(err)
		}
		return staged
	}

	if job, err := f.service.QueueHooked(ctx, viewer, "bookheap", personalTwo, "mine.fb2", stage(), payload, nil); err != nil ||
		job.LibraryID != personalTwo || job.UserID == nil || *job.UserID != 2 {
		t.Fatalf("plain user queued public hook = %+v, %v", job, err)
	}
	job, err := f.service.QueuePersonalHooked(ctx, viewer, "bookheap", personalTwo, "mine.fb2", stage(), payload, nil)
	if err != nil || job.LibraryID != personalTwo || job.UserID == nil || *job.UserID != 2 {
		t.Fatalf("personal hook = %+v, %v", job, err)
	}
	if _, err := f.service.QueuePersonalHooked(ctx, viewer, "bookheap", personalThree, "theirs.fb2", stage(), payload, nil); !errors.Is(err, catalog.ErrForbidden) {
		t.Fatalf("queued to another shelf = %v", err)
	}
	if _, err := f.service.QueuePersonalHooked(ctx, catalog.Viewer{}, "bookheap", personalTwo, "anon.fb2", stage(), payload, nil); !errors.Is(err, catalog.ErrForbidden) {
		t.Fatalf("anonymous personal hook = %v", err)
	}
}
