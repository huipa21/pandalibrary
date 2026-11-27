package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"pandalibrary/internal/auth"
	"pandalibrary/internal/display"

	"github.com/go-chi/chi/v5"
)

type displayHTTPFixture struct {
	router http.Handler
	admin  *http.Cookie
	user   *http.Cookie
}

func newDisplayHTTPFixture(t *testing.T) displayHTTPFixture {
	t.Helper()
	databases := openHTTPTestDatabase(t)
	authentication, err := auth.NewService(t.Context(), databases.Writer, databases.Reader, false)
	if err != nil {
		t.Fatal(err)
	}
	cookies := make(map[string]*http.Cookie)
	for _, role := range []string{"admin", "user"} {
		if _, err := authentication.CreateUser(t.Context(), auth.CreateUserInput{
			Username: role, Role: role, Locale: "en", Password: "correct horse battery",
		}); err != nil {
			t.Fatal(err)
		}
		session, err := authentication.Login(t.Context(), role, "correct horse battery", "", "")
		if err != nil {
			t.Fatal(err)
		}
		cookies[role] = &http.Cookie{Name: sessionCookieName, Value: session.Token}
	}
	service, err := display.NewService(databases.Writer, databases.Reader)
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	protection, err := CookieProtection(&url.URL{Scheme: "https", Host: "books.example"}, logger)
	if err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	DisplayMount(service, authentication, logger)(router, protection)
	return displayHTTPFixture{router: router, admin: cookies["admin"], user: cookies["user"]}
}

