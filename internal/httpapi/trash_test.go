package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"

	"pandalibrary/internal/auth"
	"pandalibrary/internal/blobstore"
	"pandalibrary/internal/catalog"
	"pandalibrary/internal/trash"
)

func TestTrashHTTPBookLifecycleAndAuthorization(t *testing.T) {
	f := newCatalogHTTPFixture(t)
	ctx := context.Background()
	authn, err := auth.NewService(ctx, f.db.Writer, f.db.Reader, false)
	if err != nil {
		t.Fatal(err)
	}
	store, err := blobstore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	books, err := catalog.NewService(f.db.Writer, f.db.Reader, store)
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	f.router, err = NewRouter(RouterOptions{
		Database: f.db.Reader, Ready: func() bool { return true },
		Assets: fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("test")}},
		Logger: logger, MaxBodyBytes: 2 << 20,
		Mounts: []Mount{CatalogMount(books, authn, logger), TrashMount(trash.NewService(f.db.Writer), authn, logger)},
	})
	if err != nil {
		t.Fatal(err)
	}
	requireProblem(t, f.request(http.MethodGet, "/api/v1/trash", nil, nil, nil), http.StatusUnauthorized)
	requireProblem(t, f.request(http.MethodDelete, "/api/v1/books/101", nil, f.reader, nil), http.StatusForbidden)
	if res := f.request(http.MethodDelete, "/api/v1/books/101", nil, f.admin, nil); res.Code != http.StatusOK {
		t.Fatalf("delete book: %d %s", res.Code, res.Body.String())
	}
	requireProblem(t, f.request(http.MethodGet, "/api/v1/books/101", nil, f.reader, nil), http.StatusNotFound)
	res := f.request(http.MethodGet, "/api/v1/trash?type=book&search=Vis", nil, f.admin, nil)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"id":"101"`) {
		t.Fatalf("list trash: %d %s", res.Code, res.Body.String())
	}
	res = f.request(http.MethodGet, "/api/v1/trash?type=book", nil, f.reader, nil)
	if res.Code != http.StatusOK || strings.Contains(res.Body.String(), `"id":"101"`) {
		t.Fatalf("reader trash: %d %s", res.Code, res.Body.String())
	}
	body := `{"items":[{"type":"book","id":"101"}]}`
	requireProblem(t, f.request(http.MethodPost, "/api/v1/trash/restore", strings.NewReader(body), f.reader, nil), http.StatusForbidden)
	if res = f.request(http.MethodPost, "/api/v1/trash/restore", strings.NewReader(body), f.admin, nil); res.Code != http.StatusNoContent {
		t.Fatalf("restore book: %d %s", res.Code, res.Body.String())
	}
	if res = f.request(http.MethodGet, "/api/v1/books/101", nil, f.reader, nil); res.Code != http.StatusOK {
		t.Fatalf("restored book: %d %s", res.Code, res.Body.String())
	}
	requireProblem(t, f.request(http.MethodDelete, "/api/v1/trash", strings.NewReader(body), f.admin, nil), http.StatusNotFound)
}

// TestTrashHTTPFilterContract pins the GET contract: `filter` may repeat and
// returns the union of exactly those item types, while the legacy single `type`
// name keeps working and unknown filters are rejected.
func TestTrashHTTPFilterContract(t *testing.T) {
	f := newCatalogHTTPFixture(t)
	ctx := context.Background()
	authn, err := auth.NewService(ctx, f.db.Writer, f.db.Reader, false)
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	if _, err := f.db.Writer.ExecContext(ctx, `UPDATE books SET deleted_at = 100 WHERE id = 101`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Writer.ExecContext(ctx, `UPDATE book_files SET deleted_at = 200 WHERE id = 202`); err != nil {
		t.Fatal(err)
	}
	f.router, err = NewRouter(RouterOptions{
		Database: f.db.Reader, Ready: func() bool { return true },
		Assets: fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("test")}},
		Logger: logger, MaxBodyBytes: 2 << 20,
		Mounts: []Mount{TrashMount(trash.NewService(f.db.Writer), authn, logger)},
	})
	if err != nil {
		t.Fatal(err)
	}
	res := f.request(http.MethodGet, "/api/v1/trash?filter=book&filter=format", nil, f.admin, nil)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"type":"book"`) || !strings.Contains(res.Body.String(), `"type":"format"`) {
		t.Fatalf("repeated filters: %d %s", res.Code, res.Body.String())
	}
	if items := trashItems(t, res.Body.Bytes()); len(items) != 2 {
		t.Fatalf("repeated filters returned %+v", items)
	}
	// The trashed book keeps its library as restore target and exposes no cover
	// URL because a deleted book has no reachable cover endpoint.
	res = f.request(http.MethodGet, "/api/v1/trash?filter=book", nil, f.admin, nil)
	if res.Code != http.StatusOK || strings.Contains(res.Body.String(), `"type":"format"`) {
		t.Fatalf("single filter: %d %s", res.Code, res.Body.String())
	}
	if items := trashItems(t, res.Body.Bytes()); len(items) != 1 || items[0].Subtitle != "" || items[0].RestoreTo != "Main" ||
		items[0].Cover == nil || *items[0].Cover != (trash.Cover{Kind: "book", ID: 101, Title: "Visible"}) {
		t.Fatalf("book item = %+v", items)
	}
	// A file of a live book carries that book's cover endpoint as its cover.
	res = f.request(http.MethodGet, "/api/v1/trash?filter=format", nil, f.admin, nil)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"id":"202"`) || !strings.Contains(res.Body.String(), `"type":"format"`) {
		t.Fatalf("format filter: %d %s", res.Code, res.Body.String())
	}
	if items := trashItems(t, res.Body.Bytes()); len(items) != 1 || items[0].Subtitle != "PDF" || items[0].RestoreTo != "Main" ||
		items[0].Cover == nil || *items[0].Cover != (trash.Cover{Kind: "book", ID: 102, Title: "Hidden",
		URL: "/api/v1/books/102/cover?v=" + f.coverHash}) {
		t.Fatalf("format item = %+v", items)
	}
	// The parent book title stays searchable now that the subtitle no longer shows it.
	res = f.request(http.MethodGet, "/api/v1/trash?filter=format&search=Hidden", nil, f.admin, nil)
	if items := trashItems(t, res.Body.Bytes()); res.Code != http.StatusOK || len(items) != 1 || items[0].ID != "202" {
		t.Fatalf("format search by book title: %d %+v", res.Code, items)
	}
	// A file of a trashed book stays out of the format listing (file 201 of
	// trashed book 101).
	res = f.request(http.MethodGet, "/api/v1/trash?filter=format", nil, f.admin, nil)
	if strings.Contains(res.Body.String(), `"id":"201"`) {
		t.Fatalf("file of trashed book listed: %s", res.Body.String())
	}
	res = f.request(http.MethodGet, "/api/v1/trash?type=file", nil, f.admin, nil)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"type":"format"`) {
		t.Fatalf("legacy file type: %d %s", res.Code, res.Body.String())
	}
	res = f.request(http.MethodGet, "/api/v1/trash?type=annotation", nil, f.reader, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("legacy annotation type: %d %s", res.Code, res.Body.String())
	}
	for _, query := range []string{"filter=bogus", "filter=", "filter=book&filter=", "type=book&type=format"} {
		if res = f.request(http.MethodGet, "/api/v1/trash?"+query, nil, f.admin, nil); res.Code != http.StatusBadRequest {
			t.Fatalf("%s = %d %s", query, res.Code, res.Body.String())
		}
	}
}

