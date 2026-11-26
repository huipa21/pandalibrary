package stats

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

func recentToday(t *testing.T, zone string) (time.Time, string) {
	t.Helper()
	location, err := time.LoadLocation(zone)
	if err != nil {
		t.Fatal(err)
	}
	today := time.Now().In(location)
	return today, today.Format(time.DateOnly)
}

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

func addRecentDays(t *testing.T, date string, days int) string {
	t.Helper()
	parsed, err := time.Parse(time.DateOnly, date)
	if err != nil {
		t.Fatal(err)
	}
	return parsed.AddDate(0, 0, days).Format(time.DateOnly)
}

func recentSession(f *statsFixture, t *testing.T, user, book int64, start int64, active int64, startPct, endPct *float64, pages *int64) {
	t.Helper()
	f.nextID++
	f.exec(t, `INSERT INTO reading_sessions
		(id, user_id, book_id, source, started_at, ended_at, active_seconds,
		 start_percentage, end_percentage, pages_turned, created_at)
		VALUES (?, ?, ?, 'web', ?, ?, ?, ?, ?, ?, ?)`,
		fmt.Sprintf("00000000-0000-7000-8000-%012d", f.nextID),
		user, book, start, start+active*1000, active, startPct, endPct, pages, start)
}

func pct(value float64) *float64 { return &value }
func pages(value int64) *int64   { return &value }

func TestReadingRecentValidation(t *testing.T) {
	f := newStatsFixture(t)
	for _, test := range []struct {
		viewer Viewer
		days   int
		zone   string
	}{
		{Viewer{}, 7, "UTC"},
		{Viewer{UserID: 2}, 0, "UTC"},
		{Viewer{UserID: 2}, 8, "UTC"},
		{Viewer{UserID: 2}, 90, "Unknown/Zone"},
		{Viewer{UserID: 2}, 30, " UTC"},
	} {
		if _, err := f.service.ReadingRecent(context.Background(), test.viewer, test.days, test.zone); !errors.Is(err, ErrInvalid) {
			t.Fatalf("ReadingRecent(%+v, %d, %q) error = %v, want invalid", test.viewer, test.days, test.zone, err)
		}
	}
}

func TestReadingRecentSummaryPeriodAndPreviousDelta(t *testing.T) {
	f := newStatsFixture(t)
	_, to := recentToday(t, "Asia/Shanghai")
	from := addRecentDays(t, to, -29)
	previousLast := addRecentDays(t, from, -1)
	f.session(t, 2, 101, recentInstant(t, to, 10, "Asia/Shanghai"), 3600)
	f.session(t, 2, 101, recentInstant(t, to, 11, "Asia/Shanghai"), 0)
	f.session(t, 2, 104, recentInstant(t, addRecentDays(t, to, -1), 9, "Asia/Shanghai"), 1800)
	f.session(t, 2, 104, recentInstant(t, previousLast, 9, "Asia/Shanghai"), 1800)
	// Invisible sessions must not enter either period.
	f.session(t, 3, 101, recentInstant(t, to, 10, "Asia/Shanghai"), 999)
	f.session(t, 2, 102, recentInstant(t, to, 10, "Asia/Shanghai"), 999)
	f.session(t, 2, 103, recentInstant(t, to, 10, "Asia/Shanghai"), 999)

	got, err := f.service.ReadingRecent(context.Background(), Viewer{UserID: 2}, 30, "Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	if got.From != from || got.To != to || got.Timezone != "Asia/Shanghai" || got.Days != 30 {
		t.Fatalf("bounds = %+v", got)
	}
	if got.Summary.ActiveSeconds != 5400 || got.Summary.SessionCount != 3 ||
		got.Summary.Books != 2 || got.Summary.ActiveDays != 2 || got.Summary.AvgActiveDaySeconds != 2700 {
		t.Fatalf("summary = %+v", got.Summary)
	}
	if got.Summary.Previous.ActiveSeconds != 1800 || got.Summary.Previous.SessionCount != 1 ||
		got.Summary.Previous.Books != 1 || got.Summary.Previous.ActiveDays != 1 {
		t.Fatalf("previous = %+v", got.Summary.Previous)
	}
	if got.Summary.DeltaPercent == nil || *got.Summary.DeltaPercent != 200 {
		t.Fatalf("delta = %v", got.Summary.DeltaPercent)
	}
	if len(got.Books) != 2 || got.Books[0].BookID != 101 || got.Books[1].BookID != 104 ||
		got.Books[0].LastRead != to || got.Books[0].ActiveSeconds != 3600 ||
		got.Books[0].SessionCount != 2 || got.Books[1].ActiveSeconds != 1800 {
		t.Fatalf("books = %+v", got.Books)
	}

	empty, err := f.service.ReadingRecent(context.Background(), Viewer{UserID: 1}, 7, "UTC")
	if err != nil {
		t.Fatal(err)
	}
	if empty.Summary.DeltaPercent != nil || len(empty.Books) != 0 || empty.Books == nil ||
		len(empty.Daily) != 7 || empty.Daily[0].Date == "" || empty.Daily[0].Books == nil {
		t.Fatalf("empty = %+v", empty)
	}
}

