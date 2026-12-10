package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"pandalibrary/internal/auth"
	"pandalibrary/internal/reading"

	"github.com/go-chi/chi/v5"
)

const (
	visibleHash = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	secretHash  = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	hiddenHash  = "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
)

func newBooksLookupFixture(t *testing.T) (http.Handler, *http.Cookie, *auth.Service) {
	t.Helper()
	ctx := context.Background()
	databases := openHTTPTestDatabase(t)
	exec := func(statement string, args ...any) {
		if _, err := databases.Writer.ExecContext(ctx, statement, args...); err != nil {
			t.Fatalf("seed lookup fixture: %v", err)
		}
	}
	seed := []struct {
		query string
		args  []any
	}{
		{query: `INSERT INTO users (id, username, display_name, password_hash, role, locale, created_at, updated_at) VALUES
			(1, 'reader', 'Reader', 'test', 'user', 'en', 1, 1)`},
		{query: `INSERT INTO libraries (id, name, slug, kind, personal_owner_id, created_at, updated_at) VALUES
			(10, 'Main', 'main', 'public', NULL, 1, 1), (20, 'Secret', 'secret', 'public', NULL, 1, 1),
			(30, 'Private Shelf 1', 'personal-1', 'personal', 1, 1, 1)`},
		{query: `INSERT INTO library_access (library_id, user_id, granted_at, role) VALUES (10, 1, 1, 'reader'), (30, 1, 1, 'owner')`},
		{query: `INSERT INTO authors (id, name, sort_name, created_at) VALUES
			(1, 'Élodie Writer', 'Élodie Writer', 1), (2, 'Secret Author', 'Secret Author', 1)`},
		{query: `INSERT INTO books (id, library_id, title, sort_title, visibility, owner_id, created_at, updated_at) VALUES
			(101, 10, 'The Café Odyssey', 'café odyssey', 'library', NULL, 1, 1),
			(102, 20, 'Café Secret', 'café secret', 'library', NULL, 1, 1),
			(103, 10, 'Plain Book', 'plain book', 'library', NULL, 1, 1),
			(104, 30, 'Personal Lantern', 'personal lantern', 'private', 1, 1, 1),
			(105, 30, 'Hidden Harbor', 'hidden harbor', 'private', 1, 1, 1)`},
		{query: `INSERT INTO book_authors (book_id, author_id, role, position) VALUES
			(101, 1, 'author', 0), (102, 2, 'author', 0)`},
		{query: `INSERT INTO book_identifiers (book_id, scheme, value) VALUES
			(103, 'isbn13', '9780306406157')`},
		{query: `INSERT INTO book_files (id, book_id, sha256, format, size_bytes, original_filename, created_at) VALUES
			(201, 101, ?, 'epub', 123, 'cafe.epub', 1),
			(202, 102, ?, 'pdf', 456, 'secret.pdf', 1),
			(203, 105, ?, 'epub', 789, 'hidden.epub', 1)`, args: []any{visibleHash, secretHash, hiddenHash}},
		{query: `INSERT INTO book_hidden (user_id, book_id, hidden_by, created_at) VALUES (1, 105, 1, 1)`},
	}
	for _, statement := range seed {
		exec(statement.query, statement.args...)
	}
	token := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	tokenHash := sha256.Sum256([]byte(token))
	if _, err := databases.Writer.ExecContext(ctx, `
		INSERT INTO sessions (token_hash, user_id, created_at, expires_at, last_seen_at, user_agent, ip)
		VALUES (?, 1, ?, ?, ?, '', '')`, tokenHash[:], time.Now().UnixMilli(),
		time.Now().Add(time.Hour).UnixMilli(), time.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	authentication, err := auth.NewService(ctx, databases.Writer, databases.Reader, true)
	if err != nil {
		t.Fatal(err)
	}
	readingService, err := reading.NewService(databases.Writer, databases.Reader)
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	cookieProtection, err := CookieProtection(&url.URL{Scheme: "https", Host: "books.example"}, logger)
	if err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	BooksLookupMount(databases.Reader, readingService, authentication, logger)(router, cookieProtection)
	ReadingMount(readingService, authentication, logger)(router, cookieProtection)
	return router, &http.Cookie{Name: sessionCookieName, Value: token}, authentication
}

func TestBooksLookupByHashContractAndVisibility(t *testing.T) {
	router, cookie, authentication := newBooksLookupFixture(t)
	response := readingHTTPRequest(t, router, http.MethodGet, "/api/v1/books/by-hash/"+visibleHash, "", cookie, "")
	if response.Code != http.StatusOK {
		t.Fatalf("by-hash hit = %d %s", response.Code, response.Body.String())
	}
	var body struct {
		BookID                int64    `json:"book_id"`
		BookFileID            int64    `json:"book_file_id"`
		Title                 string   `json:"title"`
		Authors               []string `json:"authors"`
		Format                string   `json:"format"`
		LibraryID             int64    `json:"library_id"`
		VisibilityCheckPassed bool     `json:"visibility_check_passed"`
		Progress              any      `json:"progress"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.BookID != 101 || body.BookFileID != 201 || body.Title != "The Café Odyssey" ||
		len(body.Authors) != 1 || body.Authors[0] != "Élodie Writer" || body.Format != "epub" ||
		body.LibraryID != 10 || !body.VisibilityCheckPassed || body.Progress != nil {
		t.Fatalf("by-hash body = %+v", body)
	}
	for _, hash := range []string{strings.Repeat("c", 64), "not-a-hash"} {
		response := readingHTTPRequest(t, router, http.MethodGet, "/api/v1/books/by-hash/"+hash, "", cookie, "")
		if response.Code != http.StatusNotFound {
			t.Errorf("by-hash %q = %d %s, want 404", hash, response.Code, response.Body.String())
		}
	}
	if response := readingHTTPRequest(t, router, http.MethodGet, "/api/v1/books/by-hash/"+visibleHash, "", nil, ""); response.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated by-hash = %d", response.Code)
	}
	put := `{"book_id":101,"book_file_id":201,"percentage":0.25,"locator":{"type":"cfi","value":"epubcfi(/6/2)"},` +
		`"device":"PandaLibrary Web","device_id":"device-a","updated_at":1000,"rev":1}`
	if response := readingHTTPRequest(t, router, http.MethodPost, "/api/v1/reading/progress", put, cookie, "https://books.example"); response.Code != http.StatusOK {
		t.Fatalf("seed progress = %d %s", response.Code, response.Body.String())
	}
	response = readingHTTPRequest(t, router, http.MethodGet, "/api/v1/books/by-hash/"+visibleHash, "", cookie, "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"percentage":0.25`) ||
		!strings.Contains(response.Body.String(), `"device_id":"device-a"`) {
		t.Fatalf("by-hash progress = %d %s", response.Code, response.Body.String())
	}
	ctx := context.Background()
	if response := readingHTTPRequest(t, router, http.MethodGet, "/api/v1/books/by-hash/"+hiddenHash, "", cookie, ""); response.Code != http.StatusNotFound {
		t.Errorf("locked hidden by-hash = %d %s, want 404", response.Code, response.Body.String())
	}
	if err := authentication.SetPrivateShelfUnlocked(ctx, cookie.Value, true); err != nil {
		t.Fatal(err)
	}
	unlocked := readingHTTPRequest(t, router, http.MethodGet, "/api/v1/books/by-hash/"+hiddenHash, "", cookie, "")
	if unlocked.Code != http.StatusOK {
		t.Fatalf("unlocked hidden by-hash = %d %s", unlocked.Code, unlocked.Body.String())
	}
	var hiddenBody struct {
		BookID                int64  `json:"book_id"`
		BookFileID            int64  `json:"book_file_id"`
		Title                 string `json:"title"`
		Format                string `json:"format"`
		LibraryID             int64  `json:"library_id"`
		VisibilityCheckPassed bool   `json:"visibility_check_passed"`
	}
	if err := json.Unmarshal(unlocked.Body.Bytes(), &hiddenBody); err != nil {
		t.Fatal(err)
	}
	if hiddenBody.BookID != 105 || hiddenBody.BookFileID != 203 || hiddenBody.Title != "Hidden Harbor" ||
		hiddenBody.Format != "epub" || hiddenBody.LibraryID != 30 || !hiddenBody.VisibilityCheckPassed {
		t.Fatalf("unlocked hidden by-hash body = %+v", hiddenBody)
	}
	if err := authentication.SetPrivateShelfUnlocked(ctx, cookie.Value, false); err != nil {
		t.Fatal(err)
	}
	if response := readingHTTPRequest(t, router, http.MethodGet, "/api/v1/books/by-hash/"+hiddenHash, "", cookie, ""); response.Code != http.StatusNotFound {
		t.Errorf("re-locked hidden by-hash = %d %s, want 404", response.Code, response.Body.String())
	}
}

type booksMatchBody struct {
	Results []struct {
		BookID  int64    `json:"book_id"`
		Title   string   `json:"title"`
		Authors []string `json:"authors"`
		Library struct {
			ID       int64  `json:"id"`
			Name     string `json:"name"`
			Personal bool   `json:"personal"`
		} `json:"library"`
	} `json:"results"`
}

func TestBooksMatchTitleAuthorISBNAndVisibility(t *testing.T) {
	router, cookie, authentication := newBooksLookupFixture(t)
	for _, test := range []struct {
		query string
		want  []int64
	}{
		{"", nil},
		{"café", []int64{101, 102}},
		{"cafe", []int64{101, 102}},
		{"CAFÉ", []int64{101, 102}},
		{"odyssey", []int64{101}},
		{"élodie", []int64{101}},
		{"9780306406157", []int64{103}},
		{"978-0-306-40615-7", []int64{103}},
		{"secret", []int64{102}},
	} {
		name := test.query
		if name == "" {
			name = "empty"
		}
		t.Run(name, func(t *testing.T) {
			response := readingHTTPRequest(t, router, http.MethodGet, "/api/v1/books/match?q="+url.QueryEscape(test.query), "", cookie, "")
			if response.Code != http.StatusOK {
				t.Fatalf("%q = %d %s", test.query, response.Code, response.Body.String())
			}
			var body booksMatchBody
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body.Results == nil {
				t.Fatalf("%q results are null, want an array", test.query)
			}
			var got []int64
			for _, result := range body.Results {
				got = append(got, result.BookID)
			}
			if len(got) != len(test.want) || len(got) > 0 && got[0] != test.want[0] {
				t.Fatalf("%q results = %v, want %v (%s)", test.query, got, test.want, response.Body.String())
			}
			if len(body.Results) > 0 && (test.query == "café" || test.query == "cafe") {
				if body.Results[0].Title != "The Café Odyssey" || body.Results[0].Library.Name != "Main" ||
					body.Results[0].Library.Personal ||
					len(body.Results[0].Authors) != 1 || body.Results[0].Authors[0] != "Élodie Writer" {
					t.Fatalf("match shape = %+v", body.Results[0])
				}
			}
		})
	}
	t.Run("personal library", func(t *testing.T) {
		response := readingHTTPRequest(t, router, http.MethodGet, "/api/v1/books/match?q=lantern", "", cookie, "")
		if response.Code != http.StatusOK {
			t.Fatalf("personal match = %d %s", response.Code, response.Body.String())
		}
		var body booksMatchBody
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if len(body.Results) != 1 {
			t.Fatalf("personal match results = %+v, want one result", body.Results)
		}
		library := body.Results[0].Library
		if body.Results[0].BookID != 104 || library.ID != 30 || library.Name != "Private Shelf 1" || !library.Personal {
			t.Fatalf("personal match shape = %+v", body.Results[0])
		}
	})
	t.Run("hidden personal library", func(t *testing.T) {
		ctx := context.Background()
		locked := readingHTTPRequest(t, router, http.MethodGet, "/api/v1/books/match?q=harbor", "", cookie, "")
		if locked.Code != http.StatusOK {
			t.Fatalf("locked hidden match = %d %s", locked.Code, locked.Body.String())
		}
		var lockedBody booksMatchBody
		if err := json.Unmarshal(locked.Body.Bytes(), &lockedBody); err != nil {
			t.Fatal(err)
		}
		if len(lockedBody.Results) != 0 {
			t.Fatalf("locked hidden match results = %+v, want none", lockedBody.Results)
		}
		if err := authentication.SetPrivateShelfUnlocked(ctx, cookie.Value, true); err != nil {
			t.Fatal(err)
		}
		unlocked := readingHTTPRequest(t, router, http.MethodGet, "/api/v1/books/match?q=harbor", "", cookie, "")
		if unlocked.Code != http.StatusOK {
			t.Fatalf("unlocked hidden match = %d %s", unlocked.Code, unlocked.Body.String())
		}
		var unlockedBody booksMatchBody
		if err := json.Unmarshal(unlocked.Body.Bytes(), &unlockedBody); err != nil {
			t.Fatal(err)
		}
		if len(unlockedBody.Results) != 1 {
			t.Fatalf("unlocked hidden match results = %+v, want one result", unlockedBody.Results)
		}
		result := unlockedBody.Results[0]
		if result.BookID != 105 || result.Title != "Hidden Harbor" || result.Library.ID != 30 ||
			result.Library.Name != "Private Shelf 1" || !result.Library.Personal {
			t.Fatalf("unlocked hidden match shape = %+v", result)
		}
		if err := authentication.SetPrivateShelfUnlocked(ctx, cookie.Value, false); err != nil {
			t.Fatal(err)
		}
		relocked := readingHTTPRequest(t, router, http.MethodGet, "/api/v1/books/match?q=harbor", "", cookie, "")
		var relockedBody booksMatchBody
		if err := json.Unmarshal(relocked.Body.Bytes(), &relockedBody); err != nil {
			t.Fatal(err)
		}
		if relocked.Code != http.StatusOK || len(relockedBody.Results) != 0 {
			t.Fatalf("re-locked hidden match = %d %+v, want none", relocked.Code, relockedBody.Results)
		}
	})
	for _, query := range []string{"q=x&unknown=1", "q=a&q=b", "q=" + strings.Repeat("x", 257)} {
		if response := readingHTTPRequest(t, router, http.MethodGet, "/api/v1/books/match?"+query, "", cookie, ""); response.Code != http.StatusBadRequest {
			t.Errorf("invalid match %q = %d %s", query, response.Code, response.Body.String())
		}
	}
}
