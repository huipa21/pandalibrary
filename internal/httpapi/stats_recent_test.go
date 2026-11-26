package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"pandalibrary/internal/stats"
)

func TestRecentReadingHTTPAuthenticationAndArguments(t *testing.T) {
	f := newStatsHTTPFixture(t)
	path := "/api/v1/stats/reading/recent?days=30&timezone=Asia%2FShanghai"
	if got := authRequest(t, f.router, http.MethodGet, path, nil, nil); got.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated = %d", got.Code)
	}
	response := authRequest(t, f.router, http.MethodGet, path, nil, f.cookie)
	if response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "no-store" ||
		response.Header().Get("Content-Type") != "application/json; charset=utf-8" {
		t.Fatalf("recent = %d %s", response.Code, response.Body.String())
	}
	var got stats.RecentResponse
	decoder := json.NewDecoder(response.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&got); err != nil {
		t.Fatal(err)
	}
	if got.Days != 30 || got.Timezone != "Asia/Shanghai" || got.From == "" || got.To == "" ||
		got.Books == nil {
		t.Fatalf("recent DTO = %+v", got)
	}
	for _, query := range []string{
		"", "days=30", "timezone=UTC", "days=7&timezone=UTC&extra=1",
		"days=7&days=30&timezone=UTC", "days=7&timezone=UTC&timezone=UTC",
		"days=+7&timezone=UTC", "days=07&timezone=UTC", "days=8&timezone=UTC",
		"days=0&timezone=UTC", "days=90&timezone=Local", "days=7&timezone=Unknown%2FZone",
		"days=7&timezone=UTC%20", "days=7&timezone=%ZZ", "days=7;timezone=UTC",
	} {
		response := authRequest(t, f.router, http.MethodGet, "/api/v1/stats/reading/recent?"+query, nil, f.cookie)
		if response.Code != http.StatusBadRequest {
			t.Errorf("%q = %d %s", query, response.Code, response.Body.String())
		}
	}
}

func TestRecentReadingHTTPEmptyArrays(t *testing.T) {
	f := newStatsHTTPFixture(t)
	if _, err := f.db.Writer.Exec("DELETE FROM reading_sessions"); err != nil {
		t.Fatal(err)
	}
	response := authRequest(t, f.router, http.MethodGet,
		"/api/v1/stats/reading/recent?days=7&timezone=UTC", nil, f.cookie)
	if response.Code != http.StatusOK {
		t.Fatalf("recent = %d %s", response.Code, response.Body.String())
	}
	var got map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	books, ok := got["books"].([]any)
	if !ok || len(books) != 0 {
		t.Fatalf("books = %#v, want empty array", got["books"])
	}
	summary := got["summary"].(map[string]any)
	if summary["delta_percent"] != nil {
		t.Fatalf("delta = %#v", summary["delta_percent"])
	}
}

func TestRecentBookHTTPAuthenticationAndArguments(t *testing.T) {
	f := newStatsHTTPFixture(t)
	path := "/api/v1/stats/reading/recent/book?book_id=101&days=30&timezone=UTC"
	if got := authRequest(t, f.router, http.MethodGet, path, nil, nil); got.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated = %d", got.Code)
	}
	for _, query := range []string{
		"", "book_id=101&days=30", "book_id=101&timezone=UTC", "days=30&timezone=UTC",
		"book_id=&days=30&timezone=UTC", "book_id=0&days=30&timezone=UTC",
		"book_id=-1&days=30&timezone=UTC", "book_id=%2B1&days=30&timezone=UTC",
		"book_id=01&days=30&timezone=UTC", "book_id=abc&days=30&timezone=UTC",
		"book_id=1.0&days=30&timezone=UTC", "book_id=101&days=8&timezone=UTC",
		"book_id=101&days=07&timezone=UTC", "book_id=101&days=30&timezone=Local",
		"book_id=101&days=30&timezone=UTC&extra=1", "book_id=101&book_id=102&days=30&timezone=UTC",
		"book_id=102&days=30&timezone=UTC", "book_id=103&days=30&timezone=UTC",
		"book_id=999&days=30&timezone=UTC",
	} {
		response := authRequest(t, f.router, http.MethodGet, "/api/v1/stats/reading/recent/book?"+query, nil, f.cookie)
		if response.Code != http.StatusBadRequest {
			t.Errorf("%q = %d %s", query, response.Code, response.Body.String())
		}
	}
	response := authRequest(t, f.router, http.MethodGet, path, nil, f.cookie)
	if response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("recent book = %d %s", response.Code, response.Body.String())
	}
	var got stats.RecentBookResponse
	decoder := json.NewDecoder(response.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&got); err != nil {
		t.Fatal(err)
	}
	if got.BookID != 101 || got.Title != "Visible" || got.Days != 30 || got.Timezone != "UTC" ||
		got.From == "" || got.To == "" || got.Weekly == nil || len(got.Weekly) != 8 ||
		got.Progress == nil || len(got.Progress) != 0 || got.EstimatedCompletionOn != nil {
		t.Fatalf("recent book DTO = %+v", got)
	}
}
