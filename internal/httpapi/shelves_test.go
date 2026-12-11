package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"pandalibrary/internal/auth"
	"pandalibrary/internal/blobstore"
	"pandalibrary/internal/catalog"
)

func newShelfHTTPFixture(t *testing.T) catalogHTTPFixture {
	t.Helper()
	fixture := newCatalogHTTPFixture(t)
	store, err := blobstore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	service, err := catalog.NewService(fixture.db.Writer, fixture.db.Reader, store)
	if err != nil {
		t.Fatal(err)
	}
	authentication, err := auth.NewService(context.Background(), fixture.db.Writer, fixture.db.Reader, false)
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	router, err := NewRouter(RouterOptions{
		Database: fixture.db.Reader, Ready: func() bool { return true },
		Assets: fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!doctype html><title>test</title>")}},
		Logger: logger, MaxBodyBytes: 32 << 20,
		Mounts: []Mount{CatalogMount(service, authentication, logger), ShelfMount(service, authentication, logger)},
	})
	if err != nil {
		t.Fatal(err)
	}
	fixture.router = router
	return fixture
}

func expectShelfStatus(t *testing.T, response *httptest.ResponseRecorder, status int) {
	t.Helper()
	if response.Code != status {
		t.Fatalf("status = %d, want %d: %s", response.Code, status, response.Body.String())
	}
}

