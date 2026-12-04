package stats

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"fmt"
	"time"
)

//go:embed recent.sql
var recentQuery string

// recentBookRow decodes the SQL books projection, where started_at arrives as a
// reader-local day formatted in Go.
type recentBookRow struct {
	BookID           int64    `json:"book_id"`
	Title            string   `json:"title"`
	Authors          []string `json:"authors"`
	CoverURL         *string  `json:"cover_url"`
	LastRead         string   `json:"last_read"`
	LastSessionAt    int64    `json:"last_session_at"`
	ActiveSeconds    int64    `json:"active_seconds"`
	SessionCount     int64    `json:"session_count"`
	PagesTurned      *int64   `json:"pages_turned"`
	ProgressStart    *float64 `json:"progress_start"`
	ProgressEnd      *float64 `json:"progress_end"`
	LatestPercentage *float64 `json:"latest_percentage"`
	StartedAt        *int64   `json:"started_at"`
}

func (row recentBookRow) book(location *time.Location) RecentBook {
	book := RecentBook{
		BookID: row.BookID, Title: row.Title, Authors: row.Authors, CoverURL: row.CoverURL,
		LastRead: row.LastRead, LastSessionAt: row.LastSessionAt, ActiveSeconds: row.ActiveSeconds,
		SessionCount: row.SessionCount, PagesTurned: row.PagesTurned,
		ProgressStart: row.ProgressStart, ProgressEnd: row.ProgressEnd,
		LatestPercentage: row.LatestPercentage,
	}
	if row.StartedAt != nil {
		date := time.UnixMilli(*row.StartedAt).In(location).Format(time.DateOnly)
		book.StartedAt = &date
	}
	return book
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
	var admin int64
	if viewer.IsAdmin {
		admin = 1
	}
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	result := RecentResponse{
		Unit: string(period.Unit), Anchor: span.from, From: span.from, To: span.to,
		Timezone: timezone, Books: []RecentBook{}, Daily: make([]RecentDaily, len(cal.days)),
		Current: []RecentCurrent{}, Milestones: []RecentMilestone{},
	}
	dailyIndex := make(map[string]int, len(cal.days))
	for i, day := range cal.days {
		result.Daily[i] = RecentDaily{Date: day.Date, Books: []RecentDailyBook{}}
		dailyIndex[day.Date] = i
	}
	var booksJSON, summaryJSON, previousSummaryJSON, dailyJSON, currentJSON string
	start, end := cal.days[0].Start, cal.days[len(cal.days)-1].End
	var finishedJSON, startedJSON, returnedJSON, progressJSON string
	err = s.reader.QueryRowContext(ctx, recentQuery,
		sql.Named("user_id", viewer.UserID), sql.Named("is_admin", admin),
		sql.Named("days", string(daysJSON)), sql.Named("previous_days", string(previousJSON)),
		sql.Named("start", start), sql.Named("end", end),
	).Scan(&booksJSON, &summaryJSON, &previousSummaryJSON, &dailyJSON, &currentJSON,
		&finishedJSON, &startedJSON, &returnedJSON, &progressJSON)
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
		result.Books = append(result.Books, row.book(span.location))
	}
	var daily []struct {
		Date          string `json:"date"`
		BookID        int64  `json:"book_id"`
		ActiveSeconds int64  `json:"active_seconds"`
		SessionCount  int64  `json:"session_count"`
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
		result.Daily[index].SessionCount += item.SessionCount
		result.Daily[index].Books = append(result.Daily[index].Books, RecentDailyBook{
			BookID: item.BookID, ActiveSeconds: item.ActiveSeconds,
		})
	}
	var summary RecentSummary
	if err := json.Unmarshal([]byte(currentJSON), &result.Current); err != nil {
		return RecentResponse{}, fmt.Errorf("decode recent current books: %w", err)
	}
	for index := range result.Current {
		if result.Current[index].LastSessionAt != nil {
			date := time.UnixMilli(*result.Current[index].LastSessionAt).In(span.location).Format(time.DateOnly)
			result.Current[index].LastRead = &date
		}
	}
	if err := json.Unmarshal([]byte(summaryJSON), &summary.RecentTotals); err != nil {
		return RecentResponse{}, fmt.Errorf("decode recent summary: %w", err)
	}
	if err := json.Unmarshal([]byte(previousSummaryJSON), &summary.Previous); err != nil {
		return RecentResponse{}, fmt.Errorf("decode previous recent summary: %w", err)
	}
	if summary.ActiveDays > 0 {
		summary.AvgActiveDaySeconds = summary.ActiveSeconds / summary.ActiveDays
	}
	if summary.Previous.ActiveSeconds > 0 {
		delta := 100 * float64(summary.ActiveSeconds-summary.Previous.ActiveSeconds) / float64(summary.Previous.ActiveSeconds)
		summary.DeltaPercent = &delta
	}
	result.Summary = summary
	var finished []recentFinishedEvent
	var started []recentStartedEvent
	var returned []recentReturnedEvent
	var progress []recentProgressEvent
	if err := json.Unmarshal([]byte(finishedJSON), &finished); err != nil {
		return RecentResponse{}, fmt.Errorf("decode recent finished milestones: %w", err)
	}
	if err := json.Unmarshal([]byte(startedJSON), &started); err != nil {
		return RecentResponse{}, fmt.Errorf("decode recent started milestones: %w", err)
	}
	if err := json.Unmarshal([]byte(returnedJSON), &returned); err != nil {
		return RecentResponse{}, fmt.Errorf("decode recent returned milestones: %w", err)
	}
	if err := json.Unmarshal([]byte(progressJSON), &progress); err != nil {
		return RecentResponse{}, fmt.Errorf("decode recent progress milestones: %w", err)
	}
	result.Milestones = recentMilestones(finished, started, returned, progress, span.location)
	return result, nil
}
