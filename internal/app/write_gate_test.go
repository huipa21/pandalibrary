package app

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func gateHandler(t *testing.T, gate *sync.RWMutex, creating *atomic.Bool, readOnly func() (bool, string)) http.Handler {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	return writeGate(ok, gate, creating.Load, readOnly, logger)
}

func TestWriteGateBlocksMutationsButNotReads(t *testing.T) {
	gate := &sync.RWMutex{}
	var creating atomic.Bool
	creating.Store(true)
	handler := gateHandler(t, gate, &creating, nil)

	for _, test := range []struct {
		method string
		path   string
		status int
	}{
		{http.MethodGet, "/api/v1/books", http.StatusOK},
		{http.MethodHead, "/api/v1/books", http.StatusOK},
		{http.MethodPost, "/api/v1/shelves/1/books/remove", http.StatusServiceUnavailable},
		{http.MethodDelete, "/api/v1/books/1", http.StatusServiceUnavailable},
		{http.MethodPost, "/healthz", http.StatusOK},
		{http.MethodPost, "/api/v1/version", http.StatusOK},
		{http.MethodPost, "/api/v1/auth/login", http.StatusOK},
		{http.MethodPost, "/api/v1/admin/backups", http.StatusOK},
		{http.MethodGet, "/api/v1/admin/backups/media/abc", http.StatusOK},
	} {
		request := httptest.NewRequest(test.method, test.path, nil)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != test.status {
			t.Fatalf("%s %s = %d, want %d", test.method, test.path, response.Code, test.status)
		}
		if test.status == http.StatusServiceUnavailable {
			if response.Header().Get("Retry-After") != "3" {
				t.Fatalf("%s %s is missing Retry-After", test.method, test.path)
			}
			if !strings.Contains(response.Body.String(), `"maintenance":true`) {
				t.Fatalf("%s %s body = %s", test.method, test.path, response.Body.String())
			}
		}
	}
}

func TestWriteGateClosesMutationsDuringSiteMaintenance(t *testing.T) {
	gate := &sync.RWMutex{}
	var creating atomic.Bool
	var enabled atomic.Bool
	enabled.Store(true)
	reason := "restore"
	handler := gateHandler(t, gate, &creating, func() (bool, string) { return enabled.Load(), reason })

	for _, test := range []struct {
		method string
		path   string
		status int
	}{
		{http.MethodPost, "/api/v1/shelves", http.StatusServiceUnavailable},
		{http.MethodDelete, "/api/v1/books/1", http.StatusServiceUnavailable},
		{http.MethodGet, "/api/v1/books", http.StatusOK},
		{http.MethodGet, "/api/v1/site", http.StatusOK},
		{http.MethodPost, "/api/v1/admin/site/maintenance", http.StatusOK},
		{http.MethodPost, "/api/v1/admin/backups/apply", http.StatusOK},
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(test.method, test.path, nil))
		if response.Code != test.status {
			t.Fatalf("%s %s = %d, want %d", test.method, test.path, response.Code, test.status)
		}
		if test.status != http.StatusServiceUnavailable {
			continue
		}
		if response.Header().Get("Retry-After") != "3" {
			t.Fatalf("%s %s is missing Retry-After", test.method, test.path)
		}
		body := response.Body.String()
		if !strings.Contains(body, `"maintenance":true`) || !strings.Contains(body, `"reason":"restore"`) {
			t.Fatalf("%s %s body = %s", test.method, test.path, body)
		}
	}

	reason = ""
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/shelves", nil))
	body := response.Body.String()
	if response.Code != http.StatusServiceUnavailable || strings.Contains(body, `"reason"`) {
		t.Fatalf("empty reason response = %d %s", response.Code, body)
	}

	enabled.Store(false)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/shelves", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("mutation after maintenance = %d", response.Code)
	}
}

func TestWriteGateHoldsTheSnapshotsExclusiveSide(t *testing.T) {
	gate := &sync.RWMutex{}
	var creating atomic.Bool
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		once.Do(func() { close(entered) })
		<-release
		w.WriteHeader(http.StatusOK)
	})
	handler := writeGate(next, gate, creating.Load, nil, logger)

	done := make(chan struct{})
	go func() {
		defer close(done)
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/v1/shelves", nil))
	}()
	<-entered
	if gate.TryLock() {
		gate.Unlock()
		t.Fatal("mutation did not hold the snapshot gate")
	}
	// While a mutation holds the read side, a create reports busy instead of hanging.
	creating.Store(true)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/shelves", nil))
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("mutation during create = %d", response.Code)
	}
	close(release)
	<-done
	creating.Store(false)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/healthz", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("health = %d", response.Code)
	}
}