func createHTTPShelf(t *testing.T, fixture catalogHTTPFixture, cookie *http.Cookie, kind, name string) catalog.Shelf {
	t.Helper()
	body, err := json.Marshal(catalog.ShelfInput{Kind: kind, Name: name})
	if err != nil {
		t.Fatal(err)
	}
	response := fixture.request(http.MethodPost, "/api/v1/shelves", strings.NewReader(string(body)), cookie, nil)
	expectShelfStatus(t, response, http.StatusCreated)
	var result struct {
		Shelf catalog.Shelf `json:"shelf"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	return result.Shelf
}

func shelfHTTPPath(id int64) string {
	return fmt.Sprintf("/api/v1/shelves/%d", id)
}

func shelfHTTPBookPath(shelfID, bookID int64) string {
	return fmt.Sprintf("%s/books/%d", shelfHTTPPath(shelfID), bookID)
}

func shelfHTTPBulkPath(shelfID int64, action string) string {
	return fmt.Sprintf("%s/books/%s", shelfHTTPPath(shelfID), action)
}

func assertShelfBulkResult(t *testing.T, response *httptest.ResponseRecorder, succeeded, failed []int64) {
	t.Helper()
	var result catalog.ShelfBookBulkResult
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("bulk response %s: %v", response.Body.String(), err)
	}
	if !reflect.DeepEqual(result.Succeeded, succeeded) || !reflect.DeepEqual(result.Failed, failed) {
		t.Fatalf("bulk result = %+v, want succeeded %v and failed %v", result, succeeded, failed)
	}
	if !strings.Contains(response.Body.String(), `"succeeded"`) || !strings.Contains(response.Body.String(), `"failed"`) {
		t.Fatalf("bulk response missing fields: %s", response.Body.String())
	}
}

func listShelfHTTPBooks(t *testing.T, fixture catalogHTTPFixture, shelfID int64, cookie *http.Cookie) []int64 {
	t.Helper()
	response := fixture.request(http.MethodGet, shelfHTTPPath(shelfID)+"/books", nil, cookie, nil)
	expectShelfStatus(t, response, http.StatusOK)
	var page catalog.Page[catalog.Book]
	if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, book := range page.Items {
		ids = append(ids, book.ID)
	}
	return ids
}

func TestShelfHTTPCRUDAndPermissions(t *testing.T) {
	fixture := newShelfHTTPFixture(t)
	expectShelfStatus(t, fixture.request(http.MethodGet, "/api/v1/shelves", nil, nil, nil), http.StatusUnauthorized)
	expectShelfStatus(t, fixture.request(http.MethodPost, "/api/v1/shelves",
		strings.NewReader(`{"kind":"shared","name":"Public"}`), fixture.reader, nil), http.StatusBadRequest)
	expectShelfStatus(t, fixture.request(http.MethodPost, "/api/v1/shelves",
		strings.NewReader(`{"kind":"shared","name":"Shared"}`), fixture.admin, nil), http.StatusBadRequest)
	private := createHTTPShelf(t, fixture, fixture.reader, "private", "Favorites")
	adminShelf := createHTTPShelf(t, fixture, fixture.admin, "private", "Admin shelf")
	other := createHTTPShelf(t, fixture, fixture.other, "private", "Favorites")
	if private.OwnerID == nil || *private.OwnerID != 2 || private.CreatedBy == nil || *private.CreatedBy != 2 ||
		adminShelf.OwnerID == nil || *adminShelf.OwnerID != 1 || adminShelf.CreatedBy == nil || *adminShelf.CreatedBy != 1 {
		t.Fatalf("unexpected owner/creator: private %+v, admin %+v", private, adminShelf)
	}
	expectShelfStatus(t, fixture.request(http.MethodPost, "/api/v1/shelves",
		strings.NewReader(`{"kind":"private","name":"FAVORITES"}`), fixture.reader, nil), http.StatusConflict)
	expectShelfStatus(t, fixture.request(http.MethodPost, "/api/v1/shelves",
		strings.NewReader(`{"kind":"shared","name":"favorites"}`), fixture.admin, nil), http.StatusBadRequest)
	for _, test := range []struct {
		cookie *http.Cookie
		want   []int64
	}{
		{fixture.reader, []int64{private.ID}},
		{fixture.other, []int64{other.ID}},
		{fixture.admin, []int64{adminShelf.ID}},
	} {
		response := fixture.request(http.MethodGet, "/api/v1/shelves?limit=100", nil, test.cookie, nil)
		expectShelfStatus(t, response, http.StatusOK)
		var page catalog.Page[catalog.Shelf]
		if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
			t.Fatal(err)
		}
		var ids []int64
		for _, shelf := range page.Items[1:] {
			ids = append(ids, shelf.ID)
		}
		if page.Items[0].SystemKey == nil || *page.Items[0].SystemKey != "favorites" || !reflect.DeepEqual(ids, test.want) || page.NextCursor != nil {
			t.Fatalf("shelf list = %v, want %v", ids, test.want)
		}
	}
	expectShelfStatus(t, fixture.request(http.MethodGet, shelfHTTPPath(private.ID), nil, fixture.other, nil), http.StatusNotFound)
	expectShelfStatus(t, fixture.request(http.MethodGet, shelfHTTPPath(private.ID), nil, fixture.admin, nil), http.StatusNotFound)
	expectShelfStatus(t, fixture.request(http.MethodGet, shelfHTTPPath(adminShelf.ID), nil, fixture.admin, nil), http.StatusOK)
	expectShelfStatus(t, fixture.request(http.MethodPatch, shelfHTTPPath(adminShelf.ID),
		strings.NewReader(`{"name":"No"}`), fixture.reader, nil), http.StatusNotFound)
	expectShelfStatus(t, fixture.request(http.MethodPatch, shelfHTTPPath(other.ID),
		strings.NewReader(`{"name":"No"}`), fixture.reader, nil), http.StatusNotFound)
	expectShelfStatus(t, fixture.request(http.MethodPatch, shelfHTTPPath(other.ID),
		strings.NewReader(`{"name":"No"}`), fixture.admin, nil), http.StatusNotFound)
	expectShelfStatus(t, fixture.request(http.MethodDelete, shelfHTTPPath(adminShelf.ID), nil, fixture.reader, nil), http.StatusNotFound)
	response := fixture.request(http.MethodPatch, shelfHTTPPath(private.ID),
		strings.NewReader(`{"name":"Renamed","description":"description"}`), fixture.reader, nil)
	expectShelfStatus(t, response, http.StatusOK)
	if !strings.Contains(response.Body.String(), `"name":"Renamed"`) ||
		!strings.Contains(response.Body.String(), `"description":"description"`) {
		t.Fatalf("update response = %s", response.Body.String())
	}
	response = fixture.request(http.MethodPatch, shelfHTTPPath(private.ID),
		strings.NewReader(`{"description":null}`), fixture.reader, nil)
	expectShelfStatus(t, response, http.StatusOK)
	if !strings.Contains(response.Body.String(), `"description":null`) {
		t.Fatalf("null description response = %s", response.Body.String())
	}
	expectShelfStatus(t, fixture.request(http.MethodDelete, shelfHTTPPath(private.ID), nil, fixture.reader, nil), http.StatusOK)
	expectShelfStatus(t, fixture.request(http.MethodGet, shelfHTTPPath(private.ID), nil, fixture.admin, nil), http.StatusNotFound)
	expectShelfStatus(t, fixture.request(http.MethodDelete, shelfHTTPPath(adminShelf.ID), nil, fixture.admin, nil), http.StatusOK)
	expectShelfStatus(t, fixture.request(http.MethodDelete, shelfHTTPPath(other.ID), nil, fixture.admin, nil), http.StatusNotFound)
}

func TestShelfHTTPVisibilityCountsAndOrdering(t *testing.T) {
	fixture := newShelfHTTPFixture(t)
	private := createHTTPShelf(t, fixture, fixture.reader, "private", "Private")
	adminShelf := createHTTPShelf(t, fixture, fixture.admin, "private", "Admin shelf")
	ctx := context.Background()
	if _, err := fixture.db.Writer.ExecContext(ctx, `
		INSERT INTO books (id, library_id, title, sort_title, created_at, updated_at)
		VALUES (104, 10, 'Another', 'another', 1, 1);
		INSERT INTO shelf_books (shelf_id, book_id, position, added_by, added_at) VALUES
		(?, 101, 0, 1, 1), (?, 102, 0, 1, 1), (?, 103, 0, 1, 1), (?, 104, 0, 1, 1),
		(?, 101, 0, 1, 1), (?, 102, 1, 1, 1), (?, 103, 2, 1, 1)`,
		private.ID, private.ID, private.ID, private.ID, adminShelf.ID, adminShelf.ID, adminShelf.ID); err != nil {
		t.Fatal(err)
	}
	// The admin may read their own shelf with admin visibility, never another user's.
	response := fixture.request(http.MethodGet, shelfHTTPPath(adminShelf.ID), nil, fixture.admin, nil)
	expectShelfStatus(t, response, http.StatusOK)
	var metadata struct {
		Shelf map[string]any `json:"shelf"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &metadata); err != nil {
		t.Fatal(err)
	}
	if metadata.Shelf["visible_book_count"] != float64(2) {
		t.Fatalf("filtered shelf count = %v, want 2", metadata.Shelf)
	}
	if _, exists := metadata.Shelf["book_count"]; exists {
		t.Fatalf("raw book count leaked: %v", metadata.Shelf)
	}
	response = fixture.request(http.MethodGet, shelfHTTPPath(adminShelf.ID)+"/books", nil, fixture.admin, nil)
	expectShelfStatus(t, response, http.StatusOK)
	var page catalog.Page[catalog.Book]
	if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, book := range page.Items {
		ids = append(ids, book.ID)
	}
	if !reflect.DeepEqual(ids, []int64{101, 102}) {
		t.Fatalf("admin shelf book IDs = %v, want [101 102]", ids)
	}
	expectShelfStatus(t, fixture.request(http.MethodGet, shelfHTTPPath(adminShelf.ID), nil, fixture.reader, nil), http.StatusNotFound)
	expectShelfStatus(t, fixture.request(http.MethodGet, shelfHTTPPath(adminShelf.ID)+"/books", nil, fixture.other, nil), http.StatusNotFound)
	expectShelfStatus(t, fixture.request(http.MethodGet, shelfHTTPPath(private.ID), nil, fixture.admin, nil), http.StatusNotFound)
	response = fixture.request(http.MethodGet, shelfHTTPPath(private.ID), nil, fixture.reader, nil)
	expectShelfStatus(t, response, http.StatusOK)
	if err := json.Unmarshal(response.Body.Bytes(), &metadata); err != nil || metadata.Shelf["visible_book_count"] != float64(2) {
		t.Fatalf("reader shelf count = %v, %v, want 2", metadata.Shelf, err)
	}
	response = fixture.request(http.MethodGet, "/api/v1/shelves", nil, fixture.reader, nil)
	expectShelfStatus(t, response, http.StatusOK)
	var shelves catalog.Page[catalog.Shelf]
	if err := json.Unmarshal(response.Body.Bytes(), &shelves); err != nil {
		t.Fatal(err)
	}
	if len(shelves.Items) != 2 || shelves.Items[0].SystemKey == nil || shelves.Items[1].VisibleBookCount != 2 {
		t.Fatalf("list exposed incorrect visible counts: %+v", shelves.Items)
	}
	for _, id := range []int64{102, 103, 9999} {
		response = fixture.request(http.MethodPut, shelfHTTPBookPath(private.ID, id), nil, fixture.reader, nil)
		expectShelfStatus(t, response, http.StatusNotFound)
		if strings.Contains(response.Body.String(), "Hidden") || strings.Contains(response.Body.String(), "Secret") {
			t.Fatalf("book error leaked metadata: %s", response.Body.String())
		}
	}
	hidden := fixture.request(http.MethodPut, shelfHTTPBookPath(private.ID, 102), nil, fixture.reader, nil)
	missing := fixture.request(http.MethodPut, shelfHTTPBookPath(private.ID, 9999), nil, fixture.reader, nil)
	if hidden.Body.String() != missing.Body.String() {
		t.Fatalf("hidden and nonexistent book errors differ: %s / %s", hidden.Body, missing.Body)
	}
	expectShelfStatus(t, fixture.request(http.MethodPut, shelfHTTPBookPath(adminShelf.ID, 103), nil, fixture.admin, nil), http.StatusNotFound)
	expectShelfStatus(t, fixture.request(http.MethodPut, shelfHTTPBookPath(adminShelf.ID, 101), nil, fixture.reader, nil), http.StatusNotFound)
	expectShelfStatus(t, fixture.request(http.MethodPut, shelfHTTPBookPath(private.ID, 103), nil, fixture.other, nil), http.StatusNotFound)
	for range 2 {
		expectShelfStatus(t, fixture.request(http.MethodPut, shelfHTTPBookPath(private.ID, 104),
			strings.NewReader(`{"position":0}`), fixture.reader, nil), http.StatusOK)
	}
	response = fixture.request(http.MethodGet, shelfHTTPPath(private.ID)+"/books?limit=1", nil, fixture.reader, nil)
	expectShelfStatus(t, response, http.StatusOK)
	var first catalog.Page[catalog.Book]
	if err := json.Unmarshal(response.Body.Bytes(), &first); err != nil {
		t.Fatal(err)
	}
	if len(first.Items) != 1 || first.Items[0].ID != 104 || first.NextCursor == nil {
		t.Fatalf("first reordered page = %+v", first)
	}
	response = fixture.request(http.MethodGet, shelfHTTPPath(private.ID)+"/books?limit=1&cursor="+*first.NextCursor, nil, fixture.reader, nil)
	expectShelfStatus(t, response, http.StatusOK)
	var next catalog.Page[catalog.Book]
	if err := json.Unmarshal(response.Body.Bytes(), &next); err != nil {
		t.Fatal(err)
	}
	if len(next.Items) != 1 || next.Items[0].ID != 101 || next.NextCursor != nil {
		t.Fatalf("second reordered page = %+v", next)
	}
	for range 2 {
		expectShelfStatus(t, fixture.request(http.MethodDelete, shelfHTTPBookPath(private.ID, 101), nil, fixture.reader, nil), http.StatusOK)
	}
	expectShelfStatus(t, fixture.request(http.MethodDelete, shelfHTTPBookPath(private.ID, 102), nil, fixture.reader, nil), http.StatusNotFound)
	var remaining int
	if err := fixture.db.Reader.QueryRowContext(ctx, `SELECT count(*) FROM shelf_books WHERE shelf_id = ?`, private.ID).Scan(&remaining); err != nil || remaining != 3 {
		t.Fatalf("hidden members not retained: count %d, error %v", remaining, err)
	}
}

