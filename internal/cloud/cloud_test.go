package cloud

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"pandalibrary/internal/blobstore"
	"pandalibrary/internal/db"
	"pandalibrary/internal/db/migrations"
)

func TestRemoteURLStaysUnderBase(t *testing.T) {
	base, err := url.Parse("http://bridge.local:5244/dav/onedrive")
	if err != nil {
		t.Fatal(err)
	}
	got, err := remoteURL(base, "files/ab/abc.epub")
	if err != nil {
		t.Fatal(err)
	}
	if want := "http://bridge.local:5244/dav/onedrive/files/ab/abc.epub"; got.String() != want {
		t.Fatalf("remoteURL = %q, want %q", got.String(), want)
	}
	for _, ref := range []string{
		"", ".", "..", "../etc/passwd", "/etc/passwd", "files/../../etc", "a//b",
		"files/./ab/abc.epub", "files/ab/", "./files/ab/abc.epub", "files/ab/../abc.epub",
	} {
		if _, err := remoteURL(base, ref); !errors.Is(err, ErrInvalidRef) {
			t.Fatalf("remoteURL(%q) error = %v, want ErrInvalidRef", ref, err)
		}
	}
	if _, err := remoteURL(nil, "files/ab/abc.epub"); !errors.Is(err, ErrInvalidRef) {
		t.Fatalf("remoteURL(nil) error = %v, want ErrInvalidRef", err)
	}
}

// TestCleanRefAcceptsOnlyCatalogPaths pins the sanitization contract: the
// pipeline persists content-addressed names, so anything that is not already
// clean is a bug rather than something to normalize silently.
func TestCleanRefAcceptsOnlyCatalogPaths(t *testing.T) {
	for _, ref := range []string{"files/ab/abc.epub", "covers/ab/x-w400.jpg", "backups/snap.db"} {
		clean, err := cleanRef(ref)
		if err != nil || clean != ref {
			t.Fatalf("cleanRef(%q) = %q, %v; want it unchanged", ref, clean, err)
		}
	}
	for _, ref := range []string{"", ".", "..", "/files/ab/x.epub", "files//x.epub", "files/ab/"} {
		if _, err := cleanRef(ref); !errors.Is(err, ErrInvalidRef) {
			t.Fatalf("cleanRef(%q) error = %v, want ErrInvalidRef", ref, err)
		}
	}
}

func TestClassifyLocalPaths(t *testing.T) {
	book := strings.Repeat("ab", 32)
	cover := strings.Repeat("cd", 32)
	cases := []struct {
		rel  string
		kind string
		hash string
		ok   bool
	}{
		{"files/ab/" + book + ".epub", "book", book, true},
		{"files/ab/" + book + ".pdf", "book", book, true},
		{"files/ab/" + book + ".exe", "", "", false},
		{"files/ff/" + book + ".epub", "", "", false},
		{"covers/cd/" + cover + ".jpg", "cover", cover, true},
		{"covers/cd/" + cover + "-w400.jpg", "cover", cover, true},
		{"covers/cd/" + cover + ".png", "", "", false},
		{"assets/cd/" + cover + ".webp", "asset", cover, true},
		{"tmp/book-" + book, "", "", false},
		{"books/" + book + ".epub", "", "", false},
	}
	for _, test := range cases {
		kind, hash, ok := classify(test.rel)
		if ok != test.ok || kind != test.kind || hash != test.hash {
			t.Fatalf("classify(%q) = %q, %q, %v; want %q, %q, %v",
				test.rel, kind, hash, ok, test.kind, test.hash, test.ok)
		}
	}
}

func TestIsDBSnapshot(t *testing.T) {
	if !isDBSnapshot("maintenance-20260102T030405.000000000Z-0123456789abcdef.db") {
		t.Fatal("expected a maintenance snapshot to match")
	}
	for _, name := range []string{
		"maintenance-20260102T030405Z.db",
		"maintenance-20260102T030405.000000000Z-0123.db",
		"backup-20260102T030405.000000000Z-0123456789abcdef.db",
		"maintenance-20260102T030405.000000000Z-0123456789abcdef.db.partial",
	} {
		if isDBSnapshot(name) {
			t.Fatalf("isDBSnapshot(%q) = true, want false", name)
		}
	}
}

