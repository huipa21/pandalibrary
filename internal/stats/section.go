package stats

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"fmt"
	"time"
)

//go:embed section.sql
var sectionQuery string

type sectionBookRow struct {
	BookID                int64   `json:"book_id"`
	Title                 string  `json:"title"`
	CoverURL              *string `json:"cover_url"`
	LastRead              string  `json:"last_read"`
	LastSessionAt         int64   `json:"last_session_at"`
	ActiveSeconds         int64   `json:"active_seconds"`
	SessionCount          int64   `json:"session_count"`
	ActiveDays            int64   `json:"active_days"`
	PreviousActiveSeconds int64   `json:"previous_active_seconds"`
}

func (row sectionBookRow) book() RecentBook {
	return RecentBook{
		BookID: row.BookID, Title: row.Title, CoverURL: row.CoverURL,
		LastRead: row.LastRead, LastSessionAt: row.LastSessionAt, ActiveSeconds: row.ActiveSeconds,
		SessionCount: row.SessionCount, ActiveDays: row.ActiveDays,
		PreviousActiveSeconds: row.PreviousActiveSeconds,
	}
}

// ReadingSection returns a local-calendar reading snapshot for one year and
// optional month. Month 0 covers the whole year. The span covers the whole
// calendar period, including days that have not happened yet.
func (s *Service) ReadingSection(ctx context.Context, viewer Viewer, year int, month int, timezone string) (SectionResponse, error) {
	if viewer.UserID < 1 {
		return SectionResponse{}, fmt.Errorf("%w: viewer must be valid", ErrInvalid)
	}
	span, err := resolveReadingSpan(year, month, timezone)
	if err != nil {
		return SectionResponse{}, err
	}
	cal, err := parseCalendarSpan(span.from, span.to, timezone, maxDays)
	if err != nil {
		return SectionResponse{}, err
	}
	// An empty previous span means there is no earlier calendar period (year 1);
	// the previous summary is then all zeros and the comparison has no baseline.
	previousJSON := "[]"
	if span.previousFrom != "" && span.previousTo != "" {
		previous, err := parseCalendarSpan(span.previousFrom, span.previousTo, timezone, maxDays)
		if err != nil {
			return SectionResponse{}, err
		}
		encoded, err := json.Marshal(previous.days)
		if err != nil {
			return SectionResponse{}, fmt.Errorf("encode previous section calendar: %w", err)
		}
		previousJSON = string(encoded)
	}
	daysJSON, err := json.Marshal(cal.days)
	if err != nil {
		return SectionResponse{}, fmt.Errorf("encode section calendar: %w", err)
	}
	hidden := hiddenFlag(viewer)
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	zones, err := zoneIntervals(ctx, cal.days[0].Start, cal.days[len(cal.days)-1].End, cal.location)
	if err != nil {
		return SectionResponse{}, err
	}
	result := SectionResponse{
		Year: year, Month: month, From: span.from, To: span.to, Timezone: timezone,
		Books: []RecentBook{}, Daily: make([]RecentDaily, len(cal.days)),
	}
	dailyIndex := make(map[string]int, len(cal.days))
	for i, day := range cal.days {
		result.Daily[i] = RecentDaily{Date: day.Date, Books: []RecentDailyBook{}}
		dailyIndex[day.Date] = i
	}
	var booksJSON, summaryJSON, previousSummaryJSON, dailyJSON, hoursJSON string
	err = s.reader.QueryRowContext(ctx, sectionQuery,
		sql.Named("user_id", viewer.UserID),
		sql.Named("include_hidden", hidden),
		sql.Named("days", string(daysJSON)), sql.Named("previous_days", string(previousJSON)),
		sql.Named("zones", zones),
	).Scan(&booksJSON, &summaryJSON, &previousSummaryJSON, &dailyJSON, &hoursJSON)
	if err != nil {
		return SectionResponse{}, fmt.Errorf("aggregate section reading stats: %w", err)
	}
	var books []sectionBookRow
	if err := json.Unmarshal([]byte(booksJSON), &books); err != nil {
		return SectionResponse{}, fmt.Errorf("decode section books: %w", err)
	}
	if len(books) > maxBooks {
		return SectionResponse{}, fmt.Errorf("%w: period exceeds 1000 active books; choose a smaller range", ErrInvalid)
	}
	for _, row := range books {
		result.Books = append(result.Books, row.book())
	}
	var daily []struct {
		Date          string `json:"date"`
		BookID        int64  `json:"book_id"`
		ActiveSeconds int64  `json:"active_seconds"`
	}
	if err := json.Unmarshal([]byte(dailyJSON), &daily); err != nil {
		return SectionResponse{}, fmt.Errorf("decode section daily activity: %w", err)
	}
	for _, item := range daily {
		index, ok := dailyIndex[item.Date]
		if !ok {
			return SectionResponse{}, fmt.Errorf("invalid section daily bucket")
		}
		result.Daily[index].ActiveSeconds += item.ActiveSeconds
		result.Daily[index].Books = append(result.Daily[index].Books, RecentDailyBook{
			BookID: item.BookID, ActiveSeconds: item.ActiveSeconds,
		})
	}
	for _, day := range result.Daily {
		date, err := time.Parse(time.DateOnly, day.Date)
		if err != nil {
			return SectionResponse{}, fmt.Errorf("invalid section day %q", day.Date)
		}
		// Monday is index 0, matching the weekday chart.
		result.Weekdays[(int(date.Weekday())+6)%7] += day.ActiveSeconds
	}
	var hours []struct {
		Hour          int   `json:"hour"`
		ActiveSeconds int64 `json:"active_seconds"`
	}
	if err := json.Unmarshal([]byte(hoursJSON), &hours); err != nil {
		return SectionResponse{}, fmt.Errorf("decode section hour buckets: %w", err)
	}
	for _, bucket := range hours {
		if bucket.Hour < 0 || bucket.Hour > 23 {
			return SectionResponse{}, fmt.Errorf("invalid section hour bucket")
		}
		result.Hours[bucket.Hour] += bucket.ActiveSeconds
	}
	var summary RecentSummary
	if err := json.Unmarshal([]byte(summaryJSON), &summary.RecentTotals); err != nil {
		return SectionResponse{}, fmt.Errorf("decode section summary: %w", err)
	}
	if err := json.Unmarshal([]byte(previousSummaryJSON), &summary.Previous); err != nil {
		return SectionResponse{}, fmt.Errorf("decode previous section summary: %w", err)
	}
	if summary.ActiveDays > 0 {
		summary.AvgActiveDaySeconds = summary.ActiveSeconds / summary.ActiveDays
	}
	result.Summary = summary
	return result, nil
}