func TestShelfHTTPValidationAndCookieProtection(t *testing.T) {
	fixture := newShelfHTTPFixture(t)
	shelf := createHTTPShelf(t, fixture, fixture.admin, "private", "Validation")
	base := shelfHTTPPath(shelf.ID)
	book := shelfHTTPBookPath(shelf.ID, 101)
	for _, target := range []string{
		"/api/v1/shelves?limit=0",
		"/api/v1/shelves?limit=101",
		"/api/v1/shelves?limit=1&limit=2",
		"/api/v1/shelves?cursor=",
		"/api/v1/shelves?limit=%",
		"/api/v1/shelves?sort=name",
		base + "/books?cursor=not-a-cursor",
		base + "/books?limit=-1",
		base + "?unknown=1",
	} {
		t.Run(target, func(t *testing.T) {
			expectShelfStatus(t, fixture.request(http.MethodGet, target, nil, fixture.admin, nil), http.StatusBadRequest)
		})
	}
	for _, body := range []string{
		`{"kind":"private","name":"x","owner_id":2}`,
		`{"kind":"private","name":"x","description":5}`,
		`{"kind":"private","name":null}`,
		`{"kind":"private","name":"x"} {}`,
	} {
		expectShelfStatus(t, fixture.request(http.MethodPost, "/api/v1/shelves",
			strings.NewReader(body), fixture.reader, nil), http.StatusBadRequest)
	}
	for _, body := range []string{
		`null`, `{"position":null}`, `{"position":-1}`, `{"position":"1"}`,
		`{"position":0,"unknown":true}`, `{"position":1} {}`, `{"position":`,
	} {
		expectShelfStatus(t, fixture.request(http.MethodPut, book, strings.NewReader(body), fixture.admin, nil), http.StatusBadRequest)
	}
	tooLarge := `{"position":` + strings.Repeat(" ", maxCatalogJSONBytes) + `1}`
	expectShelfStatus(t, fixture.request(http.MethodPut, book, strings.NewReader(tooLarge), fixture.admin, nil), http.StatusRequestEntityTooLarge)
	for _, body := range []io.Reader{nil, strings.NewReader(" \n"), strings.NewReader(`{}`)} {
		expectShelfStatus(t, fixture.request(http.MethodPut, book, body, fixture.admin, nil), http.StatusOK)
	}
	expectShelfStatus(t, fixture.request(http.MethodPut, book+"?unknown=1", nil, fixture.admin, nil), http.StatusBadRequest)
	expectShelfStatus(t, fixture.request(http.MethodPatch, base, strings.NewReader(`{"owner_id":2}`), fixture.admin, nil), http.StatusBadRequest)
	expectShelfStatus(t, fixture.request(http.MethodPatch, base, strings.NewReader(`{}`), fixture.admin, nil), http.StatusBadRequest)
	expectShelfStatus(t, fixture.request(http.MethodGet, "/api/v1/shelves/0", nil, fixture.admin, nil), http.StatusBadRequest)
	expectShelfStatus(t, fixture.request(http.MethodPut, base+"/books/not-a-number", nil, fixture.admin, nil), http.StatusBadRequest)
	for _, test := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/api/v1/shelves", `{"kind":"private","name":"Cross site"}`},
		{http.MethodPatch, base, `{"name":"Cross site"}`},
		{http.MethodDelete, base, ""},
		{http.MethodPut, book, `{"position":0}`},
		{http.MethodDelete, book, ""},
	} {
		response := fixture.request(test.method, test.path, strings.NewReader(test.body), fixture.admin,
			map[string]string{"Sec-Fetch-Site": "cross-site"})
		expectShelfStatus(t, response, http.StatusForbidden)
	}
	response := fixture.request(http.MethodGet, base, nil, fixture.admin, nil)
	expectShelfStatus(t, response, http.StatusOK)
	if !strings.Contains(response.Body.String(), `"name":"Validation"`) ||
		!strings.Contains(response.Body.String(), `"visible_book_count":1`) {
		t.Fatalf("cross-origin requests changed the shelf: %s", response.Body.String())
	}
}

