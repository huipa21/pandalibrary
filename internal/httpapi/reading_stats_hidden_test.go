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

func TestReadingHTTPUnlockPlumbingExposesHiddenPersonalBook(t *testing.T) {
	ctx := context.Background()
	databases := openHTTPTestDatabase(t)
	seed := []string{
		`INSERT INTO users (id, username, password_hash, role, created_at, updated_at) VALUES
			(2, 'reader', 'x', 'user', 1, 1)`,
		`INSERT INTO libraries (id, name, slug, kind, personal_owner_id, created_at, updated_at) VALUES
			(30, 'Private Shelf', 'personal-2', 'personal', 2, 1, 1)`,
		`INSERT INTO books (id, library_id, title, sort_title, owner_id, visibility, created_at, updated_at) VALUES
			(110, 30, 'Secret', 'secret', 2, 'private', 1, 1)`,
		`INSERT INTO book_hidden (user_id, book_id, hidden_by, created_at) VALUES (2, 110, 2, 1)`,
	}
	for _, statement := range seed {
		if _, err := databases.Writer.ExecContext(ctx, statement); err != nil {
			t.Fatalf("seed manifest: %v", err)
		}
	}
	token := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	hash := sha256.Sum256([]byte(token))
	now := time.Now()
	if _, err := databases.Writer.ExecContext(ctx, `INSERT INTO sessions
		(token_hash, user_id, created_at, expires_at, last_seen_at, user_agent, ip)
		VALUES (?, 2, ?, ?, ?, '', '')`, hash[:], now.UnixMilli(), now.Add(time.Hour).UnixMilli(), now.UnixMilli()); err != nil {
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
	protection, err := CookieProtection(&url.URL{Scheme: "https", Host: "books.example"}, logger)
	if err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	ReadingMount(service, authentication, logger)(router, protection)
	cookie := &http.Cookie{Name: sessionCookieName, Value: token}

	lockedState := readingHTTPRequest(t, router, http.MethodGet, "/api/v1/me/books/110", "", cookie, "")
	if lockedState.Code != http.StatusNotFound {
		t.Fatalf("locked book state = %d %s", lockedState.Code, lockedState.Body.String())
	}
	if _, err := databases.Writer.ExecContext(ctx, "UPDATE sessions SET private_shelf_unlocked = 1"); err != nil {
		t.Fatal(err)
	}
	unlockedState := readingHTTPRequest(t, router, http.MethodGet, "/api/v1/me/books/110", "", cookie, "")
	if unlockedState.Code != http.StatusOK {
		t.Fatalf("unlocked book state = %d %s", unlockedState.Code, unlockedState.Body.String())
	}
	pushBody := `{"mutations":[{"entity":"user_books","key":"110","op":"upsert","data":{"status":"reading","book_id":110},"updated_at":100}]}`
	push := readingHTTPRequest(t, router, http.MethodPost, "/api/v1/sync/push", pushBody, cookie, "https://books.example")
	if push.Code != http.StatusOK || !strings.Contains(push.Body.String(), `"status":"applied"`) {
		t.Fatalf("unlocked push = %d %s", push.Code, push.Body.String())
	}
	unlockedStates := readingHTTPRequest(t, router, http.MethodGet, "/api/v1/me/book-states?ids=110", "", cookie, "")
	if unlockedStates.Code != http.StatusOK || !strings.Contains(unlockedStates.Body.String(), `"book_id":110`) {
		t.Fatalf("unlocked book states = %d %s", unlockedStates.Code, unlockedStates.Body.String())
	}
	unlockedPull := readingHTTPRequest(t, router, http.MethodGet, "/api/v1/sync/pull?cursor=0", "", cookie, "")
	if unlockedPull.Code != http.StatusOK || !strings.Contains(unlockedPull.Body.String(), `"book_id":110`) {
		t.Fatalf("unlocked pull = %d %s", unlockedPull.Code, unlockedPull.Body.String())
	}

	if _, err := databases.Writer.ExecContext(ctx, "UPDATE sessions SET private_shelf_unlocked = 0"); err != nil {
		t.Fatal(err)
	}
	lockedAgain := readingHTTPRequest(t, router, http.MethodGet, "/api/v1/me/books/110", "", cookie, "")
	if lockedAgain.Code != http.StatusNotFound {
		t.Fatalf("relocked book state = %d %s", lockedAgain.Code, lockedAgain.Body.String())
	}
	lockedStates := readingHTTPRequest(t, router, http.MethodGet, "/api/v1/me/book-states?ids=110", "", cookie, "")
	if lockedStates.Code != http.StatusOK || strings.Contains(lockedStates.Body.String(), `"book_id":110`) {
		t.Fatalf("relocked book states = %d %s", lockedStates.Code, lockedStates.Body.String())
	}
	lockedPull := readingHTTPRequest(t, router, http.MethodGet, "/api/v1/sync/pull?cursor=0", "", cookie, "")
	if lockedPull.Code != http.StatusOK {
		t.Fatalf("relocked pull = %d %s", lockedPull.Code, lockedPull.Body.String())
	}
	var pulled reading.PullResponse
	if err := json.Unmarshal(lockedPull.Body.Bytes(), &pulled); err != nil {
		t.Fatal(err)
	}
	if len(pulled.UserBooks) != 0 {
		t.Fatalf("relocked pull exposed hidden book = %+v", pulled.UserBooks)
	}
}
