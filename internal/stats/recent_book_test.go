package stats

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"
)

// recentBookSpan resolves the same period span the book comparison service
// derives, so fixtures and expectations share one calendar definition.
func recentBookSpan(t *testing.T, period ReadingPeriod, zone string) (periodSpan, calendar) {
	t.Helper()
	span, err := resolveReadingPeriod(period, zone)
	if err != nil {
		t.Fatal(err)
	}
	cal, err := parseCalendarSpan(span.from, span.to, zone, maxDays)
	if err != nil {
		t.Fatal(err)
	}
	return span, cal
}

func TestReadingRecentBookVisibilityValidation(t *testing.T) {
	f := newStatsFixture(t)
	for _, test := range []struct {
		viewer Viewer
		bookID int64
		period ReadingPeriod
		zone   string
	}{
		{Viewer{}, 101, ReadingPeriod{Unit: PeriodMonth, Anchor: "2026-02-01"}, "UTC"},
		{Viewer{UserID: 2}, 0, ReadingPeriod{Unit: PeriodMonth, Anchor: "2026-02-01"}, "UTC"},
		{Viewer{UserID: 2}, 101, ReadingPeriod{Anchor: "2026-02-01"}, "UTC"},
		{Viewer{UserID: 2}, 101, ReadingPeriod{Unit: "day", Anchor: "2026-02-01"}, "UTC"},
		{Viewer{UserID: 2}, 101, ReadingPeriod{Unit: PeriodWeek, Anchor: "2026-02-03"}, "UTC"},
		{Viewer{UserID: 2}, 101, ReadingPeriod{Unit: PeriodMonth, Anchor: "2026-02-02"}, "UTC"},
		{Viewer{UserID: 2}, 101, ReadingPeriod{Unit: PeriodYear, Anchor: "2026-02-01"}, "UTC"},
		{Viewer{UserID: 2}, 101, ReadingPeriod{Unit: PeriodMonth, Anchor: "2026-2-01"}, "UTC"},
		{Viewer{UserID: 2}, 101, ReadingPeriod{Unit: PeriodMonth, Anchor: "2026-02-01"}, "Unknown/Zone"},
		{Viewer{UserID: 2}, 101, ReadingPeriod{Unit: PeriodMonth, Anchor: "2026-02-01"}, " UTC"},
		{Viewer{UserID: 2}, 102, ReadingPeriod{Unit: PeriodMonth, Anchor: "2026-02-01"}, "UTC"},
		{Viewer{UserID: 2}, 999, ReadingPeriod{Unit: PeriodMonth, Anchor: "2026-02-01"}, "UTC"},
	} {
		if _, err := f.service.ReadingRecentBook(context.Background(), test.viewer, test.bookID, test.period, test.zone); !errors.Is(err, ErrInvalid) {
			t.Fatalf("ReadingRecentBook(%+v, %d, %+v, %q) error = %v, want invalid", test.viewer, test.bookID, test.period, test.zone, err)
		}
	}
	// Book 103 lives in another public library and is readable by every signed-in user.
	if _, err := f.service.ReadingRecentBook(context.Background(), Viewer{UserID: 2}, 103,
		ReadingPeriod{Unit: PeriodMonth, Anchor: "2026-02-01"}, "UTC"); err != nil {
		t.Fatalf("cross-library book error = %v", err)
	}
	// 115 is the admin's own private personal book, hidden by the admin's row in
	// the fixture, so the admin cannot read it even though they own it.
	if _, err := f.service.ReadingRecentBook(context.Background(), Viewer{UserID: 1, IsAdmin: true}, 115,
		ReadingPeriod{Unit: PeriodMonth, Anchor: "2026-02-01"}, "UTC"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("hidden admin book error = %v, want invalid", err)
	}
}

func TestReadingRecentBookCalendarPeriodBounds(t *testing.T) {
	f := newStatsFixture(t)
	for _, test := range []struct {
		period ReadingPeriod
		from   string
		to     string
	}{
		{ReadingPeriod{Unit: PeriodWeek, Anchor: "2026-02-02"}, "2026-02-02", "2026-02-08"},
		{ReadingPeriod{Unit: PeriodMonth, Anchor: "2026-02-01"}, "2026-02-01", "2026-02-28"},
		{ReadingPeriod{Unit: PeriodMonth, Anchor: "2024-02-01"}, "2024-02-01", "2024-02-29"},
		{ReadingPeriod{Unit: PeriodYear, Anchor: "2024-01-01"}, "2024-01-01", "2024-12-31"},
	} {
		got, err := f.service.ReadingRecentBook(context.Background(), Viewer{UserID: 2}, 101, test.period, "Asia/Shanghai")
		if err != nil {
			t.Fatalf("%+v: %v", test.period, err)
		}
		if got.Unit != string(test.period.Unit) || got.Anchor != test.from ||
			got.From != test.from || got.To != test.to || got.Timezone != "Asia/Shanghai" {
			t.Fatalf("%+v bounds = %+v", test.period, got)
		}
		if len(got.Weekly) != 8 || got.Progress == nil {
			t.Fatalf("%+v series = %+v / %+v", test.period, got.Weekly, got.Progress)
		}
		// Weekly stays a Monday-aligned eight-week trend ending at the period end.
		last := ""
		for index, week := range got.Weekly {
			start, err := time.Parse(time.DateOnly, week.WeekStart)
			if err != nil {
				t.Fatal(err)
			}
			if start.Weekday() != time.Monday {
				t.Fatalf("%+v week %d start = %s, want Monday", test.period, index, week.WeekStart)
			}
			if index > 0 && week.WeekStart != addRecentDays(t, last, 7) {
				t.Fatalf("%+v week %d start = %s, want 7 days after %s", test.period, index, week.WeekStart, last)
			}
			last = week.WeekStart
			if index == 7 && (week.WeekStart > test.to || addRecentDays(t, week.WeekStart, 6) < test.to) {
				t.Fatalf("%+v last week = %s, want the week containing %s", test.period, week.WeekStart, test.to)
			}
		}
	}
}

