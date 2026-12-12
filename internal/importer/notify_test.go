package importer

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"pandalibrary/internal/db/sqlc"
)

type notifyCall struct {
	jobID    int64
	userID   *int64
	fileName string
	reason   string
}

type recordingNotifier struct {
	mu     sync.Mutex
	calls  []notifyCall
	called chan struct{}
}

func newRecordingNotifier() *recordingNotifier {
	return &recordingNotifier{called: make(chan struct{}, 8)}
}

func (n *recordingNotifier) NotifyImportFailed(_ context.Context, tx *sql.Tx, jobID int64, userID *int64, fileName, reason string) error {
	if tx != nil {
		return errors.New("unexpected transaction")
	}
	n.mu.Lock()
	n.calls = append(n.calls, notifyCall{jobID: jobID, userID: userID, fileName: fileName, reason: reason})
	n.mu.Unlock()
	n.called <- struct{}{}
	return nil
}

func (n *recordingNotifier) snapshot() []notifyCall {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]notifyCall(nil), n.calls...)
}

// waitManifestGone blocks until process finished cleanup, which happens after
// notifyFailure, so counting calls afterwards cannot miss a duplicate.
func waitManifestGone(t *testing.T, root string, id int64) {
	t.Helper()
	path := filepath.Join(root, manifestName(id))
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("manifest for job %d still exists", id)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestCorruptImportNotifiesOwnerOnce(t *testing.T) {
	f := newFixture(t)
	notifier := newRecordingNotifier()
	f.service.options.Notifier = notifier
	job := f.queue(t, []byte("not a book"), "bad.epub")
	if err := f.service.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	row := f.wait(t, job.ID)
	if row.Status != "failed" {
		t.Fatalf("job: %+v", row)
	}
	select {
	case <-notifier.called:
	case <-time.After(5 * time.Second):
		t.Fatal("failure was never notified")
	}
	waitManifestGone(t, f.root, job.ID)
	calls := notifier.snapshot()
	if len(calls) != 1 {
		t.Fatalf("notified %d times: %+v", len(calls), calls)
	}
	call := calls[0]
	if call.jobID != job.ID || call.fileName != "bad.epub" {
		t.Fatalf("call: %+v", call)
	}
	if call.userID == nil || *call.userID != 1 {
		t.Fatalf("owner id: %+v", call.userID)
	}
	if !row.Error.Valid || call.reason != row.Error.String || call.reason == "" {
		t.Fatalf("reason %q does not match stored error %+v", call.reason, row.Error)
	}
}

func TestNotifyFailureWithoutOwnerTargetsAdministrators(t *testing.T) {
	f := newFixture(t)
	notifier := newRecordingNotifier()
	f.service.options.Notifier = notifier
	row := sqlc.ImportJob{ID: 42, Source: "drop", OriginalName: "dropped.epub"}
	f.service.notifyFailure(context.Background(), row, "drop failed")
	calls := notifier.snapshot()
	if len(calls) != 1 {
		t.Fatalf("calls: %+v", calls)
	}
	if calls[0].userID != nil {
		t.Fatalf("owner id: %+v", calls[0].userID)
	}
	if calls[0].jobID != 42 || calls[0].fileName != "dropped.epub" || calls[0].reason != "drop failed" {
		t.Fatalf("call: %+v", calls[0])
	}
}

func TestNotifyFailureSkipsBookheapReviewSubmissions(t *testing.T) {
	f := newFixture(t)
	notifier := newRecordingNotifier()
	f.service.options.Notifier = notifier
	row := sqlc.ImportJob{ID: 43, Source: "bookheap", OriginalName: "submission.epub", UserID: sql.NullInt64{Int64: 3, Valid: true}}
	f.service.notifyFailure(context.Background(), row, "awaiting review")
	if calls := notifier.snapshot(); len(calls) != 0 {
		t.Fatalf("bookheap submission notified: %+v", calls)
	}
}

func TestNotifyFailureWithoutNotifier(t *testing.T) {
	f := newFixture(t)
	// Direct calls and a real failed import must both tolerate a nil Notifier.
	f.service.notifyFailure(context.Background(), sqlc.ImportJob{ID: 44, Source: "upload", OriginalName: "x.epub"}, "boom")
	job := f.queue(t, []byte("not a book"), "bad.epub")
	if err := f.service.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if row := f.wait(t, job.ID); row.Status != "failed" {
		t.Fatalf("job: %+v", row)
	}
}
