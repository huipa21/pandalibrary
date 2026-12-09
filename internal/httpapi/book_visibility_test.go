package httpapi

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"pandalibrary/internal/catalog"
)

// allowQuota permits every move so HTTP tests can focus on authorization.
type allowQuota struct{}

func (allowQuota) CheckPersonal(context.Context, *sql.Tx, int64, int64, int64, int64, int64) error {
	return nil
}

// denyQuota rejects every private-shelf check as a quota failure. It also
// implements QuotaExceeded so writeQuotaProblem can map the resource.
type denyQuota struct{ resource string }

func (q denyQuota) Error() string { return "quota exceeded: " + q.resource }

func (q denyQuota) QuotaExceeded() (string, int64, int64, int64) {
	return q.resource, 10, 9, 1
}

func (q denyQuota) CheckPersonal(context.Context, *sql.Tx, int64, int64, int64, int64, int64) error {
	return q
}

func TestBookVisibilityHTTP(t *testing.T) {
	f := newCatalogHTTPFixture(t)
	for _, test := range []struct {
		name   string
		cookie *http.Cookie
		body   string
		want   int
	}{
		{"anonymous", nil, `{"visibility":"private"}`, 401},
		{"reader-not-editor", f.reader, `{"visibility":"private"}`, 403},
		{"admin-cannot-privatize", f.admin, `{"visibility":"private"}`, 400},
		{"invalid", f.reader, `{"visibility":"library"}`, 400},
		{"missing", f.reader, `{}`, 400},
		{"null", f.reader, `{"visibility":null}`, 400},
		{"unknown-field", f.reader, `{"visibility":"private","owner_id":3}`, 400},
		{"admin-public-noop", f.admin, `{"visibility":"public"}`, 200},
	} {
		t.Run(test.name, func(t *testing.T) {
			response := f.request(http.MethodPut, "/api/v1/books/101/visibility", strings.NewReader(test.body), test.cookie, map[string]string{"Content-Type": "application/json"})
			if response.Code != test.want {
				t.Fatalf("%d: %s", response.Code, response.Body.String())
			}
			if response.Code == 200 {
				var body struct {
					Book catalog.Book `json:"book"`
				}
				if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || body.Book.Visibility != "public" ||
					body.Book.CanManageVisibility {
					t.Fatalf("body=%+v err=%v", body, err)
				}
			}
		})
	}
	for _, suffix := range []string{"", "/cover", "/files/201"} {
		response := f.request(http.MethodGet, "/api/v1/books/101"+suffix, nil, f.other, nil)
		if response.Code != 404 {
			t.Fatalf("inaccessible %s: %d %s", suffix, response.Code, response.Body.String())
		}
	}
}