func TestReadingRecentBookFieldsOrderAndVisibility(t *testing.T) {
	f := newStatsFixture(t)
	_, to := recentToday(t, "UTC")
	yesterday := addRecentDays(t, to, -1)
	early := recentInstant(t, yesterday, 8, "UTC")
	late := recentInstant(t, to, 9, "UTC")
	f.exec(t, `INSERT INTO user_books (user_id, book_id, status, started_at, updated_at, rev)
		VALUES (2, 101, 'reading', ?, 1, 1)`, early)
	f.exec(t, `INSERT INTO reading_progress (user_id, book_id, source, percentage, updated_at, rev)
		VALUES (2, 101, 'web', 0.61, ?, 1)`, late)
	recentSession(f, t, 2, 101, early, 60, pct(0.2), pct(0.35), pages(12))
	recentSession(f, t, 2, 101, late, 120, pct(0.35), pct(0.4), nil)
	recentSession(f, t, 2, 104, late, 30, nil, nil, nil)
	f.session(t, 2, 104, late+1, 0)
	f.session(t, 3, 101, late, 999)

	got, err := f.service.ReadingRecent(context.Background(), Viewer{UserID: 2}, 7, "UTC")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Books) != 2 || got.Books[0].BookID != 104 || got.Books[1].BookID != 101 {
		t.Fatalf("order = %+v", got.Books)
	}
	book := got.Books[1]
	if book.Title != "Visible" || len(book.Authors) != 2 || book.Authors[0] != "First" || book.Authors[1] != "Later" ||
		book.LastRead != to || book.LastSessionAt != late || book.ActiveSeconds != 180 ||
		book.SessionCount != 2 || book.PagesTurned == nil || *book.PagesTurned != 12 ||
		book.ProgressStart == nil || *book.ProgressStart != 0.2 ||
		book.ProgressEnd == nil || *book.ProgressEnd != 0.4 ||
		book.LatestPercentage == nil || *book.LatestPercentage != 0.61 || book.CoverURL != nil {
		t.Fatalf("book = %+v", book)
	}
	second := got.Books[0]
	if second.PagesTurned != nil || second.ProgressStart != nil || second.ProgressEnd != nil ||
		second.LatestPercentage != nil || second.SessionCount != 2 || second.ActiveSeconds != 30 {
		t.Fatalf("second = %+v", second)
	}
}

func TestReadingRecentLocalMidnightAttribution(t *testing.T) {
	f := newStatsFixture(t)
	_, to := recentToday(t, "America/New_York")
	cal, err := parseCalendarSpan(to, to, "America/New_York", 1)
	if err != nil {
		t.Fatal(err)
	}
	f.session(t, 2, 101, cal.days[0].Start, 30)
	f.session(t, 2, 101, cal.days[0].Start-8*86400000, 999)
	got, err := f.service.ReadingRecent(context.Background(), Viewer{UserID: 2}, 7, "America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	if got.Summary.ActiveSeconds != 30 || got.Summary.SessionCount != 1 ||
		got.Summary.ActiveDays != 1 || len(got.Books) != 1 || got.Books[0].ActiveSeconds != 30 {
		t.Fatalf("midnight attribution = %+v", got)
	}
}

func TestReadingRecentBookCap(t *testing.T) {
	f := newStatsFixture(t)
	_, to := recentToday(t, "UTC")
	at := recentInstant(t, to, 12, "UTC")
	f.exec(t, `WITH RECURSIVE n(value) AS (SELECT 1000 UNION ALL SELECT value + 1 FROM n WHERE value < 2001)
		INSERT INTO books (id, library_id, title, sort_title, created_at, updated_at)
		SELECT value, 10, 'Book ' || value, 'book ' || value, 1, 1 FROM n`)
	f.exec(t, `WITH RECURSIVE n(value) AS (SELECT 1000 UNION ALL SELECT value + 1 FROM n WHERE value < 2001)
		INSERT INTO reading_sessions (id, user_id, book_id, source, started_at, ended_at, active_seconds, created_at)
		SELECT printf('00000000-0000-7000-8000-%012d', value), 2, value, 'web', ?, ?, 1, ? FROM n`, at, at+1000, at)
	if _, err := f.service.ReadingRecent(context.Background(), Viewer{UserID: 2}, 7, "UTC"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("cap error = %v, want invalid", err)
	}
}

func TestReadingRecentDailyCompletenessOrderAndInvariant(t *testing.T) {
	f := newStatsFixture(t)
	_, to := recentToday(t, "UTC")
	yesterday := addRecentDays(t, to, -1)
	f.session(t, 2, 104, recentInstant(t, to, 10, "UTC"), 30)
	f.session(t, 2, 101, recentInstant(t, to, 11, "UTC"), 60)
	f.session(t, 2, 101, recentInstant(t, yesterday, 9, "UTC"), 0)
	got, err := f.service.ReadingRecent(context.Background(), Viewer{UserID: 2}, 7, "UTC")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Daily) != 7 || got.Daily[0].Date != addRecentDays(t, to, -6) || got.Daily[6].Date != to {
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
	today := got.Daily[6]
	if today.ActiveSeconds != 90 || today.SessionCount != 2 || len(today.Books) != 2 ||
		today.Books[0].BookID != 101 || today.Books[0].ActiveSeconds != 60 ||
		today.Books[1].BookID != 104 || today.Books[1].ActiveSeconds != 30 {
		t.Fatalf("today = %+v", today)
	}
	if got.Daily[5].Date != yesterday || got.Daily[5].ActiveSeconds != 0 ||
		got.Daily[5].SessionCount != 1 || len(got.Daily[5].Books) != 1 {
		t.Fatalf("yesterday = %+v", got.Daily[5])
	}
}

func TestReadingRecentCurrentUsesAllHistoryAndStatus(t *testing.T) {
	f := newStatsFixture(t)
	_, to := recentToday(t, "UTC")
	old := recentInstant(t, addRecentDays(t, to, -40), 9, "UTC")
	f.exec(t, `INSERT INTO user_books (user_id, book_id, status, updated_at, rev) VALUES
		(2, 101, 'rereading', 1, 1), (2, 104, 'reading', 1, 1), (2, 102, 'reading', 1, 1),
		(2, 103, 'reading', 1, 1), (3, 104, 'reading', 1, 1)`)
	f.session(t, 2, 101, old, 60)
	f.session(t, 2, 102, old, 60)
	f.session(t, 2, 103, old, 60)
	got, err := f.service.ReadingRecent(context.Background(), Viewer{UserID: 2}, 7, "UTC")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Current) != 2 {
		t.Fatalf("current = %+v", got.Current)
	}
	first, second := got.Current[0], got.Current[1]
	if first.BookID != 101 || first.Title != "Visible" || len(first.Authors) != 2 ||
		first.LastSessionAt == nil || *first.LastSessionAt != old ||
		first.LastRead == nil || *first.LastRead != addRecentDays(t, to, -40) {
		t.Fatalf("read book = %+v", first)
	}
	if second.BookID != 104 || second.LastRead != nil || second.LastSessionAt != nil || second.CoverURL != nil {
		t.Fatalf("never read book = %+v", second)
	}
}