func TestReadingRecentBookWeeklyZeroColumnsAndPeriodTotals(t *testing.T) {
	f := newStatsFixture(t)
	period := ReadingPeriod{Unit: PeriodWeek, Anchor: "2026-02-02"}
	span, cal := recentBookSpan(t, period, "UTC")
	if span.previousFrom != "2026-01-26" || span.previousTo != "2026-02-01" {
		t.Fatalf("baseline = %+v", span)
	}
	toDate, _ := time.Parse(time.DateOnly, span.to)
	location, _ := time.LoadLocation("UTC")
	weeks := recentWeekBoundaries(toDate, location, 8)
	weeks[7].End = cal.days[len(cal.days)-1].End
	f.session(t, 2, 101, weeks[0].Start, 60)
	f.session(t, 2, 101, weeks[0].Start+1000, 30)
	f.session(t, 2, 101, weeks[6].Start+1000, 500)
	f.session(t, 2, 101, weeks[7].Start+1000, 40)
	f.session(t, 2, 101, weeks[0].Start-1, 999)
	got, err := f.service.ReadingRecentBook(context.Background(), Viewer{UserID: 2}, 101, period, "UTC")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Weekly) != 8 {
		t.Fatalf("weekly = %+v", got.Weekly)
	}
	for index, week := range got.Weekly {
		if week.WeekStart != weeks[index].Date {
			t.Fatalf("week %d start = %s, want %s", index, week.WeekStart, weeks[index].Date)
		}
	}
	if got.Weekly[0].ActiveSeconds != 90 || got.Weekly[0].SessionCount != 2 ||
		got.Weekly[6].ActiveSeconds != 500 || got.Weekly[7].ActiveSeconds != 40 || got.Weekly[7].SessionCount != 1 {
		t.Fatalf("weekly totals = %+v", got.Weekly)
	}
	for index, week := range got.Weekly[1:6] {
		if week.ActiveSeconds != 0 || week.SessionCount != 0 {
			t.Fatalf("blank week %d = %+v", index+1, week)
		}
	}
	// Only the selected calendar week feeds the period totals; the eight-week
	// trend still shows the earlier activity.
	if got.Unit != "week" || got.Anchor != "2026-02-02" || got.From != "2026-02-02" ||
		got.To != "2026-02-08" || got.Timezone != "UTC" ||
		got.ActiveSeconds != 40 || got.SessionCount != 1 {
		t.Fatalf("period = %+v", got)
	}
}

func TestReadingRecentBookProgressSamplesLatestPercentageAndHistory(t *testing.T) {
	f := newStatsFixture(t)
	period := ReadingPeriod{Unit: PeriodMonth, Anchor: "2026-02-01"}
	at := recentInstant(t, "2026-02-05", 9, "America/New_York")
	old := recentInstant(t, "2025-12-20", 9, "America/New_York")
	recentSession(f, t, 2, 101, at, 1800, pct(0.20), pct(0.30), nil)
	recentSession(f, t, 2, 101, at+3600000, 1800, pct(0.30), pct(0.40), nil)
	recentSession(f, t, 2, 101, at+7200000, 60, pct(0.40), nil, nil)
	f.session(t, 2, 101, recentInstant(t, "2026-02-28", 8, "America/New_York"), 60)
	f.session(t, 2, 101, old, 30)
	f.exec(t, `INSERT INTO reading_progress (user_id, book_id, source, percentage, updated_at, rev)
		VALUES (2, 101, 'web', 0.75, ?, 1)`, old)
	got, err := f.service.ReadingRecentBook(context.Background(), Viewer{UserID: 2}, 101, period, "America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Progress) != 1 || got.Progress[0].RecordedOn != "2026-02-05" || got.Progress[0].Percentage != 0.40 {
		t.Fatalf("progress = %+v", got.Progress)
	}
	if got.ActiveSeconds != 3720 || got.SessionCount != 4 || got.LatestPercentage == nil || *got.LatestPercentage != 0.75 {
		t.Fatalf("facts = %+v", got)
	}
	if got.LastSessionAt == nil || got.LastRead == nil || *got.LastRead != "2026-02-28" {
		t.Fatalf("history = %+v", got)
	}
	if got.ProgressPerHour != nil || got.EstimatedCompletionOn != nil {
		t.Fatalf("derived = %v %v", got.ProgressPerHour, got.EstimatedCompletionOn)
	}
}