func TestPersonalBookVisibilityHTTP(t *testing.T) {
	f := newCatalogHTTPFixture(t)
	ctx := context.Background()
	personal, err := f.service.EnsurePersonalLibrary(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Writer.ExecContext(ctx, `INSERT INTO books (id,library_id,title,sort_title,owner_id,visibility,created_at,updated_at)
		VALUES (150,?,'Mine','mine',2,'private',1,1)`, personal); err != nil {
		t.Fatal(err)
	}
	readerBook := f.request(http.MethodGet, "/api/v1/books/150", nil, f.reader, nil)
	var got struct {
		Book catalog.Book `json:"book"`
	}
	if readerBook.Code != http.StatusOK || json.Unmarshal(readerBook.Body.Bytes(), &got) != nil ||
		got.Book.Visibility != "private" || got.Book.CanManageVisibility {
		t.Fatalf("personal book = %d %+v", readerBook.Code, got)
	}
	response := f.request(http.MethodPut, "/api/v1/books/150/visibility", strings.NewReader(`{"visibility":"public"}`),
		f.reader, map[string]string{"Content-Type": "application/json"})
	if response.Code != http.StatusBadRequest {
		t.Fatalf("personal publish = %d %s", response.Code, response.Body.String())
	}
	response = f.request(http.MethodPut, "/api/v1/books/150/visibility", strings.NewReader(`{"visibility":"private"}`),
		f.reader, map[string]string{"Content-Type": "application/json"})
	if response.Code != http.StatusOK {
		t.Fatalf("personal private no-op = %d %s", response.Code, response.Body.String())
	}
	for _, cookie := range []*http.Cookie{f.admin, f.other} {
		if response := f.request(http.MethodGet, "/api/v1/books/150", nil, cookie, nil); response.Code != http.StatusNotFound {
			t.Fatalf("personal book exposed: %d %s", response.Code, response.Body.String())
		}
	}
}

func TestOwnerlessBookVisibilityHTTP(t *testing.T) {
	f := newCatalogHTTPFixture(t)
	for _, test := range []struct {
		name   string
		cookie *http.Cookie
	}{
		{"reader", f.reader},
		{"admin", f.admin},
	} {
		t.Run(test.name, func(t *testing.T) {
			response := f.request(http.MethodGet, "/api/v1/books/101", nil, test.cookie, nil)
			var body struct {
				Book catalog.Book `json:"book"`
			}
			if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &body) != nil ||
				body.Book.OwnerID != nil || body.Book.Visibility != "public" || body.Book.CanManageVisibility {
				t.Fatalf("response=%d book=%+v", response.Code, body.Book)
			}
		})
	}
	change := func(cookie *http.Cookie, visibility string) *httptest.ResponseRecorder {
		return f.request(http.MethodPut, "/api/v1/books/101/visibility",
			strings.NewReader(`{"visibility":"`+visibility+`"}`), cookie, map[string]string{"Content-Type": "application/json"})
	}
	if code := change(f.reader, "private").Code; code != http.StatusForbidden {
		t.Fatalf("reader claimed ownerless book: %d", code)
	}
	if code := change(f.admin, "private").Code; code != http.StatusBadRequest {
		t.Fatalf("admin privatized ownerless public book: %d", code)
	}
	if code := change(f.admin, "public").Code; code != http.StatusOK {
		t.Fatalf("admin could not claim book: %d", code)
	}
	book := f.request(http.MethodGet, "/api/v1/books/101", nil, f.reader, nil)
	if book.Code != http.StatusOK {
		t.Fatalf("reader cannot see claimed public book: %d", book.Code)
	}
}

