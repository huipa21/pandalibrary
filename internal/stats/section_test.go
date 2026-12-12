package stats

import (
	"context"
	"errors"
	"testing"
	"time"
)

func recentInstant(t *testing.T, date string, hour int, zone string) int64 {
	t.Helper()
	location, err := time.LoadLocation(zone)
	if err != nil {
		t.Fatal(err)
	}
	day, err := time.Parse(time.DateOnly, date)
	if err != nil {
		t.Fatal(err)
	}
	return localMidnight(day, location).Add(time.Duration(hour) * time.Hour).UnixMilli()
}

func TestReadingSectionValidation(t *testing.T) {
	f := newStatsFixture(t)
	for _, test := range []struct {
		name        string
		viewer      Viewer
		year, month int
		zone        string
	}{
		{name: "invalid viewer", year: 2026, month: 2, zone: "UTC"},
		{name: "zero year", viewer: Viewer{UserID: 2}, zone: "UTC"},
		{name: "year too large", viewer: Viewer{UserID: 2}, year: 9999, month: 2, zone: "UTC"},
		{name: "negative month", viewer: Viewer{UserID: 2}, year: 2026, month: -1, zone: "UTC"},
		{name: "month too large", viewer: Viewer{UserID: 2}, year: 2026, month: 13, zone: "UTC"},
		{name: "unknown zone", viewer: Viewer{UserID: 2}, year: 2026, month: 2, zone: "Unknown/Zone"},
		{name: "padded zone", viewer: Viewer{UserID: 2}, year: 2026, month: 2, zone: " UTC"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := f.service.ReadingSection(context.Background(), test.viewer, test.year, test.month, test.zone)
			if !errors.Is(err, ErrInvalid) {
				t.Fatalf("ReadingSection(%+v, %d, %d, %q) error = %v, want invalid",
					test.viewer, test.year, test.month, test.zone, err)
			}
		})
	}
}

func TestReadingSectionCalendarSpanBounds(t *testing.T) {
	f := newStatsFixture(t)
	for _, test := range []struct {
		year, month int
		from        string
		to          string
		days        int
	}{
		{2026, 2, "2026-02-01", "2026-02-28", 28},
		{2024, 2, "2024-02-01", "2024-02-29", 29},
		{2026, 1, "2026-01-01", "2026-01-31", 31},
		{2026, 0, "2026-01-01", "2026-12-31", 365},
		{2024, 0, "2024-01-01", "2024-12-31", 366},
	} {
		got, err := f.service.ReadingSection(context.Background(), Viewer{UserID: 1}, test.year, test.month, "Asia/Shanghai")
		if err != nil {
			t.Fatalf("%d-%d: %v", test.year, test.month, err)
		}
		if got.Year != test.year || got.Month != test.month ||
			got.From != test.from || got.To != test.to || got.Timezone != "Asia/Shanghai" {
			t.Fatalf("%d-%d bounds = %+v", test.year, test.month, got)
		}
		if len(got.Daily) != test.days || got.Daily[0].Date != test.from ||
			got.Daily[len(got.Daily)-1].Date != test.to {
			t.Fatalf("%d-%d daily = %d entries from %s to %s", test.year, test.month,
				len(got.Daily), got.Daily[0].Date, got.Daily[len(got.Daily)-1].Date)
		}
	}
}