func displayRequest(t *testing.T, handler http.Handler, method, path string, body any, cookie *http.Cookie, origin string) *httptest.ResponseRecorder {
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
	if cookie != nil {
		request.AddCookie(cookie)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if origin != "" {
		request.Header.Set("Origin", origin)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func TestDisplayPublicReadAndAdminWrite(t *testing.T) {
	fixture := newDisplayHTTPFixture(t)
	public := displayRequest(t, fixture.router, http.MethodGet, "/api/v1/display", nil, nil, "")
	if public.Code != http.StatusOK || public.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("public defaults = %d %q %s", public.Code, public.Header().Get("Cache-Control"), public.Body)
	}
	var defaults display.Settings
	if err := json.Unmarshal(public.Body.Bytes(), &defaults); err != nil || defaults != display.DefaultSettings {
		t.Fatalf("public defaults = %+v, %v; body = %s", defaults, err, public.Body)
	}

	want := display.DefaultSettings
	want.TimeZone = "America/New_York"
	want.FormatLocale = "en-GB"
	want.DateFormat = display.Format{Kind: "custom", Pattern: "dd-mmm-yyyy"}
	want.TimeFormat = display.Format{Kind: "preset", ID: "24h"}
	written := displayRequest(t, fixture.router, http.MethodPut, "/api/v1/admin/display", want, fixture.admin, "https://books.example")
	if written.Code != http.StatusOK {
		t.Fatalf("admin write = %d %s", written.Code, written.Body)
	}
	var updated display.Settings
	if err := json.Unmarshal(written.Body.Bytes(), &updated); err != nil || updated != want {
		t.Fatalf("written = %+v, %v; body = %s", updated, err, written.Body)
	}
	read := displayRequest(t, fixture.router, http.MethodGet, "/api/v1/display", nil, nil, "")
	var persisted display.Settings
	if err := json.Unmarshal(read.Body.Bytes(), &persisted); err != nil || persisted != want {
		t.Fatalf("persisted = %+v, %v; body = %s", persisted, err, read.Body)
	}
	adminRead := displayRequest(t, fixture.router, http.MethodGet, "/api/v1/admin/display", nil, fixture.admin, "")
	var adminSettings display.Settings
	if err := json.Unmarshal(adminRead.Body.Bytes(), &adminSettings); err != nil || adminRead.Code != http.StatusOK || adminSettings != want {
		t.Fatalf("admin read = %d %+v, %v; body = %s", adminRead.Code, adminSettings, err, adminRead.Body)
	}
}

func TestDisplayAdminAuthorizationAndOrigin(t *testing.T) {
	fixture := newDisplayHTTPFixture(t)
	valid := display.DefaultSettings
	for _, test := range []struct {
		name   string
		cookie *http.Cookie
		status int
	}{
		{"anonymous", nil, http.StatusUnauthorized},
		{"user", fixture.user, http.StatusForbidden},
		{"invalid session", &http.Cookie{Name: sessionCookieName, Value: "invalid"}, http.StatusUnauthorized},
	} {
		t.Run(test.name, func(t *testing.T) {
			response := displayRequest(t, fixture.router, http.MethodPut, "/api/v1/admin/display", valid, test.cookie, "https://books.example")
			if response.Code != test.status || !strings.Contains(response.Header().Get("Content-Type"), "application/problem+json") {
				t.Fatalf("authorization = %d %s, want %d", response.Code, response.Body, test.status)
			}
		})
	}
	allowed := displayRequest(t, fixture.router, http.MethodPut, "/api/v1/admin/display", valid, fixture.admin, "")
	if allowed.Code != http.StatusOK {
		t.Fatalf("originless admin write = %d %s, want 200", allowed.Code, allowed.Body)
	}
	crossOrigin := displayRequest(t, fixture.router, http.MethodPut, "/api/v1/admin/display", valid, fixture.admin, "https://evil.example")
	if crossOrigin.Code != http.StatusForbidden {
		t.Fatalf("cross-origin admin write = %d %s, want 403", crossOrigin.Code, crossOrigin.Body)
	}
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		response := displayRequest(t, fixture.router, method, "/api/v1/admin/display", valid, fixture.user, "https://books.example")
		if response.Code != http.StatusForbidden {
			t.Fatalf("user %s = %d %s", method, response.Code, response.Body)
		}
	}
}

func TestDisplayAdminWriteValidation(t *testing.T) {
	fixture := newDisplayHTTPFixture(t)
	for _, test := range []struct {
		name   string
		body   any
		status int
		detail string
	}{
		{
			"unsupported timezone",
			func() display.Settings {
				settings := display.DefaultSettings
				settings.TimeZone = "Mars/Base"
				return settings
			}(),
			http.StatusBadRequest,
			"time_zone",
		},
		{
			"time token in date",
			func() display.Settings {
				settings := display.DefaultSettings
				settings.DateFormat = display.Format{Kind: "custom", Pattern: "h:mm"}
				return settings
			}(),
			http.StatusBadRequest,
			"date_format",
		},
		{
			"unknown field",
			map[string]any{"version": 1, "time_zone": "UTC", "format_locale": "auto", "unknown": true},
			http.StatusBadRequest,
			"JSON",
		},
		{
			"unsupported locale",
			func() display.Settings {
				settings := display.DefaultSettings
				settings.FormatLocale = "fr-FR"
				return settings
			}(),
			http.StatusBadRequest,
			"format_locale",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			response := displayRequest(t, fixture.router, http.MethodPut, "/api/v1/admin/display", test.body, fixture.admin, "https://books.example")
			if response.Code != test.status || !strings.Contains(response.Body.String(), test.detail) {
				t.Fatalf("response = %d %s", response.Code, response.Body)
			}
		})
	}
}

func TestDisplayRejectsOversizedBody(t *testing.T) {
	fixture := newDisplayHTTPFixture(t)
	body := `{"version":1,"time_zone":"UTC","format_locale":"auto","date_format":{"kind":"custom","pattern":"` +
		strings.Repeat("y", maxDisplayJSONBytes) + `"}}`
	request := httptest.NewRequest(http.MethodPut, "/api/v1/admin/display", strings.NewReader(body))
	request.AddCookie(fixture.admin)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", "https://books.example")
	response := httptest.NewRecorder()
	fixture.router.ServeHTTP(response, request)
	if response.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized body = %d %s", response.Code, response.Body)
	}
}
