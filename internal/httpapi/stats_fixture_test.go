package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"log/slog"
	"net/http"
	"net/url"
	"testing"
	"time"

	"pandalibrary/internal/auth"
	"pandalibrary/internal/db"
	"pandalibrary/internal/stats"

	"github.com/go-chi/chi/v5"
)

type statsHTTPFixture struct {
	router  http.Handler
	handler *statsHTTP
	db      *db.DB
	cookie  *http.Cookie
	logs    *bytes.Buffer
}

func newStatsHTTPFixture(t *testing.T) statsHTTPFixture {
	t.Helper()
	ctx := context.Background()
	databases := openHTTPTestDatabase(t)
	for _, statement := range []string{
		`INSERT INTO users (id, username, password_hash, role, created_at, updated_at) VALUES
			(1, 'admin', 'x', 'admin', 1, 1), (2, 'reader', 'x', 'user', 1, 1)`,
		`INSERT INTO libraries (id, name, slug, created_at, updated_at) VALUES
			(10, 'Main', 'main', 1, 1), (20, 'Private', 'private', 1, 1)`,
		`INSERT INTO libraries (id, name, slug, kind, personal_owner_id, created_at, updated_at) VALUES
			(30, 'Private Shelf 2', 'personal-2', 'personal', 2, 1, 1)`,
		`INSERT INTO library_access (library_id, user_id, granted_at) VALUES (10, 2, 1)`,
		`INSERT INTO books (id, library_id, title, sort_title, created_at, updated_at) VALUES
			(101, 10, 'Visible', 'visible', 1, 1),
			(103, 20, 'Private', 'private', 1, 1)`,
		// Book 102 is the reader's hidden personal book. The admin cannot see
		// it (private to the reader) and the reader has hidden it, so both
		// users' stats must exclude it.
		`INSERT INTO books (id, library_id, title, sort_title, owner_id, visibility, created_at, updated_at) VALUES
			(102, 30, 'Hidden', 'hidden', 2, 'private', 1, 1)`,
		`INSERT INTO book_hidden (user_id, book_id, hidden_by, created_at) VALUES (2, 102, 2, 1)`,
		`INSERT INTO reading_sessions
			(id, user_id, book_id, source, started_at, ended_at, active_seconds, created_at) VALUES
			('00000000-0000-7000-8000-000000000001', 2, 101, 'web', 1769792400000, 1769792460000, 60, 1),
			('00000000-0000-7000-8000-000000000002', 2, 102, 'web', 1769792400000, 1769792460000, 60, 1),
			('00000000-0000-7000-8000-000000000003', 2, 103, 'web', 1769792400000, 1769792460000, 60, 1),
			('00000000-0000-7000-8000-000000000004', 1, 101, 'web', 1769792400000, 1769792460000, 60, 1),
			('00000000-0000-7000-8000-000000000005', 1, 102, 'web', 1769792400000, 1769792460000, 60, 1),
			('00000000-0000-7000-8000-000000000006', 1, 103, 'web', 1769792400000, 1769792460000, 60, 1)`,
		`INSERT INTO user_books (user_id, book_id, status, finished_at, updated_at, rev) VALUES
			(2, 101, 'finished', 1769792400000, 1, 1), (2, 102, 'finished', 1769792400000, 1, 1),
			(2, 103, 'finished', 1769792400000, 1, 1), (1, 101, 'finished', 1769792400000, 1, 1),
			(1, 102, 'finished', 1769792400000, 1, 1), (1, 103, 'finished', 1769792400000, 1, 1)`,
	} {
		if _, err := databases.Writer.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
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
	service, err := stats.NewService(databases.Reader)
	if err != nil {
		t.Fatal(err)
	}
	logs := &bytes.Buffer{}
	logger := slog.New(slog.NewTextHandler(logs, nil))
	protection, err := CookieProtection(&url.URL{Scheme: "https", Host: "books.example"}, logger)
	if err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	StatsMount(service, authentication, logger)(router, protection)
	return statsHTTPFixture{
		router: router, handler: &statsHTTP{service: service, logger: logger}, db: databases,
		cookie: &http.Cookie{Name: sessionCookieName, Value: token}, logs: logs,
	}
}
