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

type coverHTTPFixture struct {
	router http.Handler
	admin  *http.Cookie
	user   *http.Cookie
}

func newCoverHTTPFixture(t *testing.T) coverHTTPFixture {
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
		// CreateUser marks the account as pending a forced reset, so every fixture account
		// must clear the flag through the real self-service path. Otherwise the session gate
		// rejects the fixture non-admin and the authorization tests below would keep passing
		// with RequireRole removed.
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
	service, err := display.NewCoverService(databases.Writer, databases.Reader)
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	protection, err := CookieProtection(&url.URL{Scheme: "https", Host: "books.example"}, logger)
	if err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	BookCoverMount(service, authentication, logger)(router, protection)
	return coverHTTPFixture{router: router, admin: cookies["admin"], user: cookies["user"]}
}

func coverRequest(t *testing.T, handler http.Handler, method, path string, body any, cookie *http.Cookie, origin string) *httptest.ResponseRecorder {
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

func TestBookCoverPublicReadAndAdminWrite(t *testing.T) {
	fixture := newCoverHTTPFixture(t)
	public := coverRequest(t, fixture.router, http.MethodGet, "/api/v1/book-cover", nil, nil, "")
	if public.Code != http.StatusOK || public.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("public defaults = %d %q %s", public.Code, public.Header().Get("Cache-Control"), public.Body)
	}
	var defaults display.CoverDefaults
	if err := json.Unmarshal(public.Body.Bytes(), &defaults); err != nil || defaults != display.DefaultCoverDefaults {
		t.Fatalf("public defaults = %+v, %v; body = %s", defaults, err, public.Body)
	}

	want := display.DefaultCoverDefaults
	want.Phone.Spacing = 12
	want.LargeScreen = display.CoverSize{Size: 276, Spacing: 46}
	written := coverRequest(t, fixture.router, http.MethodPut, "/api/v1/admin/book-cover", want, fixture.admin, "https://books.example")
	if written.Code != http.StatusOK {
		t.Fatalf("admin write = %d %s", written.Code, written.Body)
	}
	var updated display.CoverDefaults
	if err := json.Unmarshal(written.Body.Bytes(), &updated); err != nil || updated != want {
		t.Fatalf("written = %+v, %v; body = %s", updated, err, written.Body)
	}
	read := coverRequest(t, fixture.router, http.MethodGet, "/api/v1/book-cover", nil, nil, "")
	var persisted display.CoverDefaults
	if err := json.Unmarshal(read.Body.Bytes(), &persisted); err != nil || persisted != want {
		t.Fatalf("persisted = %+v, %v; body = %s", persisted, err, read.Body)
	}
	adminRead := coverRequest(t, fixture.router, http.MethodGet, "/api/v1/admin/book-cover", nil, fixture.admin, "")
	var adminDefaults display.CoverDefaults
	if err := json.Unmarshal(adminRead.Body.Bytes(), &adminDefaults); err != nil || adminRead.Code != http.StatusOK || adminDefaults != want {
		t.Fatalf("admin read = %d %+v, %v; body = %s", adminRead.Code, adminDefaults, err, adminRead.Body)
	}
}

func TestBookCoverAdminAuthorizationAndOrigin(t *testing.T) {
	fixture := newCoverHTTPFixture(t)
	valid := display.DefaultCoverDefaults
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
			response := coverRequest(t, fixture.router, http.MethodPut, "/api/v1/admin/book-cover", valid, test.cookie, "https://books.example")
			if response.Code != test.status || !strings.Contains(response.Header().Get("Content-Type"), "application/problem+json") {
				t.Fatalf("authorization = %d %s, want %d", response.Code, response.Body, test.status)
			}
		})
	}
	crossOrigin := coverRequest(t, fixture.router, http.MethodPut, "/api/v1/admin/book-cover", valid, fixture.admin, "https://evil.example")
	if crossOrigin.Code != http.StatusForbidden {
		t.Fatalf("cross-origin admin write = %d %s", crossOrigin.Code, crossOrigin.Body)
	}
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		response := coverRequest(t, fixture.router, method, "/api/v1/admin/book-cover", valid, fixture.user, "https://books.example")
		if response.Code != http.StatusForbidden {
			t.Fatalf("user %s = %d %s", method, response.Code, response.Body)
		}
	}
}

func TestBookCoverAdminWriteValidation(t *testing.T) {
	fixture := newCoverHTTPFixture(t)
	for _, test := range []struct {
		name   string
		body   any
		status int
		detail string
	}{
		{
			"invalid phone size",
			func() display.CoverDefaults {
				settings := display.DefaultCoverDefaults
				settings.Phone.Size = 99
				return settings
			}(),
			http.StatusBadRequest,
			"phone.size",
		},
		{
			"invalid large screen spacing",
			func() display.CoverDefaults {
				settings := display.DefaultCoverDefaults
				settings.LargeScreen.Spacing = 25
				return settings
			}(),
			http.StatusBadRequest,
			"large_screen.spacing",
		},
		{
			"unknown field",
			map[string]any{"version": 1, "unknown": true},
			http.StatusBadRequest,
			"JSON",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			response := coverRequest(t, fixture.router, http.MethodPut, "/api/v1/admin/book-cover", test.body, fixture.admin, "https://books.example")
			if response.Code != test.status || !strings.Contains(response.Body.String(), test.detail) {
				t.Fatalf("response = %d %s", response.Code, response.Body)
			}
		})
	}
}

func TestBookCoverRejectsOversizedBody(t *testing.T) {
	fixture := newCoverHTTPFixture(t)
	encoded, err := json.Marshal(display.DefaultCoverDefaults)
	if err != nil {
		t.Fatal(err)
	}
	body := string(encoded) + strings.Repeat(" ", maxDisplayJSONBytes)
	request := httptest.NewRequest(http.MethodPut, "/api/v1/admin/book-cover", strings.NewReader(body))
	request.AddCookie(fixture.admin)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", "https://books.example")
	response := httptest.NewRecorder()
	fixture.router.ServeHTTP(response, request)
	if response.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized body = %d %s", response.Code, response.Body)
	}
}