func TestClientUploadsAndVerifies(t *testing.T) {
	var stored []byte
	var authorization string
	mux := http.NewServeMux()
	mux.HandleFunc("/dav/onedrive/", func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		switch r.Method {
		case http.MethodPut:
			body, err := io.ReadAll(r.Body)
			if err != nil {
				http.Error(w, "read", http.StatusInternalServerError)
				return
			}
			stored = body
			w.WriteHeader(http.StatusCreated)
		case http.MethodHead:
			if stored == nil {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Length", strconv.Itoa(len(stored)))
		case http.MethodGet:
			if stored == nil {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write(stored)
		case http.MethodDelete:
			stored = nil
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	base, err := url.Parse(server.URL + "/dav/onedrive")
	if err != nil {
		t.Fatal(err)
	}
	bridge := newClient(base, "user", "secret")
	ctx := context.Background()
	content := []byte("ebook")

	if err := bridge.Put(ctx, "files/ab/book.epub", bytes.NewReader(content), int64(len(content))); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(authorization, "Basic ") {
		t.Fatalf("authorization header = %q, want basic auth", authorization)
	}
	size, err := bridge.Head(ctx, "files/ab/book.epub")
	if err != nil || size != int64(len(content)) {
		t.Fatalf("Head = %d, %v; want %d", size, err, len(content))
	}
	body, length, err := bridge.Get(ctx, "files/ab/book.epub")
	if err != nil {
		t.Fatal(err)
	}
	read, err := io.ReadAll(body)
	_ = body.Close()
	if err != nil || !bytes.Equal(read, content) || length != int64(len(content)) {
		t.Fatalf("Get = %q (%d), %v", read, length, err)
	}
	if err := bridge.Delete(ctx, "files/ab/book.epub"); err != nil {
		t.Fatal(err)
	}
	if _, err := bridge.Head(ctx, "files/ab/book.epub"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Head after delete = %v, want ErrNotFound", err)
	}
	if err := bridge.Delete(ctx, "files/ab/book.epub"); err != nil {
		t.Fatalf("deleting a missing object must be tolerated: %v", err)
	}
}

type cloudFixture struct {
	service *Service
	blobs   *blobstore.Store
	writer  *sql.DB
	dir     string
}

func newCloudFixture(t *testing.T, handler http.Handler) *cloudFixture {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	for _, name := range []string{"files", "covers", "assets", "tmp", "backups"} {
		if err := os.MkdirAll(filepath.Join(dir, name), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	databases, err := db.Open(ctx, filepath.Join(dir, "pandalibrary.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = databases.Close() })
	runner, err := migrations.NewRunner(databases.Writer, filepath.Join(dir, "pandalibrary.db"), migrations.Files(), migrations.Options{AutoMigrate: true, Now: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	if err := runner.Up(ctx); err != nil {
		t.Fatal(err)
	}
	blobs, err := blobstore.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	base, err := url.Parse(server.URL + "/dav/onedrive")
	if err != nil {
		t.Fatal(err)
	}
	service, err := New(Options{
		Writer: databases.Writer, Reader: databases.Reader, Blobs: blobs, DataDir: dir,
		Targets:     []Target{{Name: "onedrive", BaseURL: base}},
		Concurrency: 1, DBSnapshots: 5,
		HotWindow: time.Hour, EvictAfter: time.Hour, FetchBlock: 5 * time.Second,
		TierEnabled: true, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	return &cloudFixture{service: service, blobs: blobs, writer: databases.Writer, dir: dir}
}

// seedBook publishes one book blob and returns its content hash.
func seedBook(t *testing.T, fixture *cloudFixture, content []byte) string {
	t.Helper()
	ctx := context.Background()
	staged, err := fixture.blobs.StageBook(ctx, bytes.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	if err := fixture.blobs.PublishBook(ctx, staged, "epub"); err != nil {
		t.Fatal(err)
	}
	if err := fixture.blobs.RemoveStaged(staged.Token); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.writer.ExecContext(ctx,
		`INSERT INTO libraries (id, name, slug, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		1, "Test", "test", 0, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.writer.ExecContext(ctx,
		`INSERT INTO books (id, library_id, title, sort_title, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		1, 1, "Book", "book", 0, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.writer.ExecContext(ctx,
		`INSERT INTO book_files (id, book_id, sha256, format, size_bytes, original_filename, created_at, is_default) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		1, 1, staged.SHA256, "epub", int64(len(content)), "book.epub", 0, 1); err != nil {
		t.Fatal(err)
	}
	return staged.SHA256
}

func markBackedUp(t *testing.T, fixture *cloudFixture, sha string, size int) string {
	t.Helper()
	rel, err := blobstore.BookPath(sha, "epub")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.writer.ExecContext(context.Background(), `
		INSERT INTO cloud_objects (target, rel_path, kind, sha256, size_bytes, status, updated_at, uploaded_at)
		VALUES (?, ?, ?, ?, ?, 'done', 0, 0)`, "onedrive", rel, "book", sha, int64(size)); err != nil {
		t.Fatal(err)
	}
	return rel
}

func TestSweepKeepsBlobWhenCloudCopyIsMissing(t *testing.T) {
	fixture := newCloudFixture(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	content := []byte("cold book bytes")
	sha := seedBook(t, fixture, content)
	markBackedUp(t, fixture, sha, len(content))

	if err := fixture.service.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	present, err := fixture.blobs.HasBook(sha, "epub")
	if err != nil {
		t.Fatal(err)
	}
	if !present {
		t.Fatal("evicted a blob whose cloud copy could not be verified")
	}
}

func TestSweepEvictsVerifiedColdBlob(t *testing.T) {
	content := []byte("cold book bytes")
	fixture := newCloudFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.Header().Set("Content-Length", strconv.Itoa(len(content)))
			return
		}
		http.NotFound(w, r)
	}))
	sha := seedBook(t, fixture, content)
	markBackedUp(t, fixture, sha, len(content))

	if err := fixture.service.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	present, err := fixture.blobs.HasBook(sha, "epub")
	if err != nil {
		t.Fatal(err)
	}
	if present {
		t.Fatal("expected a verified cold blob to be evicted")
	}
	var count int
	if err := fixture.writer.QueryRowContext(context.Background(), `SELECT count(*) FROM book_files WHERE sha256 = ?`, sha).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("book_files rows = %d, want the catalog row kept", count)
	}
}

func TestSweepStaysOffWithoutTargets(t *testing.T) {
	fixture := newCloudFixture(t, http.NotFoundHandler())
	content := []byte("cold book bytes")
	sha := seedBook(t, fixture, content)
	markBackedUp(t, fixture, sha, len(content))
	// An empty target set means tiering must not delete anything.
	if err := fixture.service.SetTargets(context.Background(), map[string]bool{"onedrive": false}); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	present, err := fixture.blobs.HasBook(sha, "epub")
	if err != nil {
		t.Fatal(err)
	}
	if !present {
		t.Fatal("evicted a blob while no target was enabled")
	}
}

func TestEnsureRestoresEvictedBlob(t *testing.T) {
	content := []byte("cold book bytes")
	fixture := newCloudFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		_, _ = w.Write(content)
	}))
	sha := seedBook(t, fixture, content)
	markBackedUp(t, fixture, sha, len(content))
	if err := fixture.blobs.WithPublicationLock(context.Background(), func() error {
		return fixture.blobs.RemoveBook(sha, "epub")
	}); err != nil {
		t.Fatal(err)
	}

	ready, err := fixture.service.Ensure(context.Background(), sha, "epub", int64(len(content)))
	if err != nil || !ready {
		t.Fatalf("Ensure = %v, %v; want a completed restore", ready, err)
	}
	present, err := fixture.blobs.HasBook(sha, "epub")
	if err != nil || !present {
		t.Fatalf("restored blob present = %v, %v", present, err)
	}
}

func TestEnsureRejectsMismatchedContent(t *testing.T) {
	content := []byte("real bytes")
	fixture := newCloudFixture(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("evil bytes"))
	}))
	sha := seedBook(t, fixture, content)
	markBackedUp(t, fixture, sha, len(content))
	if err := fixture.blobs.WithPublicationLock(context.Background(), func() error {
		return fixture.blobs.RemoveBook(sha, "epub")
	}); err != nil {
		t.Fatal(err)
	}

	ready, err := fixture.service.Ensure(context.Background(), sha, "epub", int64(len(content)))
	if ready || !errors.Is(err, ErrMismatch) {
		t.Fatalf("Ensure = %v, %v; want ErrMismatch", ready, err)
	}
	present, err := fixture.blobs.HasBook(sha, "epub")
	if err != nil || present {
		t.Fatalf("mismatched content must not be published; present = %v, %v", present, err)
	}
}

func TestEnsureReportsMissingCopy(t *testing.T) {
	fixture := newCloudFixture(t, http.NotFoundHandler())
	content := []byte("cold book bytes")
	sha := seedBook(t, fixture, content)
	if err := fixture.blobs.WithPublicationLock(context.Background(), func() error {
		return fixture.blobs.RemoveBook(sha, "epub")
	}); err != nil {
		t.Fatal(err)
	}
	if ready, err := fixture.service.Ensure(context.Background(), sha, "epub", int64(len(content))); ready || !errors.Is(err, ErrNoCopy) {
		t.Fatalf("Ensure = %v, %v; want ErrNoCopy", ready, err)
	}
}

func TestReconcileSkipsKnownObjects(t *testing.T) {
	fixture := newCloudFixture(t, http.NotFoundHandler())
	content := []byte("cold book bytes")
	sha := seedBook(t, fixture, content)
	rel, err := blobstore.BookPath(sha, "epub")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := fixture.service.Reconcile(ctx, []string{"onedrive"}); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.Reconcile(ctx, []string{"onedrive"}); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := fixture.writer.QueryRowContext(ctx, `SELECT count(*) FROM cloud_objects WHERE rel_path = ?`, rel).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("cloud_objects rows = %d, want 1 (idempotent reconcile)", count)
	}
}