func TestShelfHTTPInternalErrorsAreNotExposed(t *testing.T) {
	fixture := newShelfHTTPFixture(t)
	shelf := createHTTPShelf(t, fixture, fixture.admin, "private", "Atomic")
	for _, id := range []int64{101, 102} {
		expectShelfStatus(t, fixture.request(http.MethodPut, shelfHTTPBookPath(shelf.ID, id), nil, fixture.admin, nil), http.StatusOK)
	}
	if _, err := fixture.db.Writer.ExecContext(context.Background(), `
		CREATE TRIGGER test_fail_http_shelf BEFORE UPDATE OF position ON shelf_books
		BEGIN SELECT RAISE(ABORT, 'sensitive internal failure'); END`); err != nil {
		t.Fatal(err)
	}
	response := fixture.request(http.MethodDelete, shelfHTTPBookPath(shelf.ID, 101), nil, fixture.admin, nil)
	expectShelfStatus(t, response, http.StatusInternalServerError)
	if strings.Contains(response.Body.String(), "sensitive") {
		t.Fatalf("internal database error exposed: %s", response.Body.String())
	}
	response = fixture.request(http.MethodGet, shelfHTTPPath(shelf.ID)+"/books", nil, fixture.admin, nil)
	expectShelfStatus(t, response, http.StatusOK)
	var page catalog.Page[catalog.Book]
	if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil || len(page.Items) != 2 {
		t.Fatalf("failed deletion was not rolled back: %+v, %v", page, err)
	}
}