func TestReadingRecentRhythm(t *testing.T) {
	f := newStatsFixture(t)
	_, to := recentToday(t, "UTC")
	from := addRecentDays(t, to, -20)
	second := to
	f.session(t, 2, 101, recentInstant(t, from, 9, "UTC"), 60)
	f.session(t, 2, 104, recentInstant(t, from, 10, "UTC"), 30)
	f.session(t, 2, 101, recentInstant(t, second, 9, "UTC"), 90)
	got, err := f.service.ReadingRecent(context.Background(), Viewer{UserID: 2}, 30, "UTC")
	if err != nil {
		t.Fatal(err)
	}
	rhythm := got.Rhythm
	if rhythm.AvgSessionSeconds != 60 || rhythm.LongestSessionSeconds != 90 ||
		rhythm.SessionsPerActiveDay == nil || *rhythm.SessionsPerActiveDay != 1.5 {
		t.Fatalf("rhythm = %+v", rhythm)
	}
	if rhythm.MostReadDay == nil || rhythm.MostReadDay.Date != from || rhythm.MostReadDay.ActiveSeconds != 90 {
		t.Fatalf("most read day = %+v", rhythm.MostReadDay)
	}
	if rhythm.FocusPercent == nil || *rhythm.FocusPercent != 150.0/180.0*100 {
		t.Fatalf("focus = %v", rhythm.FocusPercent)
	}
	if len(rhythm.Weekly) != 3 || rhythm.Weekly[0].BookID != 101 || rhythm.Weekly[0].ActiveSeconds != 60 ||
		rhythm.Weekly[1].BookID != 104 || rhythm.Weekly[1].ActiveSeconds != 30 ||
		rhythm.Weekly[0].WeekStart != rhythm.Weekly[1].WeekStart ||
		rhythm.Weekly[2].BookID != 101 || rhythm.Weekly[2].ActiveSeconds != 90 ||
		rhythm.Weekly[2].WeekStart == rhythm.Weekly[0].WeekStart {
		t.Fatalf("weekly = %+v", rhythm.Weekly)
	}
	for _, entry := range rhythm.Weekly {
		parsed, err := time.Parse(time.DateOnly, entry.WeekStart)
		if err != nil || parsed.Weekday() != time.Monday || entry.ActiveSeconds <= 0 {
			t.Fatalf("weekly entry = %+v", entry)
		}
	}

	empty, err := f.service.ReadingRecent(context.Background(), Viewer{UserID: 1}, 7, "UTC")
	if err != nil {
		t.Fatal(err)
	}
	if empty.Rhythm.MostReadDay != nil || empty.Rhythm.SessionsPerActiveDay != nil ||
		empty.Rhythm.FocusPercent != nil || empty.Rhythm.Weekly == nil || len(empty.Rhythm.Weekly) != 0 ||
		empty.Rhythm.AvgSessionSeconds != 0 || empty.Rhythm.LongestSessionSeconds != 0 {
		t.Fatalf("empty rhythm = %+v", empty.Rhythm)
	}
}
