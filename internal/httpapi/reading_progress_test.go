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
	"pandalibrary/internal/db"
	"pandalibrary/internal/reading"

	"github.com/go-chi/chi/v5"
)

type readingProgressFixture struct {
	db     *db.DB
	router http.Handler
	cookie *http.Cookie
}

func newReadingProgressFixture(t *testing.T) readingProgressFixture {
	t.Helper()
	ctx := context.Background()
	databases := openHTTPTestDatabase(t)
	seed := []string{
		`INSERT INTO users (id, username, display_name, password_hash, role, locale, created_at, updated_at) VALUES
			(1, 'reader', 'Reader', 'test', 'user', 'en', 1, 1)`,
		`INSERT INTO libraries (id, name, slug, created_at, updated_at) VALUES (10, 'Main', 'main', 1, 1)`,
		`INSERT INTO library_access (library_id, user_id, granted_at) VALUES (10, 1, 1)`,
		`INSERT INTO books (id, library_id, title, sort_title, created_at, updated_at) VALUES (101, 10, 'Local Book', 'local book', 1, 1)`,
		`INSERT INTO book_files (id, book_id, sha256, format, size_bytes, original_filename, created_at)
			VALUES (201, 101, 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa', 'epub', 123, 'book.epub', 1)`,
	}
	for _, statement := range seed {
		if _, err := databases.Writer.ExecContext(ctx, statement); err != nil {
			t.Fatalf("seed progress fixture: %v", err)
		}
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
	service, err := reading.NewService(databases.Writer, databases.Reader)
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	cookieProtection, err := CookieProtection(&url.URL{Scheme: "https", Host: "books.example"}, logger)
	if err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	ReadingMount(service, authentication, logger)(router, cookieProtection)
	return readingProgressFixture{
		db: databases, router: router,
		cookie: &http.Cookie{Name: sessionCookieName, Value: token},
	}
}

func TestReadingDedicatedProgressPersistsBookFileAndLWW(t *testing.T) {
	f := newReadingProgressFixture(t)
	body := `{"book_id":101,"book_file_id":201,"percentage":0.42,"locator":{"type":"cfi","value":"epubcfi(/6/2)"},` +
		`"device":"PandaLibrary Web","device_id":"device-a","updated_at":1000,"rev":1}`
	response := readingHTTPRequest(t, f.router, http.MethodPost, "/api/v1/reading/progress", body, f.cookie, "https://books.example")
	if response.Code != http.StatusOK {
		t.Fatalf("progress PUT = %d %s", response.Code, response.Body.String())
	}
	var progress reading.Progress
	if err := json.Unmarshal(response.Body.Bytes(), &progress); err != nil {
		t.Fatal(err)
	}
	if progress.BookFileID == nil || *progress.BookFileID != 201 || progress.Percentage != 0.42 ||
		progress.DeviceID != "device-a" || progress.Rev < 1 {
		t.Fatalf("progress = %+v", progress)
	}
	// An older client clock must not overwrite the newer position.
	older := `{"book_id":101,"book_file_id":201,"percentage":0.9,"locator":{"type":"cfi","value":"epubcfi(/6/9)"},` +
		`"device":"PandaLibrary Web","device_id":"device-b","updated_at":999,"rev":2}`
	response = readingHTTPRequest(t, f.router, http.MethodPost, "/api/v1/reading/progress", older, f.cookie, "https://books.example")
	if response.Code != http.StatusOK {
		t.Fatalf("stale progress PUT = %d %s", response.Code, response.Body.String())
	}
	var kept reading.Progress
	if err := json.Unmarshal(response.Body.Bytes(), &kept); err != nil || kept.Percentage != 0.42 || kept.DeviceID != "device-a" {
		t.Fatalf("LWW progress = %+v, %v", kept, err)
	}
	response = readingHTTPRequest(t, f.router, http.MethodGet, "/api/v1/reading/progress/101", "", f.cookie, "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"book_file_id":201`) {
		t.Fatalf("progress GET = %d %s", response.Code, response.Body.String())
	}
}

func TestReadingDedicatedProgressInsertsSessions(t *testing.T) {
	f := newReadingProgressFixture(t)
	body := `{"book_id":101,"book_file_id":201,"percentage":0.3,"locator":{"type":"cfi","value":"epubcfi(/6/3)"},` +
		`"device":"PandaLibrary Web","device_id":"device-a","updated_at":1000,"rev":0,` +
		`"sessions":[{"started_at":100,"ended_at":6100},{"started_at":7000,"ended_at":10000}]}`
	response := readingHTTPRequest(t, f.router, http.MethodPost, "/api/v1/reading/progress", body, f.cookie, "https://books.example")
	if response.Code != http.StatusOK {
		t.Fatalf("progress+sessions PUT = %d %s", response.Code, response.Body.String())
	}
	var count int
	if err := f.db.Reader.QueryRow(`SELECT count(*) FROM reading_sessions WHERE user_id = 1 AND book_id = 101`).Scan(&count); err != nil || count != 2 {
		t.Fatalf("reading_sessions count = %d, %v", count, err)
	}
	var seconds int64
	if err := f.db.Reader.QueryRow(`SELECT sum(active_seconds) FROM reading_sessions WHERE user_id = 1`).Scan(&seconds); err != nil || seconds != 9 {
		t.Fatalf("active seconds = %d, %v", seconds, err)
	}
	for _, invalid := range []string{
		`{"book_id":101,"percentage":1.1,"updated_at":1000}`,
		`{"book_id":101,"percentage":0.2,"updated_at":1000,"sessions":[{"started_at":10,"ended_at":5}]}`,
		`{"book_id":101,"percentage":0.2,"updated_at":1000,"unknown":true}`,
	} {
		if response := readingHTTPRequest(t, f.router, http.MethodPost, "/api/v1/reading/progress", invalid, f.cookie, "https://books.example"); response.Code != http.StatusBadRequest {
			t.Errorf("invalid progress %s = %d %s", invalid, response.Code, response.Body.String())
		}
	}
	if response := readingHTTPRequest(t, f.router, http.MethodGet, "/api/v1/reading/progress/999", "", f.cookie, ""); response.Code != http.StatusNotFound {
		t.Fatalf("missing progress = %d %s", response.Code, response.Body.String())
	}
}