func TestShelfHTTPSystemShelvesAndManualCollections(t *testing.T) {
	fixture := newShelfHTTPFixture(t)
	response := fixture.request(http.MethodGet, "/api/v1/shelves/system/favorites", nil, fixture.reader, nil)
	expectShelfStatus(t, response, http.StatusOK)
	var favorites struct {
		Shelf catalog.SystemShelf `json:"shelf"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &favorites); err != nil || favorites.Shelf.ShelfID == nil ||
		favorites.Shelf.Key != "favorites" {
		t.Fatalf("favorites response = %s, %v", response.Body.String(), err)
	}
	favoritesID := *favorites.Shelf.ShelfID
	expectShelfStatus(t, fixture.request(http.MethodPut, shelfHTTPBookPath(favoritesID, 101), nil, fixture.reader, nil), http.StatusOK)
	response = fixture.request(http.MethodGet, "/api/v1/shelves/system/favorites/books", nil, fixture.reader, nil)
	expectShelfStatus(t, response, http.StatusOK)
	if !strings.Contains(response.Body.String(), `"id":101`) {
		t.Fatalf("favorites books = %s", response.Body.String())
	}
	expectShelfStatus(t, fixture.request(http.MethodPatch, shelfHTTPPath(favoritesID),
		strings.NewReader(`{"name":"Loved"}`), fixture.reader, nil), http.StatusConflict)
	expectShelfStatus(t, fixture.request(http.MethodPatch, shelfHTTPPath(favoritesID),
		strings.NewReader(`{"description":"mine"}`), fixture.reader, nil), http.StatusOK)
	expectShelfStatus(t, fixture.request(http.MethodDelete, shelfHTTPPath(favoritesID), nil, fixture.reader, nil), http.StatusConflict)
	expectShelfStatus(t, fixture.request(http.MethodGet, shelfHTTPPath(favoritesID), nil, fixture.admin, nil), http.StatusNotFound)

	response = fixture.request(http.MethodGet, "/api/v1/shelves/system/unshelved", nil, fixture.reader, nil)
	expectShelfStatus(t, response, http.StatusOK)
	if !strings.Contains(response.Body.String(), `"key":"unshelved"`) ||
		!strings.Contains(response.Body.String(), `"shelf_id":null`) {
		t.Fatalf("unshelved response = %s", response.Body.String())
	}
	response = fixture.request(http.MethodGet, "/api/v1/shelves/system/unshelved/books?limit=1", nil, fixture.admin, nil)
	expectShelfStatus(t, response, http.StatusOK)
	var page catalog.Page[catalog.Book]
	if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil || len(page.Items) != 1 || page.NextCursor == nil {
		t.Fatalf("unshelved page = %s, %v", response.Body.String(), err)
	}
	expectShelfStatus(t, fixture.request(http.MethodGet,
		"/api/v1/shelves/system/unshelved/books?cursor="+*page.NextCursor, nil, fixture.reader, nil), http.StatusBadRequest)
	expectShelfStatus(t, fixture.request(http.MethodGet, "/api/v1/shelves/system/unshelved/books?limit=101", nil, fixture.reader, nil), http.StatusBadRequest)
	for _, path := range []string{"/api/v1/shelves/system/recent", "/api/v1/shelves/system/recent/books", "/api/v1/shelves/system/Favorites"} {
		expectShelfStatus(t, fixture.request(http.MethodGet, path, nil, fixture.reader, nil), http.StatusNotFound)
	}
	for _, request := range []struct{ method, path string }{
		{http.MethodPatch, "/api/v1/shelves/system/unshelved"},
		{http.MethodDelete, "/api/v1/shelves/system/unshelved"},
		{http.MethodPut, "/api/v1/shelves/system/unshelved/books/101"},
		{http.MethodDelete, "/api/v1/shelves/system/favorites/books/101"},
	} {
		response := fixture.request(request.method, request.path, strings.NewReader(`{}`), fixture.reader, nil)
		if response.Code != http.StatusMethodNotAllowed && response.Code != http.StatusNotFound {
			t.Fatalf("%s %s = %d, want 404 or 405: %s", request.method, request.path, response.Code, response.Body.String())
		}
	}
	expectShelfStatus(t, fixture.request(http.MethodGet, "/api/v1/shelves/system/unshelved", nil, nil, nil), http.StatusUnauthorized)

	response = fixture.request(http.MethodPost, "/api/v1/shelves", strings.NewReader(
		`{"kind":"private","name":"Manual"}`), fixture.reader, nil)
	expectShelfStatus(t, response, http.StatusCreated)
	var created struct {
		Shelf catalog.Shelf `json:"shelf"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &created); err != nil ||
		!strings.Contains(response.Body.String(), `"system_key":null`) ||
		strings.Contains(response.Body.String(), `"mode":`) ||
		strings.Contains(response.Body.String(), `"rules":`) {
		t.Fatalf("created collection = %s, %v", response.Body.String(), err)
	}
	expectShelfStatus(t, fixture.request(http.MethodPut, shelfHTTPBookPath(created.Shelf.ID, 101), nil, fixture.reader, nil), http.StatusOK)
	response = fixture.request(http.MethodGet, shelfHTTPPath(created.Shelf.ID)+"/books", nil, fixture.reader, nil)
	expectShelfStatus(t, response, http.StatusOK)
	if !strings.Contains(response.Body.String(), `"id":101`) {
		t.Fatalf("manual collection books = %s", response.Body.String())
	}
	for name, body := range map[string]string{
		"shared":        `{"kind":"shared","name":"S"}`,
		"unknown field": `{"kind":"private","name":"S","mode":"automatic"}`,
		"rules":         `{"kind":"private","name":"S","rules":{"match":"all","conditions":[]}}`,
	} {
		cookie := fixture.reader
		if name == "shared" {
			cookie = fixture.admin
		}
		response := fixture.request(http.MethodPost, "/api/v1/shelves", strings.NewReader(body), cookie, nil)
		if response.Code != http.StatusBadRequest {
			t.Fatalf("%s = %d, want 400: %s", name, response.Code, response.Body.String())
		}
	}
	expectShelfStatus(t, fixture.request(http.MethodPatch, shelfHTTPPath(created.Shelf.ID),
		strings.NewReader(`{"description":"mine"}`), fixture.reader, nil), http.StatusOK)
	for _, body := range []string{
		`{"mode":"manual"}`,
		`{"rules":{"match":"any","conditions":[{"field":"format","op":"eq","value":"epub"}]}}`,
	} {
		expectShelfStatus(t, fixture.request(http.MethodPatch, shelfHTTPPath(created.Shelf.ID),
			strings.NewReader(body), fixture.reader, nil), http.StatusBadRequest)
	}
	expectShelfStatus(t, fixture.request(http.MethodDelete, shelfHTTPBookPath(created.Shelf.ID, 101), nil, fixture.reader, nil), http.StatusOK)
}

