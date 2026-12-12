package stats

import (
	"fmt"
	"time"
)

// periodSpan is a reading span resolved to inclusive date bounds for the
// current and the previous calendar period.
type periodSpan struct {
	from         string
	to           string
	previousFrom string
	previousTo   string
	location     *time.Location
}

// resolveReadingSpan validates the year and month boundary and derives the
// current and previous calendar spans in the viewer timezone. Month 0 selects
// the whole year; months 1..12 select that calendar month. The previous span is
// always the preceding calendar period, so January compares to December.
// Errors wrap ErrInvalid.
func resolveReadingSpan(year int, month int, timezone string) (periodSpan, error) {
	if year < 1 || year > 9998 {
		return periodSpan{}, fmt.Errorf("%w: year must be 1..9998", ErrInvalid)
	}
	if month < 0 || month > 12 {
		return periodSpan{}, fmt.Errorf("%w: month must be 0..12", ErrInvalid)
	}
	location, err := LoadTimezone(timezone)
	if err != nil {
		return periodSpan{}, err
	}
	// UTC is used only for counting calendar labels.
	var from, to, previousFrom, previousTo time.Time
	if month == 0 {
		from = time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC)
		to = time.Date(year, time.December, 31, 0, 0, 0, 0, time.UTC)
		previousFrom = from.AddDate(-1, 0, 0)
		previousTo = to.AddDate(-1, 0, 0)
	} else {
		from = time.Date(year, time.Month(month), 1, 0, 0, 0, 0, time.UTC)
		to = from.AddDate(0, 1, -1)
		previousFrom = from.AddDate(0, -1, 0)
		previousTo = from.AddDate(0, 0, -1)
	}
	span := periodSpan{
		from:     from.Format(time.DateOnly),
		to:       to.Format(time.DateOnly),
		location: location,
	}
	// Year 1 has no earlier calendar period, so the previous bounds stay empty
	// to signal that there is no baseline to compare against.
	if previousFrom.Year() >= 1 {
		span.previousFrom = previousFrom.Format(time.DateOnly)
		span.previousTo = previousTo.Format(time.DateOnly)
	}
	return span, nil
}
