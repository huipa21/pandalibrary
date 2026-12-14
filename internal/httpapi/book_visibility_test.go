package httpapi

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"pandalibrary/internal/bookheap"
	"pandalibrary/internal/catalog"
)

// allowQuota permits every copy so HTTP tests can focus on authorization.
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

// stubPublicationRequester keeps HTTP tests independent of the bookheap worker.
type stubPublicationRequester struct {
	calls   int
	request catalog.PublicationRequest
	err     error
}

func (s *stubPublicationRequester) RequestPublication(_ context.Context, _ catalog.Viewer, bookID int64) (catalog.PublicationRequest, error) {
	s.calls++
	request := s.request
	request.BookID = bookID
	return request, s.err
}

// repeatingPublicationRequester accepts the first submission and reports the
// second as a heap duplicate, mirroring a repeated publish of the same file.
type repeatingPublicationRequester struct{ calls int }

func (r *repeatingPublicationRequester) RequestPublication(_ context.Context, _ catalog.Viewer, bookID int64) (catalog.PublicationRequest, error) {
	r.calls++
	if r.calls == 1 {
		return catalog.PublicationRequest{ID: 9, BookID: bookID, Status: "pending_review", Title: "Mine"}, nil
	}
	return catalog.PublicationRequest{}, &bookheap.DuplicateError{ItemID: 9}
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
	// The public library is readable by every signed-in user.
	for _, suffix := range []string{"", "/cover", "/files/201"} {
		response := f.request(http.MethodGet, "/api/v1/books/101"+suffix, nil, f.other, nil)
		if response.Code != http.StatusOK {
			t.Fatalf("public book %s: %d %s", suffix, response.Code, response.Body.String())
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

func TestUploadTargetsPublicAndPersonalLibraries(t *testing.T) {
	f, _, _ := importFixture(t, 1<<20)
	ctx := context.Background()
	personal, err := f.service.EnsurePersonalLibrary(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	upload := func(library string) int {
		parts := []uploadPart{{name: "library_id", data: library}, {name: "file", filename: "Target.fb2",
			data: `<FictionBook><description><title-info/></description></FictionBook>`}}
		body, kind := multipartBody(t, parts...)
		return f.request(http.MethodPost, "/api/v1/uploads", bytes.NewReader(body), f.admin, map[string]string{"Content-Type": kind}).Code
	}
	if code := upload(fmt.Sprintf("%d", personal)); code != http.StatusAccepted {
		t.Fatalf("admin upload to own personal library = %d, want 202", code)
	}
	if code := upload("10"); code != http.StatusAccepted {
		t.Fatalf("admin upload to public library = %d, want 202", code)
	}
}

func TestUploadHTTPVisibilityPersistence(t *testing.T) {
	f, service, _ := importFixture(t, 1<<20)
	body, kind := multipartBody(t,
		uploadPart{name: "library_id", data: "10"},
		uploadPart{name: "file", filename: "Visibility.fb2", data: `<FictionBook><description><title-info><book-title>Sharing</book-title></title-info></description></FictionBook>`})
	response := f.request(http.MethodPost, "/api/v1/uploads", bytes.NewReader(body), f.admin, map[string]string{"Content-Type": kind})
	if response.Code != 202 {
		t.Fatalf("upload=%d %s", response.Code, response.Body.String())
	}
	if err := service.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		var addedBy int64
		var owner sql.NullInt64
		var visibility string
		err := f.db.Reader.QueryRow(`SELECT added_by,owner_id,visibility FROM books WHERE title='Sharing'`).Scan(&addedBy, &owner, &visibility)
		if err == nil {
			if addedBy != 1 || owner.Valid || visibility != "library" {
				t.Fatalf("added_by=%d owner=%v visibility=%s", addedBy, owner, visibility)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Millisecond)
	}

	// A reader submission waits in the sandbox without creating a book.
	body, kind = multipartBody(t,
		uploadPart{name: "library_id", data: "10"},
		uploadPart{name: "file", filename: "Pending.fb2", data: `<FictionBook><description><title-info><book-title>Pending</book-title></title-info></description></FictionBook>`})
	response = f.request(http.MethodPost, "/api/v1/uploads", bytes.NewReader(body), f.reader, map[string]string{"Content-Type": kind})
	if response.Code != 202 {
		t.Fatalf("reader submission=%d %s", response.Code, response.Body.String())
	}
	var approval string
	if err := f.db.Reader.QueryRow(`SELECT approval_state FROM bookheap_items WHERE title='Pending'`).Scan(&approval); err != nil || approval != bookheap.ApprovalPending {
		t.Fatalf("pending submission approval = %q, %v", approval, err)
	}
	var count int
	if err := f.db.Reader.QueryRow(`SELECT count(*) FROM books WHERE title='Pending'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("pending submission created %d books, %v", count, err)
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
		shelfBody.Library.Kind != "personal" || shelfBody.Library.Name != "Private Library 2" || shelfBody.Unlocked {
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
	upload := func(bookID string, cookie *http.Cookie) *httptest.ResponseRecorder {
		body, kind := multipartBody(t, uploadPart{name: "file", filename: "Extra.fb2",
			data: `<FictionBook><description><title-info/></description></FictionBook>`})
		return f.request(http.MethodPost, "/api/v1/books/"+bookID+"/files", bytes.NewReader(body), cookie,
			map[string]string{"Content-Type": kind})
	}
	if response := upload("101", f.reader); response.Code != http.StatusForbidden {
		t.Fatalf("reader attached file = %d %s", response.Code, response.Body.String())
	}
	// Public-library files are an administrator action now.
	if response := upload("101", f.admin); response.Code != http.StatusAccepted {
		t.Fatalf("admin attached file = %d %s", response.Code, response.Body.String())
	}
	personal, err := f.service.EnsurePersonalLibrary(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Writer.ExecContext(ctx, `INSERT INTO books (id,library_id,title,sort_title,owner_id,visibility,created_at,updated_at)
		VALUES (150,?,'Mine','mine',2,'private',1,1)`, personal); err != nil {
		t.Fatal(err)
	}
	if response := upload("150", f.reader); response.Code != http.StatusAccepted {
		t.Fatalf("personal owner attached file = %d %s", response.Code, response.Body.String())
	}
}

func TestBookCopyHTTP(t *testing.T) {
	f := newCatalogHTTPFixture(t)
	ctx := context.Background()
	f.service.SetQuota(allowQuota{})
	requester := &stubPublicationRequester{request: catalog.PublicationRequest{
		ID: 9, Status: "pending_review", Title: "Mine",
	}}
	f.service.SetPublicationRequester(requester)
	personal, err := f.service.EnsurePersonalLibrary(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Writer.ExecContext(ctx, `INSERT INTO books
		(id, library_id, title, sort_title, owner_id, visibility, added_by, created_at, updated_at)
		VALUES (150, ?, 'Mine', 'mine', 2, 'private', 2, 1, 1)`, personal); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Writer.ExecContext(ctx, `INSERT INTO books
		(id, library_id, title, sort_title, added_by, created_at, updated_at)
		VALUES (160, 10, 'Uploaded by admin', 'uploaded by admin', 1, 1, 1)`); err != nil {
		t.Fatal(err)
	}
	copyBook := func(bookID string, cookie *http.Cookie, body string, headers map[string]string) *httptest.ResponseRecorder {
		all := map[string]string{"Content-Type": "application/json"}
		for name, value := range headers {
			all[name] = value
		}
		return f.request(http.MethodPost, "/api/v1/books/"+bookID+"/copy", strings.NewReader(body), cookie, all)
	}

	// A personal source submits for review and stays in the personal shelf.
	response := copyBook("150", f.reader, `{}`, nil)
	if response.Code != http.StatusAccepted {
		t.Fatalf("pending publication = %d %s", response.Code, response.Body.String())
	}
	var outcome catalog.CopyOutcome
	if err := json.Unmarshal(response.Body.Bytes(), &outcome); err != nil || outcome.Status != "pending_review" ||
		outcome.Submission == nil || outcome.Submission.ID != 9 || outcome.Submission.BookID != 150 ||
		outcome.Book == nil || outcome.Book.LibraryID != personal {
		t.Fatalf("pending body=%s err=%v", response.Body.String(), err)
	}
	var libraryID int64
	if err := f.db.Reader.QueryRow(`SELECT library_id FROM books WHERE id = 150`).Scan(&libraryID); err != nil || libraryID != personal {
		t.Fatalf("source library = %d, %v", libraryID, err)
	}

	// Any signed-in reader copies a public book onto their own shelf; the public
	// source stays in place.
	response = copyBook("101", f.reader, `{}`, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("copy to personal = %d %s", response.Code, response.Body.String())
	}
	outcome = catalog.CopyOutcome{}
	if err := json.Unmarshal(response.Body.Bytes(), &outcome); err != nil || outcome.Status != "copied" ||
		outcome.Book == nil || outcome.Book.ID == 101 || outcome.Book.LibraryID != personal ||
		outcome.Submission != nil {
		t.Fatalf("copied body=%s err=%v", response.Body.String(), err)
	}
	copyID := outcome.Book.ID
	var sourceLibrary int64
	if err := f.db.Reader.QueryRow(`SELECT library_id FROM books WHERE id = 101`).Scan(&sourceLibrary); err != nil || sourceLibrary != 10 {
		t.Fatalf("public source library = %d, %v", sourceLibrary, err)
	}

	// Repeating the copy reports the existing record instead of duplicating it.
	response = copyBook("101", f.reader, `{}`, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("duplicate copy = %d %s", response.Code, response.Body.String())
	}
	outcome = catalog.CopyOutcome{}
	if err := json.Unmarshal(response.Body.Bytes(), &outcome); err != nil || outcome.Status != "exists" ||
		outcome.BookID != copyID || outcome.Book != nil {
		t.Fatalf("exists body=%s err=%v", response.Body.String(), err)
	}
	if requester.calls != 1 {
		t.Fatalf("requester calls = %d, want 1", requester.calls)
	}

	// The private copy can itself be offered to the public library.
	response = copyBook(strconv.FormatInt(copyID, 10), f.reader, `{}`, nil)
	if response.Code != http.StatusAccepted {
		t.Fatalf("copied book publication = %d %s", response.Code, response.Body.String())
	}
	if requester.calls != 2 {
		t.Fatalf("requester calls = %d, want 2", requester.calls)
	}

	// A public book added by someone else is copyable too.
	if response := copyBook("160", f.reader, `{}`, nil); response.Code != http.StatusOK {
		t.Fatalf("copy book added by another user = %d %s", response.Code, response.Body.String())
	}
	requireProblem(t, copyBook("101", nil, `{}`, nil), http.StatusUnauthorized)
	requireProblem(t, copyBook("0", f.reader, `{}`, nil), http.StatusBadRequest)
	requireProblem(t, copyBook("999", f.reader, `{}`, nil), http.StatusNotFound)
	requireProblem(t, copyBook("160", f.reader, `{"library_id":10}`, nil), http.StatusBadRequest)
	requireProblem(t, copyBook("160", f.reader, `{} {}`, nil), http.StatusBadRequest)
	requireProblem(t, copyBook("160", f.reader, `{}`, map[string]string{"Sec-Fetch-Site": "cross-site"}), http.StatusForbidden)
}

func TestBookCopyDuplicatePublicationHTTP(t *testing.T) {
	f := newCatalogHTTPFixture(t)
	ctx := context.Background()
	requester := &repeatingPublicationRequester{}
	f.service.SetPublicationRequester(requester)
	personal, err := f.service.EnsurePersonalLibrary(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Writer.ExecContext(ctx, `INSERT INTO books
		(id, library_id, title, sort_title, owner_id, visibility, added_by, created_at, updated_at)
		VALUES (150, ?, 'Mine', 'mine', 2, 'private', 2, 1, 1)`, personal); err != nil {
		t.Fatal(err)
	}
	copyBook := func() *httptest.ResponseRecorder {
		return f.request(http.MethodPost, "/api/v1/books/150/copy", strings.NewReader(`{}`), f.reader,
			map[string]string{"Content-Type": "application/json"})
	}
	if response := copyBook(); response.Code != http.StatusAccepted {
		t.Fatalf("first publication = %d %s", response.Code, response.Body.String())
	}
	response := copyBook()
	if response.Code != http.StatusConflict {
		t.Fatalf("duplicate publication = %d, want 409: %s", response.Code, response.Body.String())
	}
	var problem map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &problem); err != nil {
		t.Fatal(err)
	}
	if problem["detail"] != "A file with the same content already exists." {
		t.Fatalf("problem = %v", problem)
	}
	// A repeat of a queued publication is a heap-item duplicate, so the
	// library-book extensions stay absent and the item ID is reported.
	if problem["duplicate_of_item_id"] != float64(9) {
		t.Fatalf("duplicate extensions = %v", problem)
	}
	if _, ok := problem["duplicate_of_book_id"]; ok {
		t.Fatalf("unexpected book duplicate extension = %v", problem)
	}
	if requester.calls != 2 {
		t.Fatalf("requester calls = %d, want 2", requester.calls)
	}
}

func TestBookCopyExistingPublicCopyHTTP(t *testing.T) {
	f := newCatalogHTTPFixture(t)
	ctx := context.Background()
	f.service.SetPublicationRequester(&stubPublicationRequester{err: bookheap.ErrPublicationDuplicate})
	personal, err := f.service.EnsurePersonalLibrary(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Writer.ExecContext(ctx, `INSERT INTO books
		(id, library_id, title, sort_title, owner_id, visibility, added_by, created_at, updated_at)
		VALUES (150, ?, 'Mine', 'mine', 2, 'private', 2, 1, 1)`, personal); err != nil {
		t.Fatal(err)
	}
	response := f.request(http.MethodPost, "/api/v1/books/150/copy", strings.NewReader(`{}`), f.reader,
		map[string]string{"Content-Type": "application/json"})
	if response.Code != http.StatusConflict {
		t.Fatalf("existing public copy = %d, want 409: %s", response.Code, response.Body.String())
	}
	var problem map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &problem); err != nil {
		t.Fatal(err)
	}
	if problem["code"] != "already_in_public_library" ||
		problem["detail"] != "the book is already in the public library" {
		t.Fatalf("problem = %v", problem)
	}
}

func TestBookCopyQuotaHTTP(t *testing.T) {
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
			f.service.SetQuota(denyQuota{resource: test.resource})
			response := f.request(http.MethodPost, "/api/v1/books/101/copy",
				strings.NewReader(`{}`), f.reader,
				map[string]string{"Content-Type": "application/json"})
			if response.Code != test.status {
				t.Fatalf("copy = %d %s", response.Code, response.Body.String())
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
