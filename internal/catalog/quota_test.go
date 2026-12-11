package catalog

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"testing"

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

func TestMoveBookToPersonalEnforcesQuota(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	reader := Viewer{UserID: 2}
	if _, err := fixture.db.Writer.ExecContext(ctx, `UPDATE books SET added_by = 2 WHERE id = 101`); err != nil {
		t.Fatal(err)
	}
	quota := &recordingQuota{err: &storage.QuotaError{Resource: "books", Limit: 1, Used: 1, Requested: 1}}
	fixture.service.SetQuota(quota)
	if _, err := fixture.service.MoveBook(ctx, reader, 101); err == nil {
		t.Fatal("move succeeded despite quota rejection")
	} else {
		var exceeded *storage.QuotaError
		if !errors.As(err, &exceeded) {
			t.Fatalf("move error = %v", err)
		}
	}
	var libraryID int64
	if err := fixture.db.Reader.QueryRowContext(ctx, `SELECT library_id FROM books WHERE id = 101`).Scan(&libraryID); err != nil || libraryID != 10 {
		t.Fatalf("rejected move changed library = %d, %v", libraryID, err)
	}

	quota.err = nil
	outcome, err := fixture.service.MoveBook(ctx, reader, 101)
	if err != nil || outcome.Status != "moved" || outcome.Book == nil || outcome.Book.LibraryID != 40 {
		t.Fatalf("move after quota raised = %+v, %v", outcome, err)
	}
	calls := quota.recorded()
	if len(calls) != 2 {
		t.Fatalf("quota calls = %+v", calls)
	}
	last := calls[1]
	if last.userID != 2 || last.libraryID != 40 || last.addBooks != 1 || last.addFiles != 1 || last.addBytes != int64(len("book-101")) {
		t.Fatalf("quota arguments = %+v", last)
	}
}
