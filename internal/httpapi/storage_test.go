package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pandalibrary/internal/auth"
	"pandalibrary/internal/storage"

	"github.com/go-chi/chi/v5"
)

type storageHTTPFixture struct {
	router http.Handler
	admin  *http.Cookie
	user   *http.Cookie
}

func newStorageHTTPFixture(t *testing.T) storageHTTPFixture {
	t.Helper()
	databases := openHTTPTestDatabase(t)
	authentication, err := auth.NewService(t.Context(), databases.Writer, databases.Reader, false)
	if err != nil {
		t.Fatal(err)
	}
	cookies := make(map[string]*http.Cookie)
	for _, role := range []string{"admin", "user"} {
		user, err := authentication.CreateUser(t.Context(), auth.CreateUserInput{
			Username: role, Role: role, Locale: "en", Password: "temporary password",
		})
		if err != nil {
			t.Fatal(err)
		}
		password := "replacement horse battery"
		if err := authentication.ChangePassword(t.Context(), user.ID, "temporary password", password); err != nil {
			t.Fatal(err)
		}
		session, err := authentication.Login(t.Context(), role, password, "", "")
		if err != nil {
			t.Fatal(err)
		}
		cookies[role] = &http.Cookie{Name: sessionCookieName, Value: session.Token}
	}
	dataDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dataDir, "files"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "files", "book.epub"), make([]byte, 64), 0o600); err != nil {
		t.Fatal(err)
	}
	service, err := storage.NewService(databases.Writer, databases.Reader, dataDir)
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	protection, err := CookieProtection(&url.URL{Scheme: "https", Host: "books.example"}, logger)
	if err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	StorageMount(service, authentication, logger)(router, protection)
	return storageHTTPFixture{router: router, admin: cookies["admin"], user: cookies["user"]}
}

func storageHTTPRequest(t *testing.T, handler http.Handler, method, path string, body any, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(encoded)
	}
	request := httptest.NewRequest(method, path, reader)
	request.RemoteAddr = "192.0.2.10:54321"
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if cookie != nil {
		request.AddCookie(cookie)
	}
	request.Header.Set("Origin", "https://books.example")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func decodeStorageSettings(t *testing.T, response *httptest.ResponseRecorder) storage.Limits {
	t.Helper()
	var body struct {
		Settings storage.Limits `json:"settings"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode settings: %v; body = %s", err, response.Body)
	}
	return body.Settings
}

func TestStorageAdminSettingsAndPersonalUsage(t *testing.T) {
	fixture := newStorageHTTPFixture(t)

	adminRead := storageHTTPRequest(t, fixture.router, http.MethodGet, "/api/v1/admin/storage", nil, fixture.admin)
	if adminRead.Code != http.StatusOK || adminRead.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("admin read = %d %q %s", adminRead.Code, adminRead.Header().Get("Cache-Control"), adminRead.Body)
	}
	if strings.Contains(adminRead.Body.String(), `"title"`) {
		t.Fatalf("admin read leaks a title field: %s", adminRead.Body)
	}
	var adminBody struct {
		Report   json.RawMessage `json:"report"`
		Settings storage.Limits  `json:"settings"`
	}
	if err := json.Unmarshal(adminRead.Body.Bytes(), &adminBody); err != nil {
		t.Fatalf("decode admin read: %v; body = %s", err, adminRead.Body)
	}
	if len(adminBody.Report) == 0 || adminBody.Settings != storage.DefaultLimits() {
		t.Fatalf("admin read report = %s, settings = %+v", adminBody.Report, adminBody.Settings)
	}

	update := storage.Limits{Version: 1, MaxBooks: 7, MaxFiles: 2, MaxBytes: 4096}
	written := storageHTTPRequest(t, fixture.router, http.MethodPut, "/api/v1/admin/storage/settings", update, fixture.admin)
	if written.Code != http.StatusOK || written.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("admin write = %d %q %s", written.Code, written.Header().Get("Cache-Control"), written.Body)
	}
	if strings.Contains(written.Body.String(), `"title"`) {
		t.Fatalf("admin write leaks a title field: %s", written.Body)
	}
	if settings := decodeStorageSettings(t, written); settings != update {
		t.Fatalf("written settings = %+v, want %+v", settings, update)
	}

	persisted := storageHTTPRequest(t, fixture.router, http.MethodGet, "/api/v1/admin/storage", nil, fixture.admin)
	if settings := decodeStorageSettings(t, persisted); settings != update {
		t.Fatalf("persisted settings = %+v, want %+v", settings, update)
	}

	me := storageHTTPRequest(t, fixture.router, http.MethodGet, "/api/v1/me/private-shelf/storage", nil, fixture.user)
	if me.Code != http.StatusOK || me.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("personal usage = %d %q %s", me.Code, me.Header().Get("Cache-Control"), me.Body)
	}
	if strings.Contains(me.Body.String(), `"title"`) {
		t.Fatalf("personal usage leaks a title field: %s", me.Body)
	}
	var personal struct {
		Usage  storage.Usage  `json:"usage"`
		Limits storage.Limits `json:"limits"`
	}
	if err := json.Unmarshal(me.Body.Bytes(), &personal); err != nil {
		t.Fatalf("decode personal usage: %v; body = %s", err, me.Body)
	}
	if personal.Limits != update {
		t.Fatalf("personal limits = %+v, want %+v", personal.Limits, update)
	}

	requireProblem(t, storageHTTPRequest(t, fixture.router, http.MethodGet, "/api/v1/admin/storage", nil, fixture.user), http.StatusForbidden)

	negative := storageHTTPRequest(t, fixture.router, http.MethodPut, "/api/v1/admin/storage/settings",
		storage.Limits{MaxBooks: -1}, fixture.admin)
	requireProblem(t, negative, http.StatusBadRequest)
	if negative.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("negative write cache control = %q", negative.Header().Get("Cache-Control"))
	}
}
