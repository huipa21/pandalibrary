package httpapi

import (
	"net/http"
	"strings"
	"testing"

	"pandalibrary/internal/catalog"
)

func TestShelfHTTPLibraryScope(t *testing.T) {
	f := newShelfHTTPFixture(t)
	shelf := createHTTPShelf(t, f, f.reader, "private", "Reusable")
	expectShelfStatus(t, f.request(http.MethodPut, shelfHTTPBookPath(shelf.ID, 101), nil, f.reader, nil), http.StatusOK)
	response := f.request(http.MethodPost, "/api/v1/shelves",
		strings.NewReader(`{"kind":"private","name":"All"}`), f.reader, nil)
	expectShelfStatus(t, response, http.StatusCreated)
	second := decodeBody[map[string]catalog.Shelf](t, response.Result())["shelf"]
	paths := []string{
		"/api/v1/shelves",
		shelfHTTPPath(shelf.ID),
		shelfHTTPPath(shelf.ID) + "/books",
		shelfHTTPPath(second.ID),
		shelfHTTPPath(second.ID) + "/books",
		"/api/v1/shelves/system/favorites",
		"/api/v1/shelves/system/favorites/books",
		"/api/v1/shelves/system/unshelved",
		"/api/v1/shelves/system/unshelved/books",
	}

	for _, path := range paths {
		for _, query := range []string{"0", "-1", "abc", "9223372036854775808", "", "10&library_id=20"} {
			t.Run(path+"/invalid/"+query, func(t *testing.T) {
				expectShelfStatus(t, f.request(http.MethodGet, path+"?library_id="+query, nil, f.reader, nil), http.StatusBadRequest)
			})
		}
		for _, query := range []string{"9999"} {
			t.Run(path+"/inaccessible/"+query, func(t *testing.T) {
				expectShelfStatus(t, f.request(http.MethodGet, path+"?library_id="+query, nil, f.reader, nil), http.StatusNotFound)
			})
		}
		expectShelfStatus(t, f.request(http.MethodGet, path+"?library_id=10", nil, f.reader, nil), http.StatusOK)
	}
	// Book 103 is now a private book owned by another user, so add a public
	// library-20 book the reader can reach (public libraries are readable by all).
	if _, err := f.db.Writer.Exec(`INSERT INTO books (id, library_id, title, sort_title, created_at, updated_at)
		VALUES (107, 20, 'Scoped', 'scoped', 1, 1)`); err != nil {
		t.Fatal(err)
	}
	expectShelfStatus(t, f.request(http.MethodPut, shelfHTTPBookPath(shelf.ID, 107), nil, f.reader, nil), http.StatusOK)
	for _, test := range []struct {
		library string
		wantID  int64
	}{{"10", 101}, {"20", 107}} {
		response := f.request(http.MethodGet, shelfHTTPPath(shelf.ID)+"/books?library_id="+test.library, nil, f.reader, nil)
		expectShelfStatus(t, response, http.StatusOK)
		page := decodeBody[catalog.Page[catalog.Book]](t, response.Result())
		if len(page.Items) != 1 || page.Items[0].ID != test.wantID {
			t.Fatalf("scoped books = %+v", page)
		}
	}
	for _, path := range paths {
		response := f.request(http.MethodGet, path+"?library_id=30", nil, f.reader, nil)
		expectShelfStatus(t, response, http.StatusOK)
		if strings.HasSuffix(path, "/books") {
			page := decodeBody[catalog.Page[catalog.Book]](t, response.Result())
			if len(page.Items) != 0 {
				t.Fatalf("empty library books = %+v", page)
			}
		}
	}
	for _, path := range []string{"/api/v1/libraries", "/api/v1/libraries/10"} {
		response := f.request(http.MethodGet, path, nil, f.reader, nil)
		expectShelfStatus(t, response, http.StatusOK)
		if !strings.Contains(response.Body.String(), `"visible_book_count":1`) {
			t.Fatalf("library count contract missing: %s", response.Body.String())
		}
	}
}

