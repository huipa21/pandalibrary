package httpapi

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestDevFrontendHandlerRedirectsBrowserNavigations(t *testing.T) {
	fallback := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	handler := devFrontendHandler("5173", fallback)

	tests := []struct {
		name   string
		method string
		target string
		accept string
		status int
		want   string
	}{
		{"root", http.MethodGet, "http://192.168.1.33:8080/", "text/html", http.StatusTemporaryRedirect, "http://192.168.1.33:5173/"},
		{"route and query", http.MethodGet, "http://books.example:8080/books/42?tab=read", "text/html,application/xhtml+xml", http.StatusTemporaryRedirect, "http://books.example:5173/books/42?tab=read"},
		{"ipv6", http.MethodHead, "http://[::1]:8080/zh/", "text/html", http.StatusTemporaryRedirect, "http://[::1]:5173/zh/"},
		{"default host", http.MethodGet, "/", "text/html", http.StatusTemporaryRedirect, "http://127.0.0.1:5173/"},
		{"api is not redirected", http.MethodGet, "http://127.0.0.1:8080/api/v1/missing", "text/html", http.StatusNoContent, ""},
		{"asset is not redirected", http.MethodGet, "http://127.0.0.1:8080/_app/main.js", "*/*", http.StatusNoContent, ""},
		{"non-html request", http.MethodGet, "http://127.0.0.1:8080/", "application/json", http.StatusNoContent, ""},
		{"unsafe method", http.MethodPost, "http://127.0.0.1:8080/", "text/html", http.StatusNoContent, ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(test.method, test.target, nil)
			request.Header.Set("Accept", test.accept)
			if test.name == "default host" {
				request.Host = ""
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != test.status {
				t.Fatalf("status = %d, want %d", response.Code, test.status)
			}
			if test.want != "" && response.Header().Get("Location") != test.want {
				t.Fatalf("Location = %q, want %q", response.Header().Get("Location"), test.want)
			}
		})
	}
}

func TestDevFrontendHandlerDisabled(t *testing.T) {
	called := false
	fallback := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.WriteHeader(http.StatusNoContent)
	})
	response := httptest.NewRecorder()
	devFrontendHandler("", fallback).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/", nil))
	if !called || response.Code != http.StatusNoContent {
		t.Fatalf("fallback called = %v, status = %d", called, response.Code)
	}
}

func TestCookieProtectionTrustsExtraOrigins(t *testing.T) {
	protection, err := CookieProtection(
		&url.URL{Scheme: "https", Host: "books.example"},
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		&url.URL{Scheme: "http", Host: "192.168.1.33:5173"},
		&url.URL{Scheme: "http", Host: "127.0.0.1:5173"},
	)
	if err != nil {
		t.Fatal(err)
	}
	handler := protection(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	for _, test := range []struct {
		origin string
		status int
	}{
		{"https://books.example", http.StatusNoContent},
		{"http://127.0.0.1:5173", http.StatusNoContent},
		{"http://192.168.1.33:5173", http.StatusNoContent},
		{"https://evil.example", http.StatusForbidden},
	} {
		request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/api/v1/auth/login", nil)
		request.Header.Set("Origin", test.origin)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != test.status {
			t.Fatalf("origin %q = %d, want %d", test.origin, response.Code, test.status)
		}
	}
}