// TestTrashHTTPNoteCarriesCommentBody pins the note payload: a commented
// highlight exposes the markdown comment body, a plain highlight omits the field
// so the client never renders an empty comment.
func TestTrashHTTPNoteCarriesCommentBody(t *testing.T) {
	f := newCatalogHTTPFixture(t)
	ctx := context.Background()
	authn, err := auth.NewService(ctx, f.db.Writer, f.db.Reader, false)
	if err != nil {
		t.Fatal(err)
	}
	note := "00000000-0000-0000-0000-000000000061"
	plain := "00000000-0000-0000-0000-000000000062"
	if _, err := f.db.Writer.ExecContext(ctx, `INSERT INTO highlights(
		id,user_id,book_id,locator,position,text,color,style,body_md,created_at,updated_at,deleted_at,rev) VALUES
		(?,2,101,'{}',0.4,'annotated passage','blue','highlight','annotated comment',1,2,3,1),
		(?,2,101,'{}',0.5,'plain passage','yellow','highlight','',1,2,4,1)`, note, plain); err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	f.router, err = NewRouter(RouterOptions{
		Database: f.db.Reader, Ready: func() bool { return true },
		Assets: fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("test")}},
		Logger: logger, MaxBodyBytes: 2 << 20,
		Mounts: []Mount{TrashMount(trash.NewService(f.db.Writer), authn, logger)},
	})
	if err != nil {
		t.Fatal(err)
	}
	res := f.request(http.MethodGet, "/api/v1/trash?filter=note", nil, f.reader, nil)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"id":"highlight:`+note+`"`) ||
		!strings.Contains(res.Body.String(), `"body":"annotated comment"`) {
		t.Fatalf("note payload: %d %s", res.Code, res.Body.String())
	}
	res = f.request(http.MethodGet, "/api/v1/trash?filter=highlight", nil, f.reader, nil)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"id":"highlight:`+plain+`"`) ||
		strings.Contains(res.Body.String(), `"body":`) {
		t.Fatalf("plain highlight payload: %d %s", res.Code, res.Body.String())
	}
}