func TestShelfHTTPFilteredBrowsing(t *testing.T) {
	f := newShelfHTTPFixture(t)
	shelf := createHTTPShelf(t, f, f.reader, "private", "Filtered")
	expectShelfStatus(t, f.request(http.MethodPut, shelfHTTPBookPath(shelf.ID, 101), nil, f.reader, nil), http.StatusOK)
	paths := []string{
		shelfHTTPPath(shelf.ID) + "/books",
		"/api/v1/shelves/system/favorites/books",
		"/api/v1/shelves/system/unshelved/books",
	}
	for _, path := range paths {
		for _, query := range []string{
			"author_id=0", "series_id=abc", "tag_id=-1", "sort=unknown",
			"sort=series", "sort=title&sort=added", "sort=title&library_id=9999",
			"reading_status=done", "reading_status=finished,,reading",
		} {
			want := http.StatusBadRequest
			if strings.Contains(query, "library_id=9999") {
				want = http.StatusNotFound
			}
			t.Run(path+"/"+query, func(t *testing.T) {
				expectShelfStatus(t, f.request(http.MethodGet, path+"?"+query, nil, f.reader, nil), want)
			})
		}
		expectShelfStatus(t, f.request(http.MethodGet, path+"?sort=series&series_id=1&author_id=1&tag_id=1&library_id=10", nil, f.reader, nil), http.StatusOK)
	}
	response := f.request(http.MethodGet, shelfHTTPPath(shelf.ID)+"/books?sort=title&author_id=1", nil, f.reader, nil)
	expectShelfStatus(t, response, http.StatusOK)
	page := decodeBody[catalog.Page[catalog.Book]](t, response.Result())
	if len(page.Items) != 1 || page.Items[0].ID != 101 {
		t.Fatalf("filtered shelf books = %+v", page)
	}
}

func TestShelfHTTPReadingStatusFilter(t *testing.T) {
	f := newShelfHTTPFixture(t)
	shelf := createHTTPShelf(t, f, f.reader, "private", "Statuses")
	if _, err := f.db.Writer.Exec(`
		INSERT INTO books (id, library_id, title, sort_title, created_at, updated_at)
		VALUES (107, 10, 'Second', 'second', 1, 1);
		INSERT INTO user_books (user_id, book_id, status, updated_at, rev) VALUES
			(2, 101, 'finished', 1, 1), (2, 107, 'finished', 1, 2)`); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{101, 107} {
		expectShelfStatus(t, f.request(http.MethodPut, shelfHTTPBookPath(shelf.ID, id), nil, f.reader, nil), http.StatusOK)
	}
	path := shelfHTTPPath(shelf.ID) + "/books"
	response := f.request(http.MethodGet, path+"?reading_status=finished", nil, f.reader, nil)
	expectShelfStatus(t, response, http.StatusOK)
	if page := decodeBody[catalog.Page[catalog.Book]](t, response.Result()); len(page.Items) != 2 {
		t.Fatalf("finished shelf books = %+v", page)
	}
	response = f.request(http.MethodGet, path+"?reading_status=reading", nil, f.reader, nil)
	expectShelfStatus(t, response, http.StatusOK)
	if page := decodeBody[catalog.Page[catalog.Book]](t, response.Result()); len(page.Items) != 0 {
		t.Fatalf("reading shelf books = %+v", page)
	}
	for _, target := range []string{
		path + "?reading_status=done",
		path + "?reading_status=finished,,reading",
		"/api/v1/shelves/system/unshelved/books?reading_status=done",
	} {
		expectShelfStatus(t, f.request(http.MethodGet, target, nil, f.reader, nil), http.StatusBadRequest)
	}
	response = f.request(http.MethodGet, path+"?reading_status=finished&limit=1", nil, f.reader, nil)
	expectShelfStatus(t, response, http.StatusOK)
	page := decodeBody[catalog.Page[catalog.Book]](t, response.Result())
	if len(page.Items) != 1 || page.NextCursor == nil {
		t.Fatalf("first finished page = %+v", page)
	}
	expectShelfStatus(t, f.request(http.MethodGet, path+"?reading_status=reading&cursor="+*page.NextCursor, nil, f.reader, nil), http.StatusBadRequest)
	response = f.request(http.MethodGet, "/api/v1/shelves/system/unshelved/books?reading_status=finished", nil, f.reader, nil)
	expectShelfStatus(t, response, http.StatusOK)
	if unsafe := decodeBody[catalog.Page[catalog.Book]](t, response.Result()); len(unsafe.Items) != 0 {
		t.Fatalf("unshelved finished books = %+v (both books are shelved)", unsafe)
	}
}