func TestReadingRecentBookDerivations(t *testing.T) {
	f := newStatsFixture(t)
	period := ReadingPeriod{Unit: PeriodMonth, Anchor: "2026-02-01"}
	span, _ := recentBookSpan(t, period, "UTC")
	startDate, err := time.Parse(time.DateOnly, span.from)
	if err != nil {
		t.Fatal(err)
	}
	samples := []float64{0.05, 0.15, 0.30, 0.50, 0.70}
	for index, percentage := range samples {
		date := startDate.AddDate(0, 0, []int{0, 1, 3, 4, 6}[index])
		active := int64(900)
		recentSession(f, t, 2, 101, localMidnight(date, time.UTC).UnixMilli(), active, pct(percentage), pct(percentage), nil)
	}
	got, err := f.service.ReadingRecentBook(context.Background(), Viewer{UserID: 2}, 101, period, "UTC")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Progress) != 5 || got.ProgressPerHour == nil ||
		math.Abs(*got.ProgressPerHour-100*(0.70-0.05)/1.25) > 1e-9 {
		t.Fatalf("progress per hour = %+v %v", got.Progress, got.ProgressPerHour)
	}
	if got.EstimatedCompletionOn == nil {
		t.Fatalf("estimate missing for %+v", got.Progress)
	}
	estimated, err := time.Parse(time.DateOnly, *got.EstimatedCompletionOn)
	if err != nil {
		t.Fatal(err)
	}
	if estimated.Before(startDate) {
		t.Fatalf("estimate = %s, want on or after %s", *got.EstimatedCompletionOn, span.from)
	}
}

func TestEstimateCompletionBoundaries(t *testing.T) {
	to := time.Date(2026, 1, 7, 0, 0, 0, 0, time.UTC)
	sample := func(days []int, percentages []float64) []RecentBookProgress {
		result := make([]RecentBookProgress, len(days))
		for index := range days {
			result[index] = RecentBookProgress{
				RecordedOn: to.AddDate(0, 0, -days[index]).Format(time.DateOnly),
				Percentage: percentages[index],
			}
		}
		return result
	}
	accepted := estimateCompletion(sample([]int{6, 5, 3, 2, 0}, []float64{0.1, 0.2, 0.3, 0.4, 0.5}), to)
	if accepted == nil {
		t.Fatal("exactly five samples over six calendar days rejected")
	}
	if parsed, err := time.Parse(time.DateOnly, *accepted); err != nil || parsed.Before(to) {
		t.Fatalf("accepted estimate = %v %v", accepted, err)
	}
	for name, test := range map[string]*string{
		"four samples": estimateCompletion(sample([]int{6, 4, 2, 0}, []float64{0.1, 0.2, 0.3, 0.4}), to),
		"five days":    estimateCompletion(sample([]int{5, 4, 3, 2, 0}, []float64{0.1, 0.2, 0.3, 0.4, 0.5}), to),
		"zero slope":   estimateCompletion(sample([]int{6, 5, 4, 3, 0}, []float64{0.2, 0.2, 0.2, 0.2, 0.2}), to),
		"negative":     estimateCompletion(sample([]int{6, 5, 4, 3, 0}, []float64{0.5, 0.4, 0.3, 0.2, 0.1}), to),
		"beyond three years": estimateCompletion(
			sample([]int{6, 5, 4, 3, 0}, []float64{0.0, 0.0001, 0.0002, 0.0003, 0.0004}), to),
	} {
		if test != nil {
			t.Fatalf("%s = %s, want nil", name, *test)
		}
	}
}

func TestRecentProgressPerHourBounds(t *testing.T) {
	if value := recentProgressPerHour([]RecentBookProgress{}, 3600); value != nil {
		t.Fatalf("empty = %v", value)
	}
	if value := recentProgressPerHour([]RecentBookProgress{{Percentage: 0.2}}, 3600); value != nil {
		t.Fatalf("single = %v", value)
	}
	if value := recentProgressPerHour([]RecentBookProgress{{Percentage: 0.2}, {Percentage: 0.3}}, 0); value != nil {
		t.Fatalf("zero duration = %v", value)
	}
	value := recentProgressPerHour([]RecentBookProgress{{Percentage: 0.3}, {Percentage: 0.1}}, 3600)
	if value == nil || *value != 0 {
		t.Fatalf("regression = %v, want clamped zero", value)
	}
}