// TestTrashHTTPBookRoles pins the role-derived book scope: readers can neither
// list nor mutate public-library book trash, editors restore but cannot purge,
// and owners purge.
func TestTrashHTTPBookRoles(t *testing.T) {
	f := newCatalogHTTPFixture(t)
	ctx := context.Background()
	authn, err := auth.NewService(ctx, f.db.Writer, f.db.Reader, false)
	if err != nil {
		t.Fatal(err)
	}
	store, err := blobstore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	books, err := catalog.NewService(f.db.Writer, f.db.Reader, store)
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	f.router, err = NewRouter(RouterOptions{
		Database: f.db.Reader, Ready: func() bool { return true },
		Assets: fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("test")}},
		Logger: logger, MaxBodyBytes: 2 << 20,
		Mounts: []Mount{CatalogMount(books, authn, logger), TrashMount(trash.NewService(f.db.Writer), authn, logger)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res := f.request(http.MethodDelete, "/api/v1/books/101", nil, f.admin, nil); res.Code != http.StatusOK {
		t.Fatalf("trash book: %d %s", res.Code, res.Body.String())
	}
	body := `{"items":[{"type":"book","id":"101"}]}`
	// The fixture's reader only has reader access to the public library.
	res := f.request(http.MethodGet, "/api/v1/trash?type=book", nil, f.reader, nil)
	if res.Code != http.StatusOK || strings.Contains(res.Body.String(), `"id":"101"`) {
		t.Fatalf("reader book trash: %d %s", res.Code, res.Body.String())
	}
	requireProblem(t, f.request(http.MethodPost, "/api/v1/trash/restore", strings.NewReader(body), f.reader, nil), http.StatusForbidden)
	requireProblem(t, f.request(http.MethodDelete, "/api/v1/trash", strings.NewReader(body), f.reader, nil), http.StatusForbidden)

	if _, err := f.db.Writer.ExecContext(ctx, `UPDATE library_access SET role = 'editor' WHERE library_id = 10 AND user_id = 2`); err != nil {
		t.Fatal(err)
	}
	res = f.request(http.MethodGet, "/api/v1/trash?type=book", nil, f.reader, nil)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"id":"101"`) {
		t.Fatalf("editor book trash: %d %s", res.Code, res.Body.String())
	}
	requireProblem(t, f.request(http.MethodDelete, "/api/v1/trash", strings.NewReader(body), f.reader, nil), http.StatusForbidden)
	if res = f.request(http.MethodPost, "/api/v1/trash/restore", strings.NewReader(body), f.reader, nil); res.Code != http.StatusNoContent {
		t.Fatalf("editor restore: %d %s", res.Code, res.Body.String())
	}

	// Re-trash the book and promote the other account to the library owner.
	if res = f.request(http.MethodDelete, "/api/v1/books/101", nil, f.admin, nil); res.Code != http.StatusOK {
		t.Fatalf("re-trash book: %d %s", res.Code, res.Body.String())
	}
	if _, err := f.db.Writer.ExecContext(ctx, `INSERT INTO library_access(library_id,user_id,granted_at,role) VALUES (10,3,1,'owner')`); err != nil {
		t.Fatal(err)
	}
	res = f.request(http.MethodGet, "/api/v1/trash?type=book", nil, f.other, nil)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"id":"101"`) {
		t.Fatalf("owner book trash: %d %s", res.Code, res.Body.String())
	}
	if res = f.request(http.MethodDelete, "/api/v1/trash", strings.NewReader(body), f.other, nil); res.Code != http.StatusNoContent {
		t.Fatalf("owner purge: %d %s", res.Code, res.Body.String())
	}
}