func TestDirectUploadRejectsPersonalAndPrivate(t *testing.T) {
	f, _, _ := importFixture(t, 1<<20)
	ctx := context.Background()
	personal, err := f.service.EnsurePersonalLibrary(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	upload := func(library, visibility string) int {
		parts := []uploadPart{{name: "library_id", data: library}, {name: "file", filename: "Reject.fb2",
			data: `<FictionBook><description><title-info/></description></FictionBook>`}}
		if visibility != "" {
			parts = append(parts, uploadPart{name: "visibility", data: visibility})
		}
		body, kind := multipartBody(t, parts...)
		return f.request(http.MethodPost, "/api/v1/uploads", bytes.NewReader(body), f.admin, map[string]string{"Content-Type": kind}).Code
	}
	if code := upload(fmt.Sprintf("%d", personal), ""); code != http.StatusBadRequest {
		t.Fatalf("admin direct upload to own personal library = %d, want 400", code)
	}
	if code := upload("10", "private"); code != http.StatusBadRequest {
		t.Fatalf("admin private direct upload = %d, want 400", code)
	}
	if code := upload("10", "public"); code != http.StatusAccepted {
		t.Fatalf("admin public direct upload = %d, want 202", code)
	}
}

func TestUploadHTTPVisibilityPersistence(t *testing.T) {
	for _, visibility := range []string{"public", "private", ""} {
		t.Run("direct-"+visibility, func(t *testing.T) {
			f, service, _ := importFixture(t, 1<<20)
			parts := []uploadPart{{name: "library_id", data: "10"}, {name: "file", filename: "Visibility.fb2", data: `<FictionBook><description><title-info><book-title>Sharing</book-title></title-info></description></FictionBook>`}}
			if visibility != "" {
				parts = append(parts, uploadPart{name: "visibility", data: visibility})
			}

			body, kind := multipartBody(t, parts...)
			response := f.request(http.MethodPost, "/api/v1/uploads", bytes.NewReader(body), f.admin, map[string]string{"Content-Type": kind})
			if visibility == "private" {
				// A public library only accepts shared uploads; a private book
				// belongs on the personal shelf endpoint.
				requireProblem(t, response, http.StatusBadRequest)
				return
			}
			if response.Code != 202 {
				t.Fatalf("upload=%d %s", response.Code, response.Body.String())
			}
			if err := service.Start(context.Background()); err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(5 * time.Second)
			for {
				var owner int64
				var got string
				err := f.db.Reader.QueryRow(`SELECT owner_id,visibility FROM books WHERE title='Sharing'`).Scan(&owner, &got)
				if err == nil {
					want := visibility
					if want == "" || want == "public" {
						want = "library"
					}
					if owner != 1 || got != want {
						t.Fatalf("owner=%d visibility=%s", owner, got)
					}
					break
				}
				if time.Now().After(deadline) {
					t.Fatal(err)
				}
				time.Sleep(10 * time.Millisecond)
			}
		})
		t.Run("heap-"+visibility, func(t *testing.T) {
			f, _ := bookheapFixture(t, 1<<20)
			// Bookheap uploads stage as shared 'library' items; assignment keeps that.
			response := f.heapUpload(t, uploadPart{name: "file", filename: "Visibility.epub", data: heapEPUB(t, visibility)})
			defer response.Body.Close()
			if response.StatusCode != 201 {
				t.Fatalf("heap upload=%d", response.StatusCode)
			}
			var owner int64
			var got string
			if err := f.db.Reader.QueryRow(`SELECT added_by,visibility FROM bookheap_items`).Scan(&owner, &got); err != nil {
				t.Fatal(err)
			}
			if owner != 1 || got != "library" {
				t.Fatalf("owner=%d visibility=%s", owner, got)
			}
		})
	}
	for _, endpoint := range []string{"direct", "heap"} {
		t.Run(endpoint+"-invalid", func(t *testing.T) {
			f, _, _ := importFixture(t, 1<<20)
			target := "/api/v1/uploads"
			parts := []uploadPart{{name: "library_id", data: "10"}, {name: "visibility", data: "library"}, {name: "file", filename: "bad.fb2", data: "x"}}
			if endpoint == "heap" {
				f, _ = bookheapFixture(t, 1<<20)
				target = "/api/v1/admin/bookheap/files"
				parts = []uploadPart{{name: "file", filename: "bad.epub", data: heapEPUB(t, "bad")}, {name: "visibility", data: "library"}}
			}
			body, kind := multipartBody(t, parts...)
			response := f.request(http.MethodPost, target, bytes.NewReader(body), f.admin, map[string]string{"Content-Type": kind})
			if response.Code != 400 {
				t.Fatal(fmt.Sprintf("invalid upload=%d %s", response.Code, response.Body.String()))
			}
		})
	}
}

func TestPrivateShelfHTTPAndIncludeHidden(t *testing.T) {
	f := newCatalogHTTPFixture(t)
	ctx := context.Background()
	personal, err := f.service.EnsurePersonalLibrary(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Writer.ExecContext(ctx, `INSERT INTO books (id,library_id,title,sort_title,owner_id,visibility,created_at,updated_at)
		VALUES (150,?,'Mine','mine',2,'private',1,1)`, personal); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Writer.ExecContext(ctx, `INSERT INTO book_hidden (user_id,book_id,hidden_by,created_at) VALUES (2,150,2,1)`); err != nil {
		t.Fatal(err)
	}
	shelf := f.request(http.MethodGet, "/api/v1/me/private-shelf", nil, f.reader, nil)
	var shelfBody struct {
		Library  catalog.Library `json:"library"`
		Unlocked bool            `json:"unlocked"`
	}
	if shelf.Code != http.StatusOK || json.Unmarshal(shelf.Body.Bytes(), &shelfBody) != nil ||
		shelfBody.Library.Kind != "personal" || shelfBody.Library.Name != "Private Shelf 2" || shelfBody.Unlocked {
		t.Fatalf("private shelf = %d %+v", shelf.Code, shelfBody)
	}
	if response := f.request(http.MethodGet, fmt.Sprintf("/api/v1/books?library_id=%d", personal), nil, f.reader, nil); response.Code != http.StatusOK ||
		strings.Contains(response.Body.String(), `"id":150`) {
		t.Fatalf("hidden book leaked into default list: %d %s", response.Code, response.Body.String())
	}
	requireProblem(t, f.request(http.MethodGet, fmt.Sprintf("/api/v1/books?library_id=%d&include_hidden=1", personal), nil, f.reader, nil), http.StatusForbidden)
	requireProblem(t, f.request(http.MethodGet, "/api/v1/books/150?include_hidden=1", nil, f.reader, nil), http.StatusForbidden)

	if _, err := f.db.Writer.ExecContext(ctx, `UPDATE sessions SET private_shelf_unlocked = 1 WHERE user_id = 2`); err != nil {
		t.Fatal(err)
	}
	shelf = f.request(http.MethodGet, "/api/v1/me/private-shelf", nil, f.reader, nil)
	if shelf.Code != http.StatusOK || json.Unmarshal(shelf.Body.Bytes(), &shelfBody) != nil || !shelfBody.Unlocked {
		t.Fatalf("unlocked shelf = %d %+v", shelf.Code, shelfBody)
	}
	listed := f.request(http.MethodGet, fmt.Sprintf("/api/v1/books?library_id=%d&include_hidden=1", personal), nil, f.reader, nil)
	if listed.Code != http.StatusOK || !strings.Contains(listed.Body.String(), `"id":150`) ||
		!strings.Contains(listed.Body.String(), `"hidden":true`) {
		t.Fatalf("include_hidden list = %d %s", listed.Code, listed.Body.String())
	}
	detail := f.request(http.MethodGet, "/api/v1/books/150?include_hidden=1", nil, f.reader, nil)
	if detail.Code != http.StatusOK {
		t.Fatalf("include_hidden detail = %d %s", detail.Code, detail.Body.String())
	}
	// While unlocked, the plain detail lookup resolves the viewer's own hidden
	// personal book without an include_hidden parameter.
	unlockedDetail := f.request(http.MethodGet, "/api/v1/books/150", nil, f.reader, nil)
	if unlockedDetail.Code != http.StatusOK || !strings.Contains(unlockedDetail.Body.String(), `"hidden":true`) {
		t.Fatalf("unlocked detail = %d %s", unlockedDetail.Code, unlockedDetail.Body.String())
	}
	requireProblem(t, f.request(http.MethodGet, "/api/v1/books?library_id=10&include_hidden=1", nil, f.reader, nil), http.StatusForbidden)

	// Re-locking restores the locked contract: the hidden personal book is
	// invisible by ID again, and include_hidden on the personal shelf is
	// forbidden rather than merely filtering the book out, matching the
	// locked-state assertions above.
	if _, err := f.db.Writer.ExecContext(ctx, `UPDATE sessions SET private_shelf_unlocked = 0 WHERE user_id = 2`); err != nil {
		t.Fatal(err)
	}
	requireProblem(t, f.request(http.MethodGet, "/api/v1/books/150", nil, f.reader, nil), http.StatusNotFound)
	requireProblem(t, f.request(http.MethodGet, fmt.Sprintf("/api/v1/books?library_id=%d&include_hidden=1", personal), nil, f.reader, nil), http.StatusForbidden)
}

func TestBookFileUploadPermissionHTTP(t *testing.T) {
	f, _, _ := importFixture(t, 1<<20)
	ctx := context.Background()
	upload := func(bookID string) *httptest.ResponseRecorder {
		body, kind := multipartBody(t, uploadPart{name: "file", filename: "Extra.fb2",
			data: `<FictionBook><description><title-info/></description></FictionBook>`})
		return f.request(http.MethodPost, "/api/v1/books/"+bookID+"/files", bytes.NewReader(body), f.reader,
			map[string]string{"Content-Type": kind})
	}
	if response := upload("101"); response.Code != http.StatusForbidden {
		t.Fatalf("reader attached file = %d %s", response.Code, response.Body.String())
	}
	if err := f.service.SetMemberRole(ctx, catalog.Viewer{UserID: 1, IsAdmin: true}, 10, 2, catalog.LibraryRoleEditor); err != nil {
		t.Fatal(err)
	}
	if response := upload("101"); response.Code != http.StatusAccepted {
		t.Fatalf("editor attached file = %d %s", response.Code, response.Body.String())
	}
	personal, err := f.service.EnsurePersonalLibrary(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Writer.ExecContext(ctx, `INSERT INTO books (id,library_id,title,sort_title,owner_id,visibility,created_at,updated_at)
		VALUES (150,?,'Mine','mine',2,'private',1,1)`, personal); err != nil {
		t.Fatal(err)
	}
	if response := upload("150"); response.Code != http.StatusAccepted {
		t.Fatalf("personal owner attached file = %d %s", response.Code, response.Body.String())
	}
}

func TestBookMoveHTTP(t *testing.T) {
	f := newCatalogHTTPFixture(t)
	ctx := context.Background()
	f.service.SetQuota(allowQuota{})
	personal, err := f.service.EnsurePersonalLibrary(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Writer.ExecContext(ctx, `UPDATE books SET added_by = 2 WHERE id = 101`); err != nil {
		t.Fatal(err)
	}
	move := func(cookie *http.Cookie, body string) *httptest.ResponseRecorder {
		return f.request(http.MethodPost, "/api/v1/books/101/move", strings.NewReader(body), cookie,
			map[string]string{"Content-Type": "application/json"})
	}
	response := move(f.reader, fmt.Sprintf(`{"library_id":%d}`, personal))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"visibility":"private"`) {
		t.Fatalf("move to personal = %d %s", response.Code, response.Body.String())
	}
	requireProblem(t, move(f.reader, fmt.Sprintf(`{"library_id":%d}`, personal)), http.StatusBadRequest)
	requireProblem(t, move(f.reader, `{}`), http.StatusBadRequest)
	// The reader is only a reader in library 10, so moving back needs an editor role.
	requireProblem(t, move(f.reader, `{"library_id":10}`), http.StatusForbidden)
	if response := f.request(http.MethodPut, "/api/v1/admin/libraries/10/access/2", strings.NewReader(`{"role":"editor"}`),
		f.admin, map[string]string{"Content-Type": "application/json"}); response.Code != http.StatusOK {
		t.Fatalf("grant editor = %d %s", response.Code, response.Body.String())
	}
	response = move(f.reader, `{"library_id":10}`)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"visibility":"public"`) {
		t.Fatalf("move to public = %d %s", response.Code, response.Body.String())
	}
	// An editor cannot move someone else's upload into their personal shelf.
	// Book 102 is admin's private book, so use a fresh public book uploaded by
	// admin that the reader (now an editor) can still see.
	if _, err := f.db.Writer.ExecContext(ctx, `INSERT INTO books
		(id, library_id, title, sort_title, added_by, created_at, updated_at)
		VALUES (160, 10, 'Uploaded by admin', 'uploaded by admin', 1, 1, 1)`); err != nil {
		t.Fatal(err)
	}
	other := f.request(http.MethodPost, "/api/v1/books/160/move", strings.NewReader(fmt.Sprintf(`{"library_id":%d}`, personal)),
		f.reader, map[string]string{"Content-Type": "application/json"})
	if other.Code != http.StatusForbidden {
		t.Fatalf("non-uploader move = %d %s", other.Code, other.Body.String())
	}
	requireProblem(t, f.request(http.MethodPost, "/api/v1/books/101/move", strings.NewReader(`{"library_id":10}`),
		f.reader, map[string]string{"Sec-Fetch-Site": "cross-site", "Content-Type": "application/json"}), http.StatusForbidden)
}

func TestBookMoveQuotaHTTP(t *testing.T) {
	for _, test := range []struct {
		resource string
		status   int
	}{
		{"books", http.StatusConflict},
		{"files", http.StatusRequestEntityTooLarge},
		{"bytes", http.StatusRequestEntityTooLarge},
	} {
		t.Run(test.resource, func(t *testing.T) {
			f := newCatalogHTTPFixture(t)
			ctx := context.Background()
			f.service.SetQuota(denyQuota{resource: test.resource})
			personal, err := f.service.EnsurePersonalLibrary(ctx, 2)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.db.Writer.ExecContext(ctx, `UPDATE books SET added_by = 2 WHERE id = 101`); err != nil {
				t.Fatal(err)
			}
			response := f.request(http.MethodPost, "/api/v1/books/101/move",
				strings.NewReader(fmt.Sprintf(`{"library_id":%d}`, personal)), f.reader,
				map[string]string{"Content-Type": "application/json"})
			if response.Code != test.status {
				t.Fatalf("move = %d %s", response.Code, response.Body.String())
			}
			var problem map[string]any
			if err := json.Unmarshal(response.Body.Bytes(), &problem); err != nil {
				t.Fatal(err)
			}
			if problem["code"] != "quota_exceeded" || problem["resource"] != test.resource ||
				problem["limit"] != float64(10) || problem["used"] != float64(9) || problem["requested"] != float64(1) {
				t.Fatalf("problem = %v", problem)
			}
			var libraryID int64
			if err := f.db.Reader.QueryRow(`SELECT library_id FROM books WHERE id = 101`).Scan(&libraryID); err != nil || libraryID != 10 {
				t.Fatalf("book library = %d, %v", libraryID, err)
			}
		})
	}
}
