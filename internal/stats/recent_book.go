package stats

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"
)

//go:embed recent_book.sql
var recentBookQuery string

// ReadingRecentBook returns the comparison payload for one visible book over
// one calendar period. The period aggregates the whole unit span starting at
// anchor, including days that have not happened yet, while weekly holds the
// eight calendar weeks ending at the period end.
func (s *Service) ReadingRecentBook(ctx context.Context, viewer Viewer, bookID int64, period ReadingPeriod, timezone string) (RecentBookResponse, error) {
	if viewer.UserID < 1 || bookID < 1 {
		return RecentBookResponse{}, fmt.Errorf("%w: viewer and book_id must be valid", ErrInvalid)
	}
	span, err := resolveReadingPeriod(period, timezone)
	if err != nil {
		return RecentBookResponse{}, err
	}
	cal, err := parseCalendarSpan(span.from, span.to, timezone, maxDays)
	if err != nil {
		return RecentBookResponse{}, err
	}
	toDate, _ := time.Parse(time.DateOnly, span.to)
	weeks := recentWeekBoundaries(toDate, span.location, 8)
	weeks[len(weeks)-1].End = cal.days[len(cal.days)-1].End
	daysJSON, err := json.Marshal(cal.days)
	if err != nil {
		return RecentBookResponse{}, fmt.Errorf("encode recent book calendar: %w", err)
	}
	weeksJSON, err := json.Marshal(weeks)
	if err != nil {
		return RecentBookResponse{}, fmt.Errorf("encode recent book weeks: %w", err)
	}
	var admin int64
	if viewer.IsAdmin {
		admin = 1
	}
	hidden := hiddenFlag(viewer)
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	result := RecentBookResponse{
		Unit: string(period.Unit), Anchor: span.from, From: span.from, To: span.to, Timezone: timezone,
		Weekly: make([]RecentBookWeek, len(weeks)), Progress: []RecentBookProgress{},
	}
	var authorsJSON, weeklyJSON, progressJSON string
	var lastSession sql.NullInt64
	var latest sql.NullFloat64
	err = s.reader.QueryRowContext(ctx, recentBookQuery,
		sql.Named("user_id", viewer.UserID), sql.Named("is_admin", admin),
		sql.Named("include_hidden", hidden),
		sql.Named("book_id", bookID), sql.Named("days", string(daysJSON)), sql.Named("weeks", string(weeksJSON)),
	).Scan(&result.BookID, &result.Title, &authorsJSON, &result.CoverURL,
		&result.ActiveSeconds, &result.SessionCount, &lastSession, &latest, &weeklyJSON, &progressJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return RecentBookResponse{}, fmt.Errorf("%w: book is not visible", ErrInvalid)
	}
	if err != nil {
		return RecentBookResponse{}, fmt.Errorf("aggregate recent book stats: %w", err)
	}
	if err := json.Unmarshal([]byte(authorsJSON), &result.Authors); err != nil {
		return RecentBookResponse{}, fmt.Errorf("decode recent book authors: %w", err)
	}
	if result.Authors == nil {
		result.Authors = []string{}
	}
	if lastSession.Valid {
		result.LastSessionAt = &lastSession.Int64
		date := time.UnixMilli(lastSession.Int64).In(span.location).Format(time.DateOnly)
		result.LastRead = &date
	}
	if latest.Valid {
		result.LatestPercentage = &latest.Float64
	}
	var weekly []RecentBookWeek
	if err := json.Unmarshal([]byte(weeklyJSON), &weekly); err != nil {
		return RecentBookResponse{}, fmt.Errorf("decode recent book weeks: %w", err)
	}
	for index, week := range weeks {
		result.Weekly[index].WeekStart = week.Date
	}
	weekIndex := make(map[string]int, len(weeks))
	for index, week := range result.Weekly {
		weekIndex[week.WeekStart] = index
	}
	for _, week := range weekly {
		index, ok := weekIndex[week.WeekStart]
		if !ok {
			return RecentBookResponse{}, fmt.Errorf("invalid recent book week")
		}
		result.Weekly[index] = week
	}
	if err := json.Unmarshal([]byte(progressJSON), &result.Progress); err != nil {
		return RecentBookResponse{}, fmt.Errorf("decode recent book progress: %w", err)
	}
	if result.Progress == nil {
		result.Progress = []RecentBookProgress{}
	}
	result.ProgressPerHour = recentProgressPerHour(result.Progress, result.ActiveSeconds)
	result.EstimatedCompletionOn = estimateCompletion(result.Progress, toDate)
	return result, nil
}

func recentWeekBoundaries(to time.Time, location *time.Location, count int) []dayBoundary {
	weekday := int(to.Weekday())
	offset := (weekday + 6) % 7 // Monday = 0, Sunday = 6.
	lastStart := to.AddDate(0, 0, -offset)
	weeks := make([]dayBoundary, count)
	for index := range weeks {
		start := lastStart.AddDate(0, 0, -7*(count-1-index))
		weeks[index] = dayBoundary{
			Date:  start.Format(time.DateOnly),
			Start: localMidnight(start, location).UnixMilli(),
			End:   localMidnight(start.AddDate(0, 0, 7), location).UnixMilli(),
		}
	}
	return weeks
}

func recentProgressPerHour(progress []RecentBookProgress, activeSeconds int64) *float64 {
	if len(progress) < 2 || activeSeconds <= 0 {
		return nil
	}
	delta := progress[len(progress)-1].Percentage - progress[0].Percentage
	if delta < 0 {
		delta = 0
	}
	value := 100 * delta / (float64(activeSeconds) / 3600)
	return &value
}

func estimateCompletion(progress []RecentBookProgress, to time.Time) *string {
	if len(progress) < 5 {
		return nil
	}
	firstDate, err := time.Parse(time.DateOnly, progress[0].RecordedOn)
	if err != nil {
		return nil
	}
	lastDate, err := time.Parse(time.DateOnly, progress[len(progress)-1].RecordedOn)
	if err != nil {
		return nil
	}
	firstDay, lastDay := float64(firstDate.Unix()/86400), float64(lastDate.Unix()/86400)
	if lastDay-firstDay < 6 {
		return nil
	}
	var sumX, sumY, sumXY, sumXX float64
	for _, sample := range progress {
		date, err := time.Parse(time.DateOnly, sample.RecordedOn)
		if err != nil {
			return nil
		}
		x, y := float64(date.Unix()/86400)-firstDay, sample.Percentage
		sumX += x
		sumY += y
		sumXY += x * y
		sumXX += x * x
	}
	n := float64(len(progress))
	denominator := n*sumXX - sumX*sumX
	if denominator == 0 {
		return nil
	}
	slope := (n*sumXY - sumX*sumY) / denominator
	if !(slope > 0) || math.IsNaN(slope) || math.IsInf(slope, 0) {
		return nil
	}
	latest := progress[len(progress)-1].Percentage
	projectedDay := lastDay + (1-latest)/slope
	if math.IsNaN(projectedDay) || math.IsInf(projectedDay, 0) {
		return nil
	}
	limit := to.AddDate(3, 0, 0)
	limitDay := float64(limit.Unix() / 86400)
	if projectedDay > limitDay {
		return nil
	}
	projected := time.UnixMilli(int64(math.Round(projectedDay)) * 86400000).UTC()
	value := projected.Format(time.DateOnly)
	return &value
}