func TestReadingSectionSummaryPeriodAndPreviousTotals(t *testing.T) {
	f := newStatsFixture(t)
	f.session(t, 2, 101, recentInstant(t, "2026-02-05", 10, "Asia/Shanghai"), 3600)
	f.session(t, 2, 101, recentInstant(t, "2026-02-05", 11, "Asia/Shanghai"), 0)
	f.session(t, 2, 104, recentInstant(t, "2026-02-04", 9, "Asia/Shanghai"), 1800)
	// The previous period is the whole calendar month of January, not 29 equal days.
	f.session(t, 2, 104, recentInstant(t, "2026-01-31", 9, "Asia/Shanghai"), 1800)
	f.session(t, 2, 104, recentInstant(t, "2026-01-01", 9, "Asia/Shanghai"), 0)
	// Sessions outside both months contribute nothing.
	f.session(t, 2, 104, recentInstant(t, "2025-12-31", 9, "Asia/Shanghai"), 999)
	f.session(t, 2, 104, recentInstant(t, "2026-03-01", 9, "Asia/Shanghai"), 999)
	// Invisible sessions must not enter either period.
	f.session(t, 3, 101, recentInstant(t, "2026-02-05", 10, "Asia/Shanghai"), 999)
	f.session(t, 2, 102, recentInstant(t, "2026-02-05", 10, "Asia/Shanghai"), 999)
	f.session(t, 2, 103, recentInstant(t, "2026-02-05", 10, "Asia/Shanghai"), 999)

	got, err := f.service.ReadingSection(context.Background(), Viewer{UserID: 2}, 2026, 2, "Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	if got.Year != 2026 || got.Month != 2 || got.From != "2026-02-01" ||
		got.To != "2026-02-28" || got.Timezone != "Asia/Shanghai" {
		t.Fatalf("bounds = %+v", got)
	}
	if got.Summary.ActiveSeconds != 6399 || got.Summary.SessionCount != 4 ||
		got.Summary.Books != 3 || got.Summary.ActiveDays != 2 || got.Summary.AvgActiveDaySeconds != 3199 {
		t.Fatalf("summary = %+v", got.Summary)
	}
	if got.Summary.Previous.ActiveSeconds != 1800 || got.Summary.Previous.SessionCount != 2 ||
		got.Summary.Previous.Books != 1 || got.Summary.Previous.ActiveDays != 2 {
		t.Fatalf("previous = %+v", got.Summary.Previous)
	}
	if len(got.Books) != 3 || got.Books[0].BookID != 101 || got.Books[1].BookID != 103 || got.Books[2].BookID != 104 ||
		got.Books[0].LastRead != "2026-02-05" || got.Books[0].ActiveSeconds != 3600 ||
		got.Books[1].ActiveSeconds != 999 || got.Books[2].ActiveSeconds != 1800 ||
		got.Books[0].SessionCount != 2 || got.Books[0].ActiveDays != 1 ||
		got.Books[0].PreviousActiveSeconds != 0 || got.Books[2].PreviousActiveSeconds != 1800 {
		t.Fatalf("books = %+v", got.Books)
	}

	empty, err := f.service.ReadingSection(context.Background(), Viewer{UserID: 1}, 2026, 2, "UTC")
	if err != nil {
		t.Fatal(err)
	}
	if len(empty.Books) != 0 || empty.Books == nil ||
		len(empty.Daily) != 28 || empty.Daily[0].Date != "2026-02-01" || empty.Daily[0].Books == nil {
		t.Fatalf("empty = %+v", empty)
	}
}

func TestReadingSectionYearOneWithoutPreviousPeriod(t *testing.T) {
	f := newStatsFixture(t)
	for _, month := range []int{0, 1} {
		got, err := f.service.ReadingSection(context.Background(), Viewer{UserID: 1}, 1, month, "UTC")
		if err != nil {
			t.Fatalf("1-%d: %v", month, err)
		}
		if got.Year != 1 || got.Month != month {
			t.Fatalf("1-%d period = %+v", month, got)
		}
		if got.Summary.Previous != (RecentTotals{}) {
			t.Fatalf("1-%d previous = %+v, want zero", month, got.Summary.Previous)
		}
		if len(got.Weekdays) != 7 || len(got.Hours) != 24 {
			t.Fatalf("1-%d weekdays %d hours %d", month, len(got.Weekdays), len(got.Hours))
		}
	}
}

func TestReadingSectionBookFieldsOrderAndVisibility(t *testing.T) {
	f := newStatsFixture(t)
	early := recentInstant(t, "2026-02-04", 8, "UTC")
	late := recentInstant(t, "2026-02-05", 9, "UTC")
	book104 := recentInstant(t, "2026-02-05", 10, "UTC")
	f.exec(t, `INSERT INTO user_books (user_id, book_id, status, started_at, updated_at, rev)
		VALUES (2, 101, 'reading', ?, 1, 1)`, early)
	f.exec(t, `INSERT INTO reading_progress (user_id, book_id, source, percentage, updated_at, rev)
		VALUES (2, 101, 'web', 0.61, ?, 1)`, late)
	f.session(t, 2, 101, early, 60)
	f.session(t, 2, 101, late, 120)
	f.session(t, 2, 104, book104, 30)
	f.session(t, 3, 101, late, 999)

	got, err := f.service.ReadingSection(context.Background(), Viewer{UserID: 2}, 2026, 2, "UTC")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Books) != 2 || got.Books[0].BookID != 104 || got.Books[1].BookID != 101 {
		t.Fatalf("order = %+v", got.Books)
	}
	book := got.Books[1]
	if book.Title != "Visible" || book.LastRead != "2026-02-05" || book.LastSessionAt != late ||
		book.ActiveSeconds != 180 || book.SessionCount != 2 || book.ActiveDays != 2 ||
		book.CoverURL != nil {
		t.Fatalf("book = %+v", book)
	}
	second := got.Books[0]
	if second.ActiveSeconds != 30 || second.SessionCount != 1 || second.ActiveDays != 1 {
		t.Fatalf("second = %+v", second)
	}
}

