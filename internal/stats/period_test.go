package stats

import (
	"errors"
	"testing"
)

func TestResolveReadingPeriodBounds(t *testing.T) {
	for _, test := range []struct {
		name                               string
		period                             ReadingPeriod
		from, to, previousFrom, previousTo string
	}{
		{
			name:   "week",
			period: ReadingPeriod{Unit: PeriodWeek, Anchor: "2026-02-02"},
			from:   "2026-02-02", to: "2026-02-08",
			previousFrom: "2026-01-26", previousTo: "2026-02-01",
		},
		{
			name:   "week across a month boundary",
			period: ReadingPeriod{Unit: PeriodWeek, Anchor: "2026-03-02"},
			from:   "2026-03-02", to: "2026-03-08",
			previousFrom: "2026-02-23", previousTo: "2026-03-01",
		},
		{
			name:   "month",
			period: ReadingPeriod{Unit: PeriodMonth, Anchor: "2026-02-01"},
			from:   "2026-02-01", to: "2026-02-28",
			previousFrom: "2026-01-01", previousTo: "2026-01-31",
		},
		{
			name:   "month after a leap February",
			period: ReadingPeriod{Unit: PeriodMonth, Anchor: "2024-03-01"},
			from:   "2024-03-01", to: "2024-03-31",
			previousFrom: "2024-02-01", previousTo: "2024-02-29",
		},
		{
			name:   "leap february",
			period: ReadingPeriod{Unit: PeriodMonth, Anchor: "2024-02-01"},
			from:   "2024-02-01", to: "2024-02-29",
			previousFrom: "2024-01-01", previousTo: "2024-01-31",
		},
		{
			name:   "year",
			period: ReadingPeriod{Unit: PeriodYear, Anchor: "2026-01-01"},
			from:   "2026-01-01", to: "2026-12-31",
			previousFrom: "2025-01-01", previousTo: "2025-12-31",
		},
		{
			name:   "leap year",
			period: ReadingPeriod{Unit: PeriodYear, Anchor: "2024-01-01"},
			from:   "2024-01-01", to: "2024-12-31",
			previousFrom: "2023-01-01", previousTo: "2023-12-31",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			span, err := resolveReadingPeriod(test.period, "Asia/Shanghai")
			if err != nil {
				t.Fatal(err)
			}
			if span.from != test.from || span.to != test.to {
				t.Fatalf("bounds = %s..%s, want %s..%s", span.from, span.to, test.from, test.to)
			}
			if span.previousFrom != test.previousFrom || span.previousTo != test.previousTo {
				t.Fatalf("previous = %s..%s, want %s..%s",
					span.previousFrom, span.previousTo, test.previousFrom, test.previousTo)
			}
			if span.location == nil {
				t.Fatal("location not resolved")
			}
		})
	}
}

func TestResolveReadingPeriodValidation(t *testing.T) {
	for _, test := range []struct {
		name   string
		period ReadingPeriod
		zone   string
	}{
		{"empty unit", ReadingPeriod{Anchor: "2026-01-01"}, "UTC"},
		{"unknown unit", ReadingPeriod{Unit: "day", Anchor: "2026-01-01"}, "UTC"},
		{"uppercase unit", ReadingPeriod{Unit: "Month", Anchor: "2026-01-01"}, "UTC"},
		{"empty anchor", ReadingPeriod{Unit: PeriodMonth}, "UTC"},
		{"padded anchor", ReadingPeriod{Unit: PeriodMonth, Anchor: "2026-1-01"}, "UTC"},
		{"missing day", ReadingPeriod{Unit: PeriodMonth, Anchor: "2026-02"}, "UTC"},
		{"timestamp anchor", ReadingPeriod{Unit: PeriodMonth, Anchor: "2026-02-01T00:00:00Z"}, "UTC"},
		{"impossible date", ReadingPeriod{Unit: PeriodMonth, Anchor: "2026-02-30"}, "UTC"},
		{"non-leap february 29", ReadingPeriod{Unit: PeriodMonth, Anchor: "2026-02-29"}, "UTC"},
		{"zero year", ReadingPeriod{Unit: PeriodYear, Anchor: "0000-01-01"}, "UTC"},
		{"week on a sunday", ReadingPeriod{Unit: PeriodWeek, Anchor: "2026-02-01"}, "UTC"},
		{"week on a tuesday", ReadingPeriod{Unit: PeriodWeek, Anchor: "2026-02-03"}, "UTC"},
		{"month on the second day", ReadingPeriod{Unit: PeriodMonth, Anchor: "2026-02-02"}, "UTC"},
		{"month on the last day", ReadingPeriod{Unit: PeriodMonth, Anchor: "2026-01-31"}, "UTC"},
		{"year on february", ReadingPeriod{Unit: PeriodYear, Anchor: "2026-02-01"}, "UTC"},
		{"year on january second", ReadingPeriod{Unit: PeriodYear, Anchor: "2026-01-02"}, "UTC"},
		{"unknown zone", ReadingPeriod{Unit: PeriodMonth, Anchor: "2026-02-01"}, "Unknown/Zone"},
		{"local zone", ReadingPeriod{Unit: PeriodMonth, Anchor: "2026-02-01"}, "Local"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := resolveReadingPeriod(test.period, test.zone); !errors.Is(err, ErrInvalid) {
				t.Fatalf("error = %v, want invalid", err)
			}
		})
	}
}
