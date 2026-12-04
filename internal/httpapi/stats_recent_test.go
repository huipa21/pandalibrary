package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"pandalibrary/internal/stats"
)

func TestRecentReadingHTTPAuthenticationAndArguments(t *testing.T) {
	f := newStatsHTTPFixture(t)
	path := "/api/v1/stats/reading/recent?unit=month&anchor=2026-02-01&timezone=Asia%2FShanghai"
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
	if got.Unit != "month" || got.Anchor != "2026-02-01" || got.Timezone != "Asia/Shanghai" ||
		got.From != "2026-02-01" || got.To != "2026-02-28" || got.Books == nil {
		t.Fatalf("recent DTO = %+v", got)
	}
	for _, query := range []string{
		"", "unit=month", "anchor=2026-02-01", "timezone=UTC", "unit=month&anchor=2026-02-01",
		"unit=month&anchor=2026-02-01&timezone=UTC&extra=1",
		"unit=month&unit=week&anchor=2026-02-02&timezone=UTC",
		"unit=month&anchor=2026-02-01&timezone=UTC&timezone=UTC",
		"unit=&anchor=2026-02-01&timezone=UTC",
		"unit=day&anchor=2026-02-01&timezone=UTC",
		"unit=Month&anchor=2026-02-01&timezone=UTC",
		"unit=week&anchor=2026-02-03&timezone=UTC",
		"unit=month&anchor=2026-02-02&timezone=UTC",
		"unit=year&anchor=2026-02&timezone=UTC",
		"unit=year&anchor=2026-02-01&timezone=UTC",
		"unit=month&anchor=2026-2-01&timezone=UTC",
		"unit=month&anchor=2026-02-01&timezone=Local",
		"unit=month&anchor=2026-02-01&timezone=Unknown%2FZone",
		"unit=month&anchor=2026-02-01&timezone=UTC%20",
		"unit=month&anchor=2026-02-01&timezone=%ZZ",
		"unit=month;anchor=2026-02-01&timezone=UTC",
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
		"/api/v1/stats/reading/recent?unit=week&anchor=2026-02-02&timezone=UTC", nil, f.cookie)
	if response.Code != http.StatusOK {
		t.Fatalf("recent = %d %s", response.Code, response.Body.String())
	}
	var got map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["unit"] != "week" || got["anchor"] != "2026-02-02" {
		t.Fatalf("period = %#v %#v", got["unit"], got["anchor"])
	}
	for _, removed := range []string{"days", "rhythm"} {
		if _, ok := got[removed]; ok {
			t.Fatalf("%s still present: %#v", removed, got[removed])
		}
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
	path := "/api/v1/stats/reading/recent/book?book_id=101&unit=month&anchor=2026-02-01&timezone=UTC"
	if got := authRequest(t, f.router, http.MethodGet, path, nil, nil); got.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated = %d", got.Code)
	}
	for _, query := range []string{
		"", "book_id=101&unit=month&anchor=2026-02-01", "book_id=101&anchor=2026-02-01&timezone=UTC",
		"book_id=101&unit=month&timezone=UTC", "unit=month&anchor=2026-02-01&timezone=UTC",
		"book_id=&unit=month&anchor=2026-02-01&timezone=UTC", "book_id=0&unit=month&anchor=2026-02-01&timezone=UTC",
		"book_id=-1&unit=month&anchor=2026-02-01&timezone=UTC", "book_id=%2B1&unit=month&anchor=2026-02-01&timezone=UTC",
		"book_id=01&unit=month&anchor=2026-02-01&timezone=UTC", "book_id=abc&unit=month&anchor=2026-02-01&timezone=UTC",
		"book_id=1.0&unit=month&anchor=2026-02-01&timezone=UTC",
		"book_id=101&days=30&unit=month&anchor=2026-02-01&timezone=UTC",
		"book_id=101&unit=month&anchor=2026-02-01&timezone=UTC&extra=1",
		"book_id=101&book_id=102&unit=month&anchor=2026-02-01&timezone=UTC",
		"book_id=101&unit=month&anchor=2026-02-01&timezone=UTC&timezone=UTC",
		"book_id=101&unit=&anchor=2026-02-01&timezone=UTC",
		"book_id=101&unit=day&anchor=2026-02-01&timezone=UTC",
		"book_id=101&unit=week&anchor=2026-02-03&timezone=UTC",
		"book_id=101&unit=month&anchor=2026-02-02&timezone=UTC",
		"book_id=101&unit=year&anchor=2026-02&timezone=UTC",
		"book_id=101&unit=month&anchor=2026-02-01&timezone=Local",
		"book_id=101&unit=month&anchor=2026-02-01&timezone=Unknown%2FZone",
		"book_id=101&unit=month&anchor=2026-02-01&timezone=UTC%20",
		"book_id=102&unit=month&anchor=2026-02-01&timezone=UTC",
		"book_id=103&unit=month&anchor=2026-02-01&timezone=UTC",
		"book_id=999&unit=month&anchor=2026-02-01&timezone=UTC",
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
	if got.BookID != 101 || got.Title != "Visible" || got.Unit != "month" || got.Anchor != "2026-02-01" ||
		got.From != "2026-02-01" || got.To != "2026-02-28" || got.Timezone != "UTC" ||
		got.Weekly == nil || len(got.Weekly) != 8 || got.Progress == nil || len(got.Progress) != 0 ||
		got.EstimatedCompletionOn != nil {
		t.Fatalf("recent book DTO = %+v", got)
	}
	response = authRequest(t, f.router, http.MethodGet, path, nil, f.cookie)
	if response.Code != http.StatusOK {
		t.Fatalf("recent book = %d %s", response.Code, response.Body.String())
	}
	var raw map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	for _, removed := range []string{"days", "rhythm"} {
		if _, ok := raw[removed]; ok {
			t.Fatalf("%s still present: %#v", removed, raw[removed])
		}
	}
}