func TestReadingSectionLocalMidnightAttribution(t *testing.T) {
	f := newStatsFixture(t)
	span, err := resolveReadingSpan(2026, 3, "America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	cal, err := parseCalendarSpan(span.from, span.to, "America/New_York", maxDays)
	if err != nil {
		t.Fatal(err)
	}
	f.session(t, 2, 101, cal.days[0].Start, 30)
	f.session(t, 2, 101, cal.days[0].Start-8*86400000, 999)
	got, err := f.service.ReadingSection(context.Background(), Viewer{UserID: 2}, 2026, 3, "America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	if got.Summary.ActiveSeconds != 30 || got.Summary.SessionCount != 1 ||
		got.Summary.ActiveDays != 1 || len(got.Books) != 1 || got.Books[0].ActiveSeconds != 30 ||
		got.Daily[0].ActiveSeconds != 30 || got.Daily[0].Date != "2026-03-01" {
		t.Fatalf("midnight attribution = %+v", got)
	}
}

func TestReadingSectionBookCap(t *testing.T) {
	f := newStatsFixture(t)
	at := recentInstant(t, "2026-02-10", 12, "UTC")
	f.exec(t, `WITH RECURSIVE n(value) AS (SELECT 1000 UNION ALL SELECT value + 1 FROM n WHERE value < 2001)
		INSERT INTO books (id, library_id, title, sort_title, created_at, updated_at)
		SELECT value, 10, 'Book ' || value, 'book ' || value, 1, 1 FROM n`)
	f.exec(t, `WITH RECURSIVE n(value) AS (SELECT 1000 UNION ALL SELECT value + 1 FROM n WHERE value < 2001)
		INSERT INTO reading_sessions (id, user_id, book_id, source, started_at, ended_at, active_seconds, created_at)
		SELECT printf('00000000-0000-7000-8000-%012d', value), 2, value, 'web', ?, ?, 1, ? FROM n`, at, at+1000, at)
	if _, err := f.service.ReadingSection(context.Background(), Viewer{UserID: 2}, 2026, 2, "UTC"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("cap error = %v, want invalid", err)
	}
}

func TestReadingSectionDailyCompletenessOrderAndInvariant(t *testing.T) {
	f := newStatsFixture(t)
	f.session(t, 2, 104, recentInstant(t, "2026-02-28", 10, "UTC"), 30)
	f.session(t, 2, 101, recentInstant(t, "2026-02-28", 11, "UTC"), 60)
	f.session(t, 2, 101, recentInstant(t, "2026-02-27", 9, "UTC"), 0)
	got, err := f.service.ReadingSection(context.Background(), Viewer{UserID: 2}, 2026, 2, "UTC")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Daily) != 28 || got.Daily[0].Date != "2026-02-01" || got.Daily[27].Date != "2026-02-28" {
		t.Fatalf("daily bounds = %+v", got.Daily)
	}
	known := make(map[int64]bool, len(got.Books))
	for _, book := range got.Books {
		known[book.BookID] = true
	}
	total := int64(0)
	for _, day := range got.Daily {
		if day.Books == nil {
			t.Fatalf("nil books for %s", day.Date)
		}
		sum := int64(0)
		for _, book := range day.Books {
			if !known[book.BookID] {
				t.Fatalf("daily book %d missing from books[]", book.BookID)
			}
			sum += book.ActiveSeconds
		}
		if sum != day.ActiveSeconds {
			t.Fatalf("%s books sum %d != day total %d", day.Date, sum, day.ActiveSeconds)
		}
		total += day.ActiveSeconds
	}
	if total != got.Summary.ActiveSeconds {
		t.Fatalf("daily total %d != summary %d", total, got.Summary.ActiveSeconds)
	}
	last := got.Daily[27]
	if last.ActiveSeconds != 90 || len(last.Books) != 2 ||
		last.Books[0].BookID != 101 || last.Books[0].ActiveSeconds != 60 ||
		last.Books[1].BookID != 104 || last.Books[1].ActiveSeconds != 30 {
		t.Fatalf("last day = %+v", last)
	}
	if got.Daily[26].Date != "2026-02-27" || got.Daily[26].ActiveSeconds != 0 ||
		len(got.Daily[26].Books) != 1 {
		t.Fatalf("previous day = %+v", got.Daily[26])
	}
}

func TestReadingSectionWeekdaysAndHours(t *testing.T) {
	f := newStatsFixture(t)
	// 2026-02-02 is a Monday and 2026-02-08 is a Sunday.
	f.session(t, 2, 101, recentInstant(t, "2026-02-02", 9, "UTC"), 100)
	f.session(t, 2, 101, recentInstant(t, "2026-02-02", 9, "UTC")+1800000, 50)
	f.session(t, 2, 104, recentInstant(t, "2026-02-03", 23, "UTC"), 200)
	f.session(t, 2, 101, recentInstant(t, "2026-02-08", 0, "UTC"), 300)
	// The previous month feeds the comparison totals but not the habit charts.
	f.session(t, 2, 101, recentInstant(t, "2026-01-05", 5, "UTC"), 999)

	got, err := f.service.ReadingSection(context.Background(), Viewer{UserID: 2}, 2026, 2, "UTC")
	if err != nil {
		t.Fatal(err)
	}
	wantWeekdays := [7]int64{150, 200, 0, 0, 0, 0, 300}
	if got.Weekdays != wantWeekdays {
		t.Fatalf("weekdays = %v, want %v", got.Weekdays, wantWeekdays)
	}
	wantHours := [24]int64{}
	wantHours[9], wantHours[23], wantHours[0] = 150, 200, 300
	if got.Hours != wantHours {
		t.Fatalf("hours = %v, want %v", got.Hours, wantHours)
	}
	if got.Summary.Previous.ActiveSeconds != 999 || got.Summary.ActiveSeconds != 650 {
		t.Fatalf("summary = %+v", got.Summary)
	}
}
