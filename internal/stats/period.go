package stats

import (
	"fmt"
	"time"
)

// ReadingPeriodUnit names the calendar unit of a reading period.
type ReadingPeriodUnit string

const (
	PeriodWeek  ReadingPeriodUnit = "week"
	PeriodMonth ReadingPeriodUnit = "month"
	PeriodYear  ReadingPeriodUnit = "year"
)

// ReadingPeriod is a calendar-aligned span identified by its unit and the
// inclusive start date of that span.
type ReadingPeriod struct {
	Unit   ReadingPeriodUnit
	Anchor string
}

// periodSpan is a ReadingPeriod resolved to inclusive date bounds for the
// current and the previous calendar period.
type periodSpan struct {
	from         string
	to           string
	previousFrom string
	previousTo   string
	location     *time.Location
}

// resolveReadingPeriod validates the unit and anchor boundary and derives the
// current and previous calendar spans in the viewer timezone. Errors wrap
// ErrInvalid.
func resolveReadingPeriod(period ReadingPeriod, timezone string) (periodSpan, error) {
	location, err := LoadTimezone(timezone)
	if err != nil {
		return periodSpan{}, err
	}
	anchor, err := parsePeriodAnchor(period)
	if err != nil {
		return periodSpan{}, err
	}
	previous := previousPeriodAnchor(anchor, period.Unit)
	return periodSpan{
		from:         anchor.Format(time.DateOnly),
		to:           periodEnd(anchor, period.Unit).Format(time.DateOnly),
		previousFrom: previous.Format(time.DateOnly),
		previousTo:   periodEnd(previous, period.Unit).Format(time.DateOnly),
		location:     location,
	}, nil
}

// parsePeriodAnchor validates the unit and requires anchor to be an inclusive
// period start date for that unit.
func parsePeriodAnchor(period ReadingPeriod) (time.Time, error) {
	invalid := func(detail string) (time.Time, error) {
		return time.Time{}, fmt.Errorf("%w: %s", ErrInvalid, detail)
	}
	switch period.Unit {
	case PeriodWeek, PeriodMonth, PeriodYear:
	default:
		return invalid("unit must be week, month, or year")
	}
	anchor, err := time.Parse(time.DateOnly, period.Anchor)
	if err != nil || anchor.Year() < 1 || anchor.Format(time.DateOnly) != period.Anchor {
		return invalid("anchor must be a YYYY-MM-DD period start date")
	}
	switch period.Unit {
	case PeriodWeek:
		if anchor.Weekday() != time.Monday {
			return invalid("anchor must be a Monday for unit=week")
		}
	case PeriodMonth:
		if anchor.Day() != 1 {
			return invalid("anchor must be the first day of a month for unit=month")
		}
	case PeriodYear:
		if anchor.Month() != time.January || anchor.Day() != 1 {
			return invalid("anchor must be January 1 for unit=year")
		}
	}
	return anchor, nil
}

// periodEnd returns the inclusive last calendar day of unit's span from anchor.
func periodEnd(anchor time.Time, unit ReadingPeriodUnit) time.Time {
	switch unit {
	case PeriodWeek:
		return anchor.AddDate(0, 0, 6)
	case PeriodMonth:
		return anchor.AddDate(0, 1, -1)
	}
	return anchor.AddDate(1, 0, -1)
}

// previousPeriodAnchor aligns the baseline to the calendar period before anchor
// rather than to an equal-length window, so February compares to January.
func previousPeriodAnchor(anchor time.Time, unit ReadingPeriodUnit) time.Time {
	switch unit {
	case PeriodWeek:
		return anchor.AddDate(0, 0, -7)
	case PeriodMonth:
		return anchor.AddDate(0, -1, 0)
	}
	return anchor.AddDate(-1, 0, 0)
}