func TestShelfHTTPBookShelves(t *testing.T) {
	fixture := newShelfHTTPFixture(t)
	ctx := context.Background()
	beta := createHTTPShelf(t, fixture, fixture.reader, "private", "beta")
	alpha := createHTTPShelf(t, fixture, fixture.admin, "private", "Alpha")
	unrelated := createHTTPShelf(t, fixture, fixture.reader, "private", "Gamma")
	foreign := createHTTPShelf(t, fixture, fixture.other, "private", "Aardvark")
	expectShelfStatus(t, fixture.request(http.MethodPut, shelfHTTPBookPath(beta.ID, 101), nil, fixture.reader, nil), http.StatusOK)
	expectShelfStatus(t, fixture.request(http.MethodPut, shelfHTTPBookPath(alpha.ID, 101), nil, fixture.admin, nil), http.StatusOK)
	expectShelfStatus(t, fixture.request(http.MethodPut, shelfHTTPBookPath(alpha.ID, 102), nil, fixture.admin, nil), http.StatusOK)
	if _, err := fixture.db.Writer.ExecContext(ctx, `
		INSERT INTO shelf_books (shelf_id, book_id, position, added_by, added_at) VALUES
		(?, 101, 0, 1, 1), (?, 102, 0, 2, 1)`, foreign.ID, unrelated.ID); err != nil {
		t.Fatal(err)
	}
	response := fixture.request(http.MethodGet, "/api/v1/shelves/system/favorites", nil, fixture.reader, nil)
	expectShelfStatus(t, response, http.StatusOK)
	var favorites struct {
		Shelf catalog.SystemShelf `json:"shelf"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &favorites); err != nil || favorites.Shelf.ShelfID == nil {
		t.Fatalf("favorites response = %s, %v", response.Body.String(), err)
	}
	favoritesID := *favorites.Shelf.ShelfID
	expectShelfStatus(t, fixture.request(http.MethodPut, shelfHTTPBookPath(favoritesID, 101), nil, fixture.reader, nil), http.StatusOK)
	response = fixture.request(http.MethodPost, "/api/v1/shelves", strings.NewReader(
		`{"kind":"private","name":"Empty"}`),
		fixture.reader, nil)
	expectShelfStatus(t, response, http.StatusCreated)

	listed := map[int64]catalog.Shelf{}
	response = fixture.request(http.MethodGet, "/api/v1/shelves?limit=100", nil, fixture.reader, nil)
	expectShelfStatus(t, response, http.StatusOK)
	var page catalog.Page[catalog.Shelf]
	if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	for _, shelf := range page.Items {
		listed[shelf.ID] = shelf
	}

	bookShelves := func(cookie *http.Cookie, bookID int64) []catalog.Shelf {
		t.Helper()
		response := fixture.request(http.MethodGet, fmt.Sprintf("/api/v1/books/%d/shelves", bookID), nil, cookie, nil)
		expectShelfStatus(t, response, http.StatusOK)
		var result struct {
			Shelves []catalog.Shelf `json:"shelves"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || result.Shelves == nil {
			t.Fatalf("book shelves = %s, %v", response.Body.String(), err)
		}
		return result.Shelves
	}
	shelves := bookShelves(fixture.reader, 101)
	var ids []int64
	for _, shelf := range shelves {
		ids = append(ids, shelf.ID)
		if !reflect.DeepEqual(shelf, listed[shelf.ID]) {
			t.Errorf("book shelf %+v differs from shelf list %+v", shelf, listed[shelf.ID])
		}
	}
	if want := []int64{beta.ID, favoritesID}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("reader book shelves = %v, want %v", ids, want)
	}
	if shelves[0].VisibleBookCount != 1 {
		t.Fatalf("private shelf count ignores hidden books: %+v", shelves[0])
	}

	ids = nil
	for _, shelf := range bookShelves(fixture.admin, 101) {
		ids = append(ids, shelf.ID)
	}
	if want := []int64{alpha.ID}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("admin book shelves = %v, want %v", ids, want)
	}
	expectShelfStatus(t, fixture.request(http.MethodGet, shelfHTTPPath(beta.ID), nil, fixture.admin, nil), http.StatusNotFound)
	for _, bookID := range []string{"102", "103", "9999"} {
		requireProblem(t, fixture.request(http.MethodGet, "/api/v1/books/"+bookID+"/shelves", nil, fixture.reader, nil), http.StatusNotFound)
	}
	hidden := fixture.request(http.MethodGet, "/api/v1/books/102/shelves", nil, fixture.reader, nil)
	missing := fixture.request(http.MethodGet, "/api/v1/books/9999/shelves", nil, fixture.reader, nil)
	if hidden.Body.String() != missing.Body.String() {
		t.Fatalf("hidden and missing book errors differ: %s / %s", hidden.Body, missing.Body)
	}
	for _, target := range []string{"/api/v1/books/abc/shelves", "/api/v1/books/0/shelves", "/api/v1/books/101/shelves?limit=10"} {
		requireProblem(t, fixture.request(http.MethodGet, target, nil, fixture.reader, nil), http.StatusBadRequest)
	}
	expectShelfStatus(t, fixture.request(http.MethodGet, "/api/v1/books/101/shelves", nil, nil, nil), http.StatusUnauthorized)
}

