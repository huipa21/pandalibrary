package stats

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"
)

func TestReadingRecentBookVisibilityValidation(t *testing.T) {
	f := newStatsFixture(t)
	for _, test := range []struct {
		viewer Viewer
		bookID int64
		days   int
		zone   string
	}{
		{Viewer{}, 101, 7, "UTC"},
		{Viewer{UserID: 2}, 0, 7, "UTC"},
		{Viewer{UserID: 2}, 101, 8, "UTC"},
		{Viewer{UserID: 2}, 101, 7, "Unknown/Zone"},
		{Viewer{UserID: 2}, 102, 7, "UTC"},
		{Viewer{UserID: 2}, 103, 7, "UTC"},
		{Viewer{UserID: 2}, 999, 7, "UTC"},
	} {
		if _, err := f.service.ReadingRecentBook(context.Background(), test.viewer, test.bookID, test.days, test.zone); !errors.Is(err, ErrInvalid) {
			t.Fatalf("ReadingRecentBook(%+v, %d, %d, %q) error = %v, want invalid", test.viewer, test.bookID, test.days, test.zone, err)
		}
	}
	if _, err := f.service.ReadingRecentBook(context.Background(), Viewer{UserID: 1, IsAdmin: true}, 102, 7, "UTC"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("hidden admin book error = %v, want invalid", err)
	}
}

func TestReadingRecentBookWeeklyZeroColumnsAndBounds(t *testing.T) {
	f := newStatsFixture(t)
	_, to := recentToday(t, "UTC")
	toDate, _ := time.Parse(time.DateOnly, to)
	location, _ := time.LoadLocation("UTC")
	weeks := recentWeekBoundaries(toDate, location, 8)
	cal, err := parseCalendarSpan(to, to, "UTC", 1)
	if err != nil {
		t.Fatal(err)
	}
	weeks[7].End = cal.days[0].End
	f.session(t, 2, 101, weeks[0].Start, 60)
	f.session(t, 2, 101, weeks[0].Start+1000, 30)
	f.session(t, 2, 101, weeks[7].Start+1000, 40)
	f.session(t, 2, 101, weeks[0].Start-1, 999)
	got, err := f.service.ReadingRecentBook(context.Background(), Viewer{UserID: 2}, 101, 7, "UTC")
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
		got.Weekly[7].ActiveSeconds != 40 || got.Weekly[7].SessionCount != 1 {
		t.Fatalf("weekly totals = %+v", got.Weekly)
	}
	for index, week := range got.Weekly[1:7] {
		if week.ActiveSeconds != 0 || week.SessionCount != 0 {
			t.Fatalf("blank week %d = %+v", index+1, week)
		}
	}
	if got.From != addRecentDays(t, to, -6) || got.To != to || got.Timezone != "UTC" || got.Days != 7 ||
		got.ActiveSeconds != 40 || got.SessionCount != 1 {
		t.Fatalf("period = %+v", got)
	}
}

func TestReadingRecentBookProgressSamplesLatestPercentageAndHistory(t *testing.T) {
	f := newStatsFixture(t)
	_, to := recentToday(t, "America/New_York")
	yesterday := addRecentDays(t, to, -1)
	at := recentInstant(t, yesterday, 9, "America/New_York")
	old := recentInstant(t, addRecentDays(t, to, -40), 9, "America/New_York")
	recentSession(f, t, 2, 101, at, 1800, pct(0.20), pct(0.30), nil)
	recentSession(f, t, 2, 101, at+3600000, 1800, pct(0.30), pct(0.40), nil)
	recentSession(f, t, 2, 101, at+7200000, 60, pct(0.40), nil, nil)
	f.session(t, 2, 101, recentInstant(t, to, 8, "America/New_York"), 60)
	f.session(t, 2, 101, old, 30)
	f.exec(t, `INSERT INTO reading_progress (user_id, book_id, source, percentage, updated_at, rev)
		VALUES (2, 101, 'web', 0.75, ?, 1)`, old)
	got, err := f.service.ReadingRecentBook(context.Background(), Viewer{UserID: 2}, 101, 7, "America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Progress) != 1 || got.Progress[0].RecordedOn != yesterday || got.Progress[0].Percentage != 0.40 {
		t.Fatalf("progress = %+v", got.Progress)
	}
	if got.ActiveSeconds != 3720 || got.SessionCount != 4 || got.LatestPercentage == nil || *got.LatestPercentage != 0.75 {
		t.Fatalf("facts = %+v", got)
	}
	if got.LastSessionAt == nil || got.LastRead == nil || *got.LastRead != to {
		t.Fatalf("history = %+v", got)
	}
	if got.ProgressPerHour != nil || got.EstimatedCompletionOn != nil {
		t.Fatalf("derived = %v %v", got.ProgressPerHour, got.EstimatedCompletionOn)
	}
}

func TestReadingRecentBookDerivations(t *testing.T) {
	f := newStatsFixture(t)
	_, to := recentToday(t, "UTC")
	days := 7
	startDate, _ := time.Parse(time.DateOnly, to)
	startDate = startDate.AddDate(0, 0, -(days - 1))
	samples := []float64{0.05, 0.15, 0.30, 0.50, 0.70}
	for index, percentage := range samples {
		date := startDate.AddDate(0, 0, []int{0, 1, 3, 4, 6}[index])
		active := int64(900)
		recentSession(f, t, 2, 101, localMidnight(date, time.UTC).UnixMilli(), active, pct(percentage), pct(percentage), nil)
	}
	got, err := f.service.ReadingRecentBook(context.Background(), Viewer{UserID: 2}, 101, 7, "UTC")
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
	if estimated.Before(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("estimate = %s", *got.EstimatedCompletionOn)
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
