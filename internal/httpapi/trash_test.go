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
		URL: "/api/v1/books/102/cover"}) {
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
