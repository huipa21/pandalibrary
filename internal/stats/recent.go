package stats

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"fmt"
)

//go:embed recent.sql
var recentQuery string

type recentBookRow struct {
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

func (row recentBookRow) book() RecentBook {
	return RecentBook{
		BookID: row.BookID, Title: row.Title, CoverURL: row.CoverURL,
		LastRead: row.LastRead, LastSessionAt: row.LastSessionAt, ActiveSeconds: row.ActiveSeconds,
		SessionCount: row.SessionCount, ActiveDays: row.ActiveDays,
		PreviousActiveSeconds: row.PreviousActiveSeconds,
	}
}

// ReadingRecent returns a local-calendar recent-reading snapshot for one
// calendar period. The period covers the whole unit span starting at anchor,
// including days that have not happened yet.
func (s *Service) ReadingRecent(ctx context.Context, viewer Viewer, period ReadingPeriod, timezone string) (RecentResponse, error) {
	if viewer.UserID < 1 {
		return RecentResponse{}, fmt.Errorf("%w: viewer must be valid", ErrInvalid)
	}
	span, err := resolveReadingPeriod(period, timezone)
	if err != nil {
		return RecentResponse{}, err
	}
	cal, err := parseCalendarSpan(span.from, span.to, timezone, maxDays)
	if err != nil {
		return RecentResponse{}, err
	}
	previous, err := parseCalendarSpan(span.previousFrom, span.previousTo, timezone, maxDays)
	if err != nil {
		return RecentResponse{}, err
	}
	daysJSON, err := json.Marshal(cal.days)
	if err != nil {
		return RecentResponse{}, fmt.Errorf("encode recent calendar: %w", err)
	}
	previousJSON, err := json.Marshal(previous.days)
	if err != nil {
		return RecentResponse{}, fmt.Errorf("encode previous recent calendar: %w", err)
	}
	hidden := hiddenFlag(viewer)
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	result := RecentResponse{
		Unit: string(period.Unit), Anchor: span.from, From: span.from, To: span.to,
		Timezone: timezone, Books: []RecentBook{}, Daily: make([]RecentDaily, len(cal.days)),
	}
	dailyIndex := make(map[string]int, len(cal.days))
	for i, day := range cal.days {
		result.Daily[i] = RecentDaily{Date: day.Date, Books: []RecentDailyBook{}}
		dailyIndex[day.Date] = i
	}
	var booksJSON, summaryJSON, previousSummaryJSON, dailyJSON string
	err = s.reader.QueryRowContext(ctx, recentQuery,
		sql.Named("user_id", viewer.UserID),
		sql.Named("include_hidden", hidden),
		sql.Named("days", string(daysJSON)), sql.Named("previous_days", string(previousJSON)),
	).Scan(&booksJSON, &summaryJSON, &previousSummaryJSON, &dailyJSON)
	if err != nil {
		return RecentResponse{}, fmt.Errorf("aggregate recent reading stats: %w", err)
	}
	var books []recentBookRow
	if err := json.Unmarshal([]byte(booksJSON), &books); err != nil {
		return RecentResponse{}, fmt.Errorf("decode recent books: %w", err)
	}
	if len(books) > maxBooks {
		return RecentResponse{}, fmt.Errorf("%w: period exceeds 1000 active books; choose a smaller range", ErrInvalid)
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
		return RecentResponse{}, fmt.Errorf("decode recent daily activity: %w", err)
	}
	for _, item := range daily {
		index, ok := dailyIndex[item.Date]
		if !ok {
			return RecentResponse{}, fmt.Errorf("invalid recent daily bucket")
		}
		result.Daily[index].ActiveSeconds += item.ActiveSeconds
		result.Daily[index].Books = append(result.Daily[index].Books, RecentDailyBook{
			BookID: item.BookID, ActiveSeconds: item.ActiveSeconds,
		})
	}
	var summary RecentSummary
	if err := json.Unmarshal([]byte(summaryJSON), &summary.RecentTotals); err != nil {
		return RecentResponse{}, fmt.Errorf("decode recent summary: %w", err)
	}
	if err := json.Unmarshal([]byte(previousSummaryJSON), &summary.Previous); err != nil {
		return RecentResponse{}, fmt.Errorf("decode previous recent summary: %w", err)
	}
	if summary.ActiveDays > 0 {
		summary.AvgActiveDaySeconds = summary.ActiveSeconds / summary.ActiveDays
	}
	result.Summary = summary
	return result, nil
}