// TestTrashHTTPPersonalBookScope pins that a personal-library book is invisible
// to the administrator and reachable only by its own personal owner.
func TestTrashHTTPPersonalBookScope(t *testing.T) {
	f := newCatalogHTTPFixture(t)
	ctx := context.Background()
	authn, err := auth.NewService(ctx, f.db.Writer, f.db.Reader, false)
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	f.router, err = NewRouter(RouterOptions{
		Database: f.db.Reader, Ready: func() bool { return true },
		Assets: fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("test")}},
		Logger: logger, MaxBodyBytes: 2 << 20,
		Mounts: []Mount{TrashMount(trash.NewService(f.db.Writer), authn, logger)},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`INSERT INTO libraries(id,name,slug,kind,personal_owner_id,created_at,updated_at)
			VALUES (40,'Reader shelf','personal-40','personal',2,1,1)`,
		`INSERT INTO books(id,library_id,title,sort_title,owner_id,visibility,created_at,updated_at,deleted_at)
			VALUES (104,40,'Reader book','reader book',2,'private',1,1,200)`,
	} {
		if _, err := f.db.Writer.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	body := `{"items":[{"type":"book","id":"104"}]}`
	res := f.request(http.MethodGet, "/api/v1/trash?type=book", nil, f.admin, nil)
	if res.Code != http.StatusOK || strings.Contains(res.Body.String(), `"id":"104"`) {
		t.Fatalf("admin personal trash: %d %s", res.Code, res.Body.String())
	}
	requireProblem(t, f.request(http.MethodPost, "/api/v1/trash/restore", strings.NewReader(body), f.admin, nil), http.StatusNotFound)
	requireProblem(t, f.request(http.MethodDelete, "/api/v1/trash", strings.NewReader(body), f.admin, nil), http.StatusNotFound)
	res = f.request(http.MethodGet, "/api/v1/trash?type=book", nil, f.reader, nil)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"id":"104"`) {
		t.Fatalf("personal owner trash: %d %s", res.Code, res.Body.String())
	}
	if res = f.request(http.MethodDelete, "/api/v1/trash", strings.NewReader(body), f.reader, nil); res.Code != http.StatusNoContent {
		t.Fatalf("personal purge: %d %s", res.Code, res.Body.String())
	}
}

// TestTrashHTTPHiddenPersonalBookRequiresUnlock pins the session-driven private
// shelf: a hidden book of the reader's personal library stays out of the trash
// while the shelf is locked, and appears, restores and purges once the session
// unlocks it.
func TestTrashHTTPHiddenPersonalBookRequiresUnlock(t *testing.T) {
	f := newCatalogHTTPFixture(t)
	ctx := context.Background()
	authn, err := auth.NewService(ctx, f.db.Writer, f.db.Reader, false)
	if err != nil {
		t.Fatal(err)
	}
	personal, err := f.service.EnsurePersonalLibrary(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Writer.ExecContext(ctx, `INSERT INTO books(
		id,library_id,title,sort_title,owner_id,visibility,created_at,updated_at,deleted_at)
		VALUES (150,?,'Hidden personal','hidden personal',2,'private',1,1,200)`, personal); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Writer.ExecContext(ctx, `INSERT INTO book_hidden(user_id,book_id,hidden_by,created_at) VALUES (2,150,2,1)`); err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	f.router, err = NewRouter(RouterOptions{
		Database: f.db.Reader, Ready: func() bool { return true },
		Assets: fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("test")}},
		Logger: logger, MaxBodyBytes: 2 << 20,
		Mounts: []Mount{TrashMount(trash.NewService(f.db.Writer), authn, logger)},
	})
	if err != nil {
		t.Fatal(err)
	}
	body := `{"items":[{"type":"book","id":"150"}]}`
	res := f.request(http.MethodGet, "/api/v1/trash?type=book", nil, f.reader, nil)
	if res.Code != http.StatusOK || strings.Contains(res.Body.String(), `"id":"150"`) {
		t.Fatalf("locked hidden trash: %d %s", res.Code, res.Body.String())
	}
	requireProblem(t, f.request(http.MethodPost, "/api/v1/trash/restore", strings.NewReader(body), f.reader, nil), http.StatusNotFound)
	requireProblem(t, f.request(http.MethodDelete, "/api/v1/trash", strings.NewReader(body), f.reader, nil), http.StatusNotFound)

	if _, err := f.db.Writer.ExecContext(ctx, `UPDATE sessions SET private_shelf_unlocked = 1 WHERE user_id = 2`); err != nil {
		t.Fatal(err)
	}
	res = f.request(http.MethodGet, "/api/v1/trash?type=book", nil, f.reader, nil)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"id":"150"`) {
		t.Fatalf("unlocked hidden trash: %d %s", res.Code, res.Body.String())
	}
	if res = f.request(http.MethodPost, "/api/v1/trash/restore", strings.NewReader(body), f.reader, nil); res.Code != http.StatusNoContent {
		t.Fatalf("unlocked restore: %d %s", res.Code, res.Body.String())
	}
	var deleted int64
	if err := f.db.Reader.QueryRowContext(ctx, `SELECT COALESCE(deleted_at, 0) FROM books WHERE id = 150`).Scan(&deleted); err != nil || deleted != 0 {
		t.Fatalf("restored hidden personal book = %d %v", deleted, err)
	}
	if _, err := f.db.Writer.ExecContext(ctx, `UPDATE books SET deleted_at = 300 WHERE id = 150`); err != nil {
		t.Fatal(err)
	}
	if res = f.request(http.MethodDelete, "/api/v1/trash", strings.NewReader(body), f.reader, nil); res.Code != http.StatusNoContent {
		t.Fatalf("unlocked purge: %d %s", res.Code, res.Body.String())
	}
	var rows int
	if err := f.db.Reader.QueryRowContext(ctx, `SELECT count(*) FROM books WHERE id = 150`).Scan(&rows); err != nil || rows != 0 {
		t.Fatalf("unlocked purge left %d rows, %v", rows, err)
	}
}