func TestShelfHTTPBulkRemoveAndMove(t *testing.T) {
	fixture := newShelfHTTPFixture(t)
	ctx := context.Background()

	removal := createHTTPShelf(t, fixture, fixture.admin, "private", "Bulk removal")
	for _, id := range []int64{101, 102} {
		expectShelfStatus(t, fixture.request(http.MethodPut, shelfHTTPBookPath(removal.ID, id), nil, fixture.admin, nil), http.StatusOK)
	}
	response := fixture.request(http.MethodPost, shelfHTTPBulkPath(removal.ID, "remove"),
		strings.NewReader(`{"book_ids":[101,102]}`), fixture.admin, nil)
	expectShelfStatus(t, response, http.StatusOK)
	assertShelfBulkResult(t, response, []int64{101, 102}, []int64{})
	if ids := listShelfHTTPBooks(t, fixture, removal.ID, fixture.admin); len(ids) != 0 {
		t.Fatalf("books after bulk remove = %v, want none", ids)
	}

	source := createHTTPShelf(t, fixture, fixture.admin, "private", "Bulk source")
	target := createHTTPShelf(t, fixture, fixture.admin, "private", "Bulk target")
	expectShelfStatus(t, fixture.request(http.MethodPut, shelfHTTPBookPath(source.ID, 101), nil, fixture.admin, nil), http.StatusOK)
	moveBody := fmt.Sprintf(`{"book_ids":[101],"from_shelf_id":%d}`, source.ID)
	response = fixture.request(http.MethodPost, shelfHTTPBulkPath(target.ID, "move"), strings.NewReader(moveBody), fixture.admin, nil)
	expectShelfStatus(t, response, http.StatusOK)
	assertShelfBulkResult(t, response, []int64{101}, []int64{})
	if ids := listShelfHTTPBooks(t, fixture, source.ID, fixture.admin); len(ids) != 0 {
		t.Fatalf("source books after bulk move = %v, want none", ids)
	}
	if ids := listShelfHTTPBooks(t, fixture, target.ID, fixture.admin); !reflect.DeepEqual(ids, []int64{101}) {
		t.Fatalf("target books after bulk move = %v, want [101]", ids)
	}

	partialSource := createHTTPShelf(t, fixture, fixture.reader, "private", "Partial source")
	partialTarget := createHTTPShelf(t, fixture, fixture.reader, "private", "Partial target")
	if _, err := fixture.db.Writer.ExecContext(ctx, `
		INSERT INTO shelf_books (shelf_id, book_id, position, added_by, added_at) VALUES
		(?, ?, ?, ?, ?), (?, ?, ?, ?, ?)`,
		partialSource.ID, int64(101), int64(0), int64(2), int64(1),
		partialSource.ID, int64(102), int64(1), int64(2), int64(1)); err != nil {
		t.Fatal(err)
	}
	response = fixture.request(http.MethodPost, shelfHTTPBulkPath(partialSource.ID, "remove"),
		strings.NewReader(`{"book_ids":[101,102]}`), fixture.reader, nil)
	expectShelfStatus(t, response, http.StatusOK)
	assertShelfBulkResult(t, response, []int64{101}, []int64{102})
	var hiddenMembers int
	if err := fixture.db.Reader.QueryRowContext(ctx,
		`SELECT count(*) FROM shelf_books WHERE shelf_id = ? AND book_id = ?`, partialSource.ID, int64(102)).Scan(&hiddenMembers); err != nil || hiddenMembers != 1 {
		t.Fatalf("invisible book was removed from source: %d, %v", hiddenMembers, err)
	}
	partialMove := fmt.Sprintf(`{"book_ids":[102],"from_shelf_id":%d}`, partialSource.ID)
	response = fixture.request(http.MethodPost, shelfHTTPBulkPath(partialTarget.ID, "move"),
		strings.NewReader(partialMove), fixture.reader, nil)
	expectShelfStatus(t, response, http.StatusOK)
	assertShelfBulkResult(t, response, []int64{}, []int64{102})
	if ids := listShelfHTTPBooks(t, fixture, partialTarget.ID, fixture.reader); len(ids) != 0 {
		t.Fatalf("invisible book moved to target: %v", ids)
	}

	tooManyIDs := make([]string, 0, 501)
	for index := range 501 {
		tooManyIDs = append(tooManyIDs, strconv.Itoa(1000+index))
	}
	for name, body := range map[string]string{
		"empty":            `{"book_ids":[]}`,
		"duplicate":        `{"book_ids":[101,101]}`,
		"zero":             `{"book_ids":[0]}`,
		"negative":         `{"book_ids":[-1]}`,
		"too many":         `{"book_ids":[` + strings.Join(tooManyIDs, ",") + `]}`,
		"invalid JSON":     `{"book_ids":`,
		"unknown field":    `{"book_ids":[101],"extra":1}`,
		"trailing content": `{"book_ids":[101]} {}`,
	} {
		t.Run("remove "+name, func(t *testing.T) {
			expectShelfStatus(t, fixture.request(http.MethodPost, shelfHTTPBulkPath(removal.ID, "remove"),
				strings.NewReader(body), fixture.admin, nil), http.StatusBadRequest)
		})
	}
	expectShelfStatus(t, fixture.request(http.MethodPost, shelfHTTPBulkPath(removal.ID, "remove")+"?extra=1",
		strings.NewReader(`{"book_ids":[101]}`), fixture.admin, nil), http.StatusBadRequest)
	expectShelfStatus(t, fixture.request(http.MethodPost, "/api/v1/shelves/not-a-number/books/remove",
		strings.NewReader(`{"book_ids":[101]}`), fixture.admin, nil), http.StatusBadRequest)
	expectShelfStatus(t, fixture.request(http.MethodPost, shelfHTTPBulkPath(target.ID, "move"),
		strings.NewReader(`{"book_ids":[101]}`), fixture.admin, nil), http.StatusBadRequest)
	expectShelfStatus(t, fixture.request(http.MethodPost, shelfHTTPBulkPath(target.ID, "move"),
		strings.NewReader(fmt.Sprintf(`{"book_ids":[101],"from_shelf_id":%d}`, target.ID)), fixture.admin, nil), http.StatusBadRequest)
	expectShelfStatus(t, fixture.request(http.MethodPost, shelfHTTPBulkPath(target.ID, "move")+"?extra=1",
		strings.NewReader(moveBody), fixture.admin, nil), http.StatusBadRequest)

	adminPrivate := createHTTPShelf(t, fixture, fixture.admin, "private", "Bulk admin")
	foreign := createHTTPShelf(t, fixture, fixture.other, "private", "Bulk foreign")
	expectShelfStatus(t, fixture.request(http.MethodPost, shelfHTTPBulkPath(removal.ID, "remove"),
		strings.NewReader(`{"book_ids":[101]}`), nil, nil), http.StatusUnauthorized)
	expectShelfStatus(t, fixture.request(http.MethodPost, shelfHTTPBulkPath(adminPrivate.ID, "remove"),
		strings.NewReader(`{"book_ids":[101]}`), fixture.reader, nil), http.StatusNotFound)
	expectShelfStatus(t, fixture.request(http.MethodPost, shelfHTTPBulkPath(foreign.ID, "remove"),
		strings.NewReader(`{"book_ids":[101]}`), fixture.reader, nil), http.StatusNotFound)
	expectShelfStatus(t, fixture.request(http.MethodPost, shelfHTTPBulkPath(removal.ID, "remove"),
		strings.NewReader(`{"book_ids":[101]}`), fixture.admin,
		map[string]string{"Sec-Fetch-Site": "cross-site"}), http.StatusForbidden)
	expectShelfStatus(t, fixture.request(http.MethodPost, shelfHTTPBulkPath(target.ID, "move"),
		strings.NewReader(moveBody), nil, nil), http.StatusUnauthorized)
	expectShelfStatus(t, fixture.request(http.MethodPost, shelfHTTPBulkPath(target.ID, "move"),
		strings.NewReader(moveBody), fixture.admin,
		map[string]string{"Sec-Fetch-Site": "cross-site"}), http.StatusForbidden)

	tooLarge := `{"book_ids":[` + strings.Repeat(" ", maxCatalogJSONBytes) + `101]}`
	expectShelfStatus(t, fixture.request(http.MethodPost, shelfHTTPBulkPath(removal.ID, "remove"),
		strings.NewReader(tooLarge), fixture.admin, nil), http.StatusRequestEntityTooLarge)

	atomic := createHTTPShelf(t, fixture, fixture.admin, "private", "Bulk atomic")
	for _, id := range []int64{101, 102} {
		expectShelfStatus(t, fixture.request(http.MethodPut, shelfHTTPBookPath(atomic.ID, id), nil, fixture.admin, nil), http.StatusOK)
	}
	if _, err := fixture.db.Writer.ExecContext(ctx, `
		CREATE TRIGGER test_fail_http_bulk_shelf BEFORE UPDATE OF position ON shelf_books
		BEGIN SELECT RAISE(ABORT, 'sensitive bulk failure'); END`); err != nil {
		t.Fatal(err)
	}
	response = fixture.request(http.MethodPost, shelfHTTPBulkPath(atomic.ID, "remove"),
		strings.NewReader(`{"book_ids":[101]}`), fixture.admin, nil)
	expectShelfStatus(t, response, http.StatusInternalServerError)
	if strings.Contains(response.Body.String(), "sensitive") {
		t.Fatalf("internal database error exposed: %s", response.Body.String())
	}
	if ids := listShelfHTTPBooks(t, fixture, atomic.ID, fixture.admin); !reflect.DeepEqual(ids, []int64{101, 102}) {
		t.Fatalf("failed bulk remove was not rolled back: %v", ids)
	}
}

