package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"pandalibrary/internal/stats"
)

func TestReadingSectionHTTPAuthenticationAndArguments(t *testing.T) {
	f := newStatsHTTPFixture(t)
	path := "/api/v1/stats/reading/section?year=2026&month=1&timezone=Asia%2FShanghai"
	if got := authRequest(t, f.router, http.MethodGet, path, nil, nil); got.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated = %d", got.Code)
	}
	response := authRequest(t, f.router, http.MethodGet, path, nil, f.cookie)
	if response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "no-store" ||
		response.Header().Get("Content-Type") != "application/json; charset=utf-8" {
		t.Fatalf("section = %d %s", response.Code, response.Body.String())
	}
	var got stats.SectionResponse
	decoder := json.NewDecoder(response.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&got); err != nil {
		t.Fatal(err)
	}
	if got.Year != 2026 || got.Month != 1 || got.Timezone != "Asia/Shanghai" ||
		got.From != "2026-01-01" || got.To != "2026-01-31" || len(got.Daily) != 31 ||
		len(got.Books) != 2 || got.Summary.ActiveSeconds != 120 || got.Summary.Books != 2 {
		t.Fatalf("section DTO = %+v", got)
	}
	if got.Hours[1] != 120 || got.Weekdays[5] != 120 {
		t.Fatalf("section habits = hours %v weekdays %v", got.Hours, got.Weekdays)
	}

	// A missing month means the whole year.
	response = authRequest(t, f.router, http.MethodGet,
		"/api/v1/stats/reading/section?year=2026&timezone=UTC", nil, f.cookie)
	if response.Code != http.StatusOK {
		t.Fatalf("default month = %d %s", response.Code, response.Body.String())
	}
	if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Month != 0 || got.From != "2026-01-01" || got.To != "2026-12-31" || len(got.Daily) != 365 {
		t.Fatalf("default month DTO = %+v", got)
	}

	// Year 1 January has no earlier period; the request still succeeds with an
	// empty previous summary.
	response = authRequest(t, f.router, http.MethodGet,
		"/api/v1/stats/reading/section?year=0001&month=1&timezone=UTC", nil, f.cookie)
	if response.Code != http.StatusOK {
		t.Fatalf("year 1 = %d %s", response.Code, response.Body.String())
	}
	if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Year != 1 || got.Month != 1 || got.From != "0001-01-01" || got.To != "0001-01-31" ||
		got.Summary.Previous != (stats.RecentTotals{}) {
		t.Fatalf("year 1 DTO = %+v", got)
	}

	for _, query := range []string{
		"", "year=2026", "month=1", "timezone=UTC", "year=2026&month=1",
		"year=2026&timezone=UTC&extra=1", "year=2026&month=1&timezone=UTC&unit=month",
		"year=2026&year=2025&timezone=UTC", "year=2026&month=1&month=2&timezone=UTC",
		"year=2026&month=1&timezone=UTC&timezone=UTC",
		"year=0000&timezone=UTC", "year=9999&timezone=UTC", "year=26&timezone=UTC",
		"year=+2026&timezone=UTC", "year=2026&month=13&timezone=UTC",
		"year=2026&month=-1&timezone=UTC", "year=2026&month=1.5&timezone=UTC",
		"year=2026&month=june&timezone=UTC", "year=2026&month=&timezone=UTC",
		"year=2026&month=1&timezone=Local", "year=2026&month=1&timezone=Unknown%2FZone",
		"year=2026&month=1&timezone=UTC%20", "year=2026&month=1&timezone=%ZZ",
		"year=2026;month=1&timezone=UTC",
	} {
		response := authRequest(t, f.router, http.MethodGet, "/api/v1/stats/reading/section?"+query, nil, f.cookie)
		if response.Code != http.StatusBadRequest {
			t.Errorf("%q = %d %s", query, response.Code, response.Body.String())
		}
	}
}

func TestReadingSectionHTTPEmptyArrays(t *testing.T) {
	f := newStatsHTTPFixture(t)
	if _, err := f.db.Writer.Exec("DELETE FROM reading_sessions"); err != nil {
		t.Fatal(err)
	}
	response := authRequest(t, f.router, http.MethodGet,
		"/api/v1/stats/reading/section?year=2026&month=2&timezone=UTC", nil, f.cookie)
	if response.Code != http.StatusOK {
		t.Fatalf("section = %d %s", response.Code, response.Body.String())
	}
	var got map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["year"] != float64(2026) || got["month"] != float64(2) {
		t.Fatalf("period = %#v %#v", got["year"], got["month"])
	}
	for _, removed := range []string{"unit", "anchor", "days", "rhythm", "current"} {
		if _, ok := got[removed]; ok {
			t.Fatalf("%s still present: %#v", removed, got[removed])
		}
	}
	books, ok := got["books"].([]any)
	if !ok || len(books) != 0 {
		t.Fatalf("books = %#v, want empty array", got["books"])
	}
	for field, want := range map[string]int{"weekdays": 7, "hours": 24, "daily": 28} {
		values, ok := got[field].([]any)
		if !ok || len(values) != want {
			t.Fatalf("%s = %#v, want %d entries", field, got[field], want)
		}
	}
}