// trashItems decodes the item list of a GET /api/v1/trash payload.
func trashItems(t *testing.T, body []byte) []trash.Item {
	t.Helper()
	var payload struct {
		Items []trash.Item `json:"items"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatal(err)
	}
	return payload.Items
}

// TestTrashHTTPLibraryRestoreChoice pins the restore-choice contract: a book
// whose library is trashed cannot be restored from the older `{items:[…]}` body,
// which answers 409 with the machine-readable `code` and the refs that need the
// decision, and the same request with a `library` choice succeeds.
func TestTrashHTTPLibraryRestoreChoice(t *testing.T) {
	f := newCatalogHTTPFixture(t)
	ctx := context.Background()
	authn, err := auth.NewService(ctx, f.db.Writer, f.db.Reader, false)
	if err != nil {
		t.Fatal(err)
	}
	// Library 10 is trashed, so the view hides book 101 without trashing it; the
	// book itself is trashed separately, which is the only way it reaches the trash.
	if _, err := f.db.Writer.ExecContext(ctx, `UPDATE libraries SET deleted_at = 100, updated_at = 100 WHERE id = 10`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Writer.ExecContext(ctx, `UPDATE books SET deleted_at = 200 WHERE id = 101`); err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	f.router, err = NewRouter(RouterOptions{
		Database: f.db.Reader, Ready: func() bool { return true },
		Assets: fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("test")}},
		Logger: logger, MaxBodyBytes: 2 << 20,
		Mounts: []Mount{TrashMount(trash.NewService(f.db.Writer), authn, logger)},
	})
	if err != nil {
		t.Fatal(err)
	}
	res := f.request(http.MethodGet, "/api/v1/trash?filter=library", nil, f.admin, nil)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"type":"library"`) ||
		!strings.Contains(res.Body.String(), `"title":"Main"`) {
		t.Fatalf("library trash list: %d %s", res.Code, res.Body.String())
	}
	body := `{"items":[{"type":"book","id":"101"}]}`
	res = f.request(http.MethodPost, "/api/v1/trash/restore", strings.NewReader(body), f.admin, nil)
	if res.Code != http.StatusConflict {
		t.Fatalf("restore without choice: %d %s", res.Code, res.Body.String())
	}
	problem := map[string]any{}
	if err := json.Unmarshal(res.Body.Bytes(), &problem); err != nil {
		t.Fatal(err)
	}
	if problem["code"] != "library_choice_required" || problem["detail"] == "" || problem["status"] != float64(http.StatusConflict) {
		t.Fatalf("choice problem = %+v", problem)
	}
	items, ok := problem["items"].([]any)
	if !ok || len(items) != 1 || items[0].(map[string]any)["id"] != "101" || items[0].(map[string]any)["type"] != "book" {
		t.Fatalf("choice items = %+v", problem["items"])
	}
	// The trash mount owns no book route, so the state of the book is read directly:
	// the rejected batch left the book trashed.
	var deleted int64
	if err := f.db.Reader.QueryRowContext(ctx, `SELECT COALESCE(deleted_at, 0) FROM books WHERE id = 101`).Scan(&deleted); err != nil || deleted == 0 {
		t.Fatalf("rejected restore changed the book: %d %v", deleted, err)
	}
	// A malformed choice is a request problem, not a conflict.
	for _, invalid := range []string{
		`{"items":[{"type":"book","id":"101"}],"library":{"action":"keep"}}`,
		`{"items":[{"type":"book","id":"101"}],"library":{"action":"restore","id":30}}`,
		`{"items":[{"type":"book","id":"101"}],"library":{"action":"move"}}`,
		`{"items":[{"type":"book","id":"101"}],"library":{"action":"restore","extra":1}}`,
	} {
		if res = f.request(http.MethodPost, "/api/v1/trash/restore", strings.NewReader(invalid), f.admin, nil); res.Code != http.StatusBadRequest {
			t.Fatalf("%s = %d %s", invalid, res.Code, res.Body.String())
		}
	}
	body = `{"items":[{"type":"book","id":"101"}],"library":{"action":"restore"}}`
	if res = f.request(http.MethodPost, "/api/v1/trash/restore", strings.NewReader(body), f.admin, nil); res.Code != http.StatusNoContent {
		t.Fatalf("choice restore: %d %s", res.Code, res.Body.String())
	}
	if res.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("restore cache header = %q", res.Header().Get("Cache-Control"))
	}
	if err := f.db.Reader.QueryRowContext(ctx, `SELECT count(*) FROM active_books WHERE id = 101`).Scan(&deleted); err != nil || deleted != 1 {
		t.Fatalf("restored book is not active: %d %v", deleted, err)
	}
}

