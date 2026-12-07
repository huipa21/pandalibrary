package importer

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
)

// stubCompleter records AutoComplete calls without any network access. It models
// both the disabled (nil error, zero outbound work) and failing completer states.
type stubCompleter struct {
	err    error
	called chan int64
}

func newStubCompleter(err error, capacity int) *stubCompleter {
	return &stubCompleter{err: err, called: make(chan int64, capacity)}
}

func (c *stubCompleter) AutoComplete(_ context.Context, bookID int64) error {
	select {
	case c.called <- bookID:
	default:
	}
	return c.err
}

func (c *stubCompleter) waitCalls(t *testing.T, want int) []int64 {
	t.Helper()
	ids := make([]int64, 0, want)
	for range want {
		select {
		case id := <-c.called:
			ids = append(ids, id)
		case <-time.After(5 * time.Second):
			t.Fatalf("autocomplete called %d times, want %d", len(ids), want)
		}
	}
	return ids
}

type syncedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func autocompleteFB2(title string) []byte {
	return []byte(`<FictionBook><description><title-info><book-title>` + title + `</book-title></title-info></description></FictionBook>`)
}

func TestImportMetadataCompleterAbsentOrDisabled(t *testing.T) {
	for _, tc := range []struct {
		name      string
		completer *stubCompleter
	}{
		{name: "nil", completer: nil},
		{name: "disabled", completer: newStubCompleter(nil, 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			if tc.completer != nil {
				f.service.options.Completer = tc.completer
			}
			job := f.queue(t, testEPUB(t), "book.epub")
			if err := f.service.Start(context.Background()); err != nil {
				t.Fatal(err)
			}
			row := f.wait(t, job.ID)
			if row.Status != "imported" || !row.BookID.Valid || row.BookID.Int64 <= 0 {
				t.Fatalf("job: %+v", row)
			}
			book, err := f.service.options.Catalog.GetBook(context.Background(), admin, row.BookID.Int64)
			if err != nil {
				t.Fatal(err)
			}
			if book.Title != "The Fixture Book" {
				t.Fatalf("import data changed: title %q", book.Title)
			}
			if tc.completer != nil {
				ids := tc.completer.waitCalls(t, 1)
				if ids[0] != row.BookID.Int64 {
					t.Fatalf("completer got book %d, want %d", ids[0], row.BookID.Int64)
				}
			} else if f.service.options.Completer != nil {
				t.Fatal("fixture injected an unexpected completer")
			}
		})
	}
}

func TestImportMetadataCompleterFailureDoesNotBlockJobs(t *testing.T) {
	f := newFixture(t)
	completer := newStubCompleter(errors.New("dial tcp 10.0.0.1:443: secret-token-xyz"), 2)
	f.service.options.Completer = completer
	var logs syncedBuffer
	f.service.options.Logger = slog.New(slog.NewTextHandler(&logs, nil))

	first := f.queue(t, autocompleteFB2("First"), "first.fb2")
	second := f.queue(t, autocompleteFB2("Second"), "second.fb2")
	if err := f.service.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, job := range []Job{first, second} {
		if row := f.wait(t, job.ID); row.Status != "imported" || !row.BookID.Valid {
			t.Fatalf("job %d: %+v", job.ID, row)
		}
	}
	completer.waitCalls(t, 2)

	deadline := time.Now().Add(5 * time.Second)
	for strings.Count(logs.String(), "autocomplete") < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	text := logs.String()
	if strings.Count(text, "autocomplete") < 2 {
		t.Fatalf("missing degraded warnings: %s", text)
	}
	if strings.Contains(text, "secret-token-xyz") {
		t.Fatal("completer error text leaked into logs")
	}
}
