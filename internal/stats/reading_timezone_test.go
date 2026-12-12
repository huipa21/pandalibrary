package stats

import (
	"context"
	"testing"
)

func TestReadingHeatmapDSTDayAttribution(t *testing.T) {
	f := newStatsFixture(t)
	for _, at := range []string{
		"2024-03-10T07:30:00Z", // 03:30 EDT on the 23-hour spring-forward day.
		"2024-11-03T05:30:00Z", // 01:30 EDT, the first pass of the repeated hour.
		"2024-11-03T06:30:00Z", // 01:30 EST, the second pass of the repeated hour.
	} {
		f.session(t, 2, 101, instant(t, at), 60)
	}
	got, err := f.service.ReadingHeatmap(context.Background(), Viewer{UserID: 2}, 2024, "America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []Day{
		{Date: "2024-03-10", ActiveSeconds: 60, SessionCount: 1},
		{Date: "2024-11-03", ActiveSeconds: 120, SessionCount: 2},
	} {
		found := false
		for _, day := range got.Daily {
			if day.Date == want.Date {
				found = true
				if day != want {
					t.Errorf("day = %+v, want %+v", day, want)
				}
			}
		}
		if !found {
			t.Errorf("missing date %s", want.Date)
		}
	}
}

func TestReadingHeatmapFirstYear(t *testing.T) {
	f := newStatsFixture(t)
	start := instant(t, "0001-01-01T00:00:00+08:00")
	f.session(t, 2, 101, start, 60)
	got, err := f.service.ReadingHeatmap(context.Background(), Viewer{UserID: 2}, 1, "Etc/GMT-8")
	if err != nil {
		t.Fatal(err)
	}
	if got.Daily[0].Date != "0001-01-01" || got.Daily[0].ActiveSeconds != 60 ||
		got.Daily[0].SessionCount != 1 || len(got.Daily) != 365 {
		t.Fatalf("first-year stats = %+v", got.Daily[0])
	}
}