// TestTrashHTTPBookLibraryFields pins the library hint a trashed book carries so
// the client can pre-empt the restore choice: a book of a trashed library exposes
// its `libraryId` and `libraryTrashed`, while a library row exposes neither
// book-only field.
func TestTrashHTTPBookLibraryFields(t *testing.T) {
	f := newCatalogHTTPFixture(t)
	ctx := context.Background()
	authn, err := auth.NewService(ctx, f.db.Writer, f.db.Reader, false)
	if err != nil {
		t.Fatal(err)
	}
	// Library 10 is trashed, so book 101 needs the restore choice; the book itself
	// is trashed separately, which is the only way it reaches the trash.
	if _, err := f.db.Writer.ExecContext(ctx, `UPDATE libraries SET deleted_at = 100, updated_at = 100 WHERE id = 10`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Writer.ExecContext(ctx, `UPDATE books SET deleted_at = 200 WHERE id = 101`); err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	f.router, err = NewRouter(RouterOptions{
		Database: f.db.Reader, Ready: func() bool { return true },
		Assets: fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("test")}},
		Logger: logger, MaxBodyBytes: 2 << 20,
		Mounts: []Mount{TrashMount(trash.NewService(f.db.Writer), authn, logger)},
	})
	if err != nil {
		t.Fatal(err)
	}
	res := f.request(http.MethodGet, "/api/v1/trash?filter=book&filter=library", nil, f.admin, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("trash list: %d %s", res.Code, res.Body.String())
	}
	var payload struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	var book, library map[string]any
	for _, item := range payload.Items {
		switch item["type"] {
		case "book":
			book = item
		case "library":
			library = item
		}
	}
	if book == nil || book["libraryId"] != float64(10) || book["libraryTrashed"] != true {
		t.Fatalf("book library hint = %+v", book)
	}
	if library == nil {
		t.Fatalf("library row missing from %s", res.Body.String())
	}
	for _, field := range []string{"libraryId", "libraryTrashed"} {
		if _, ok := library[field]; ok {
			t.Fatalf("library row carries book-only field %q: %+v", field, library)
		}
	}
}
