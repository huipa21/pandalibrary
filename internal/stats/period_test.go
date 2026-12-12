package stats

import (
	"errors"
	"testing"
)

func TestResolveReadingSpanBounds(t *testing.T) {
	for _, test := range []struct {
		name                               string
		year                               int
		month                              int
		from, to, previousFrom, previousTo string
	}{
		{
			name: "whole year", year: 2026, month: 0,
			from: "2026-01-01", to: "2026-12-31",
			previousFrom: "2025-01-01", previousTo: "2025-12-31",
		},
		{
			name: "leap whole year", year: 2024, month: 0,
			from: "2024-01-01", to: "2024-12-31",
			previousFrom: "2023-01-01", previousTo: "2023-12-31",
		},
		{
			name: "february", year: 2026, month: 2,
			from: "2026-02-01", to: "2026-02-28",
			previousFrom: "2026-01-01", previousTo: "2026-01-31",
		},
		{
			name: "leap february", year: 2024, month: 2,
			from: "2024-02-01", to: "2024-02-29",
			previousFrom: "2024-01-01", previousTo: "2024-01-31",
		},
		{
			name: "month after a leap february", year: 2024, month: 3,
			from: "2024-03-01", to: "2024-03-31",
			previousFrom: "2024-02-01", previousTo: "2024-02-29",
		},
		{
			name: "january falls back to the previous december", year: 2026, month: 1,
			from: "2026-01-01", to: "2026-01-31",
			previousFrom: "2025-12-01", previousTo: "2025-12-31",
		},
		{
			name: "december", year: 2026, month: 12,
			from: "2026-12-01", to: "2026-12-31",
			previousFrom: "2026-11-01", previousTo: "2026-11-30",
		},
		{
			name: "year one whole year has no previous period", year: 1, month: 0,
			from: "0001-01-01", to: "0001-12-31",
			previousFrom: "", previousTo: "",
		},
		{
			name: "year one january has no previous period", year: 1, month: 1,
			from: "0001-01-01", to: "0001-01-31",
			previousFrom: "", previousTo: "",
		},
		{
			name: "year one february compares to january", year: 1, month: 2,
			from: "0001-02-01", to: "0001-02-28",
			previousFrom: "0001-01-01", previousTo: "0001-01-31",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			span, err := resolveReadingSpan(test.year, test.month, "Asia/Shanghai")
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

func TestResolveReadingSpanValidation(t *testing.T) {
	for _, test := range []struct {
		name        string
		year, month int
		zone        string
	}{
		{name: "zero year", year: 0, zone: "UTC"},
		{name: "negative year", year: -1, zone: "UTC"},
		{name: "year too large", year: 9999, zone: "UTC"},
		{name: "negative month", year: 2026, month: -1, zone: "UTC"},
		{name: "month too large", year: 2026, month: 13, zone: "UTC"},
		{name: "empty zone", year: 2026, month: 2, zone: ""},
		{name: "unknown zone", year: 2026, month: 2, zone: "Unknown/Zone"},
		{name: "local zone", year: 2026, month: 2, zone: "Local"},
		{name: "padded zone", year: 2026, month: 2, zone: " UTC"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := resolveReadingSpan(test.year, test.month, test.zone); !errors.Is(err, ErrInvalid) {
				t.Fatalf("error = %v, want invalid", err)
			}
		})
	}
}
