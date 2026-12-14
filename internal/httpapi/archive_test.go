package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"

	"pandalibrary/internal/auth"
	"pandalibrary/internal/catalog"
	"pandalibrary/internal/reading"
)

// newArchiveHTTPFixture mounts the catalog and reading APIs on the shared
// catalog fixture so archive tests can cover both the catalog and reading sides.
func newArchiveHTTPFixture(t *testing.T) catalogHTTPFixture {
	t.Helper()
	f := newCatalogHTTPFixture(t)
	ctx := context.Background()
	authn, err := auth.NewService(ctx, f.db.Writer, f.db.Reader, false)
	if err != nil {
		t.Fatal(err)
	}
	readingService, err := reading.NewService(f.db.Writer, f.db.Reader)
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	f.router, err = NewRouter(RouterOptions{
		Database: f.db.Reader, Ready: func() bool { return true },
		Assets: fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("test")}},
		Logger: logger, MaxBodyBytes: 2 << 20,
		Mounts: []Mount{CatalogMount(f.service, authn, logger), ReadingMount(readingService, authn, logger)},
	})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func decodeArchivePage(t *testing.T, body []byte) catalog.Page[catalog.Book] {
	t.Helper()
	var page catalog.Page[catalog.Book]
	if err := json.Unmarshal(body, &page); err != nil {
		t.Fatal(err)
	}
	return page
}