func TestShelfHTTPPreviewCoverURLs(t *testing.T) {
	fixture := newShelfHTTPFixture(t)
	ctx := context.Background()
	shelf := createHTTPShelf(t, fixture, fixture.reader, "private", "Mosaic")
	if _, err := fixture.db.Writer.ExecContext(ctx, `
		INSERT INTO books (id, library_id, title, sort_title, cover_sha256, created_at, updated_at)
		VALUES (104, 10, 'Another', 'another', ?, 1, 1)`, strings.Repeat("c", 64)); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.db.Writer.ExecContext(ctx, `
		INSERT INTO shelf_books (shelf_id, book_id, position, added_by, added_at) VALUES
		(?, 101, 0, 2, 1), (?, 102, 1, 2, 1), (?, 103, 2, 2, 1), (?, 104, 3, 2, 1)`,
		shelf.ID, shelf.ID, shelf.ID, shelf.ID); err != nil {
		t.Fatal(err)
	}
	response := fixture.request(http.MethodGet, shelfHTTPPath(shelf.ID), nil, fixture.reader, nil)
	expectShelfStatus(t, response, http.StatusOK)
	var metadata struct {
		Shelf catalog.Shelf `json:"shelf"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &metadata); err != nil {
		t.Fatal(err)
	}
	// Only books the reader may see contribute; others' private books are excluded.
	if len(metadata.Shelf.PreviewCoverURLs) != 2 {
		t.Fatalf("preview covers = %#v, want two visible covers", metadata.Shelf.PreviewCoverURLs)
	}
	if !strings.HasPrefix(metadata.Shelf.PreviewCoverURLs[0], "/api/v1/books/101/cover?v=") ||
		!strings.HasPrefix(metadata.Shelf.PreviewCoverURLs[1], "/api/v1/books/104/cover?v=") {
		t.Fatalf("preview covers = %#v, want books 101 then 104", metadata.Shelf.PreviewCoverURLs)
	}

	response = fixture.request(http.MethodGet, "/api/v1/shelves", nil, fixture.reader, nil)
	expectShelfStatus(t, response, http.StatusOK)
	if !strings.Contains(response.Body.String(), `"preview_cover_urls":[`) {
		t.Fatalf("shelf list omitted preview covers: %s", response.Body.String())
	}
	empty := createHTTPShelf(t, fixture, fixture.reader, "private", "Empty")
	if empty.PreviewCoverURLs == nil || len(empty.PreviewCoverURLs) != 0 {
		t.Fatalf("new shelf covers = %#v, want an empty slice", empty.PreviewCoverURLs)
	}
}