func decodeArchiveBook(t *testing.T, body []byte) catalog.Book {
	t.Helper()
	var payload struct {
		Book catalog.Book `json:"book"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatal(err)
	}
	return payload.Book
}

func pageHasBook(page catalog.Page[catalog.Book], id int64) bool {
	for _, item := range page.Items {
		if item.ID == id {
			return true
		}
	}
	return false
}

func TestArchiveHTTPLifecycle(t *testing.T) {
	f := newArchiveHTTPFixture(t)

	// Non-administrators cannot archive or unarchive.
	if res := f.request(http.MethodPost, "/api/v1/admin/books/101/archive", nil, f.reader, nil); res.Code != http.StatusForbidden {
		t.Fatalf("reader archive = %d %s", res.Code, res.Body.String())
	}
	if res := f.request(http.MethodPost, "/api/v1/admin/books/101/unarchive", nil, f.reader, nil); res.Code != http.StatusForbidden {
		t.Fatalf("reader unarchive = %d %s", res.Code, res.Body.String())
	}

	if res := f.request(http.MethodPost, "/api/v1/admin/books/101/archive", nil, f.admin, nil); res.Code != http.StatusNoContent {
		t.Fatalf("archive = %d %s", res.Code, res.Body.String())
	}

	// The archived book leaves the catalog listing and the active count.
	res := f.request(http.MethodGet, "/api/v1/books?library_id=10", nil, f.admin, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("list books = %d %s", res.Code, res.Body.String())
	}
	if page := decodeArchivePage(t, res.Body.Bytes()); pageHasBook(page, 101) {
		t.Fatalf("archived book still listed: %s", res.Body.String())
	}
	res = f.request(http.MethodGet, "/api/v1/books/count", nil, f.admin, nil)
	if res.Code != http.StatusOK || res.Body.String() != "{\"count\":1}\n" {
		t.Fatalf("active count = %d %s", res.Code, res.Body.String())
	}
	var active int
	if err := f.db.Reader.QueryRow(`SELECT count(*) FROM active_books WHERE id = 101`).Scan(&active); err != nil || active != 0 {
		t.Fatalf("active_books row = %d, %v", active, err)
	}

	// The detail stays readable as metadata only.
	res = f.request(http.MethodGet, "/api/v1/books/101", nil, f.reader, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("archived detail = %d %s", res.Code, res.Body.String())
	}
	book := decodeArchiveBook(t, res.Body.Bytes())
	if !book.Unavailable || len(book.Files) != 0 || book.CanEdit || book.CanDelete || book.CanCopy {
		t.Fatalf("archived detail = %+v", book)
	}

	// Write paths still require a live book; read paths do not.
	progress := `{"book_id":101,"book_file_id":201,"percentage":0.5,"updated_at":1000}`
	if res := readingHTTPRequest(t, f.router, http.MethodPost, "/api/v1/reading/progress", progress, f.reader, ""); res.Code != http.StatusNotFound {
		t.Fatalf("archived progress write = %d %s", res.Code, res.Body.String())
	}
	if res := f.request(http.MethodGet, "/api/v1/me/books/101", nil, f.reader, nil); res.Code != http.StatusOK {
		t.Fatalf("archived book state = %d %s", res.Code, res.Body.String())
	}
	// Visibility is a write path: an archived book is a tombstone, so even an
	// administrator must get 404 instead of a no-op success.
	if res := f.request(http.MethodPut, "/api/v1/books/101/visibility",
		strings.NewReader(`{"visibility":"public"}`), f.admin, map[string]string{"Content-Type": "application/json"}); res.Code != http.StatusNotFound {
		t.Fatalf("archived visibility write = %d %s", res.Code, res.Body.String())
	}

	// The admin archive listing includes the archived book; non-admins are refused.
	res = f.request(http.MethodGet, "/api/v1/admin/archived-books", nil, f.admin, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("archived list = %d %s", res.Code, res.Body.String())
	}
	var archived catalog.ArchivedBooks
	if err := json.Unmarshal(res.Body.Bytes(), &archived); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range archived.Items {
		if item.ID == 101 {
			found = true
		}
	}
	if !found || archived.Total < 1 {
		t.Fatalf("archived list = %+v", archived)
	}
	if res := f.request(http.MethodGet, "/api/v1/admin/archived-books", nil, f.reader, nil); res.Code != http.StatusForbidden {
		t.Fatalf("reader archived list = %d %s", res.Code, res.Body.String())
	}

	// Unarchiving puts the book and its files back into the catalog.
	if res := f.request(http.MethodPost, "/api/v1/admin/books/101/unarchive", nil, f.admin, nil); res.Code != http.StatusNoContent {
		t.Fatalf("unarchive = %d %s", res.Code, res.Body.String())
	}
	res = f.request(http.MethodGet, "/api/v1/books?library_id=10", nil, f.admin, nil)
	if page := decodeArchivePage(t, res.Body.Bytes()); !pageHasBook(page, 101) {
		t.Fatalf("unarchived book missing from list: %s", res.Body.String())
	}
	res = f.request(http.MethodGet, "/api/v1/books/101", nil, f.reader, nil)
	book = decodeArchiveBook(t, res.Body.Bytes())
	if book.Unavailable || len(book.Files) == 0 {
		t.Fatalf("unarchived detail = %+v", book)
	}
}

func TestArchiveHTTPLockedPersonalShelfDetail(t *testing.T) {
	f := newArchiveHTTPFixture(t)
	ctx := context.Background()
	personal, err := f.service.EnsurePersonalLibrary(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	// The shared archive fixture has no personal-shelf book, so seed one for
	// the reader and archive it without going through the admin endpoint
	// (administrators cannot see another user's personal shelf).
	if _, err := f.db.Writer.ExecContext(ctx, `INSERT INTO books
		(id, library_id, title, sort_title, owner_id, visibility, created_at, updated_at, archived_at)
		VALUES (160, ?, 'Shelved', 'shelved', 2, 'private', 1, 1, 1)`, personal); err != nil {
		t.Fatal(err)
	}
	// While the private shelf stays locked, include_hidden must not widen the
	// archived personal book's metadata read.
	if res := f.request(http.MethodGet, "/api/v1/books/160?include_hidden=1", nil, f.reader, nil); res.Code != http.StatusForbidden {
		t.Fatalf("locked archived personal book = %d %s", res.Code, res.Body.String())
	}
	if _, err := f.db.Writer.ExecContext(ctx, `UPDATE sessions SET private_shelf_unlocked = 1 WHERE user_id = 2`); err != nil {
		t.Fatal(err)
	}
	res := f.request(http.MethodGet, "/api/v1/books/160?include_hidden=1", nil, f.reader, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("unlocked archived personal book = %d %s", res.Code, res.Body.String())
	}
	if book := decodeArchiveBook(t, res.Body.Bytes()); !book.Unavailable || len(book.Files) != 0 {
		t.Fatalf("archived personal book = %+v", book)
	}
}

func TestArchiveHTTPKeepsReadingState(t *testing.T) {
	f := newArchiveHTTPFixture(t)
	progress := `{"book_id":101,"book_file_id":201,"percentage":0.4,` +
		`"locator":{"type":"cfi","value":"epubcfi(/6/2)"},"device":"web","device_id":"device-a","updated_at":1000}`
	if res := readingHTTPRequest(t, f.router, http.MethodPost, "/api/v1/reading/progress", progress, f.reader, ""); res.Code != http.StatusOK {
		t.Fatalf("progress seed = %d %s", res.Code, res.Body.String())
	}
	if res := f.request(http.MethodPost, "/api/v1/admin/books/101/archive", nil, f.admin, nil); res.Code != http.StatusNoContent {
		t.Fatalf("archive = %d %s", res.Code, res.Body.String())
	}

	res := f.request(http.MethodGet, "/api/v1/me/books/101", nil, f.reader, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("archived book state = %d %s", res.Code, res.Body.String())
	}
	var state reading.BookState
	if err := json.Unmarshal(res.Body.Bytes(), &state); err != nil {
		t.Fatal(err)
	}
	if state.Progress == nil || state.Progress.Percentage != 0.4 {
		t.Fatalf("archived progress = %+v", state.Progress)
	}
	if state.UserBook == nil || state.UserBook.Status != "reading" {
		t.Fatalf("archived user book = %+v", state.UserBook)
	}
	if res := f.request(http.MethodGet, "/api/v1/me/books/101/reading-summary", nil, f.reader, nil); res.Code != http.StatusOK {
		t.Fatalf("archived reading summary = %d %s", res.Code, res.Body.String())
	}
	if res := f.request(http.MethodGet, "/api/v1/reading/progress/101", nil, f.reader, nil); res.Code != http.StatusOK {
		t.Fatalf("archived progress read = %d %s", res.Code, res.Body.String())
	}
}
