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

var recentDayPresets = map[int]bool{7: true, 30: true, 90: true}

// ReadingRecent returns a local-calendar recent-reading snapshot. The current
// period ends on today's date in the requested timezone.
func (s *Service) ReadingRecent(ctx context.Context, viewer Viewer, days int, timezone string) (RecentResponse, error) {
	if viewer.UserID < 1 || !recentDayPresets[days] {
		return RecentResponse{}, fmt.Errorf("%w: viewer must be valid and days must be 7, 30, or 90", ErrInvalid)
	}
	location, err := LoadTimezone(timezone)
	if err != nil {
		return RecentResponse{}, err
	}
	to := time.Now().In(location).Format(time.DateOnly)
	toDate, _ := time.Parse(time.DateOnly, to)
	from := toDate.AddDate(0, 0, -(days - 1)).Format(time.DateOnly)
	previousTo := toDate.AddDate(0, 0, -days).Format(time.DateOnly)
	previousFrom := toDate.AddDate(0, 0, -(2*days - 1)).Format(time.DateOnly)
	cal, err := parseCalendarSpan(from, to, timezone, days)
	if err != nil {
		return RecentResponse{}, err
	}
	previous, err := parseCalendarSpan(previousFrom, previousTo, timezone, days)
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
		From: from, To: to, Timezone: timezone, Days: days,
		Books: []RecentBook{}, Daily: make([]RecentDaily, len(cal.days)), Current: []RecentCurrent{},
		Rhythm: RecentRhythm{Weekly: []RecentWeek{}}, Milestones: []RecentMilestone{},
	}
	dailyIndex := make(map[string]int, len(cal.days))
	for i, day := range cal.days {
		result.Daily[i] = RecentDaily{Date: day.Date, Books: []RecentDailyBook{}}
		dailyIndex[day.Date] = i
	}
	var booksJSON, summaryJSON, previousSummaryJSON, dailyJSON, currentJSON, rhythmJSON string
	start, end := cal.days[0].Start, cal.days[len(cal.days)-1].End
	var finishedJSON, startedJSON, returnedJSON, progressJSON string
	err = s.reader.QueryRowContext(ctx, recentQuery,
		sql.Named("user_id", viewer.UserID), sql.Named("is_admin", admin),
		sql.Named("days", string(daysJSON)), sql.Named("previous_days", string(previousJSON)),
		sql.Named("start", start), sql.Named("end", end),
	).Scan(&booksJSON, &summaryJSON, &previousSummaryJSON, &dailyJSON, &currentJSON,
		&finishedJSON, &startedJSON, &returnedJSON, &progressJSON, &rhythmJSON)
	if err != nil {
		return RecentResponse{}, fmt.Errorf("aggregate recent reading stats: %w", err)
	}
	if err := json.Unmarshal([]byte(booksJSON), &result.Books); err != nil {
		return RecentResponse{}, fmt.Errorf("decode recent books: %w", err)
	}
	if len(result.Books) > maxBooks {
		return RecentResponse{}, fmt.Errorf("%w: period exceeds 1000 active books; choose a smaller range", ErrInvalid)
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
			date := time.UnixMilli(*result.Current[index].LastSessionAt).In(location).Format(time.DateOnly)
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
	if err := json.Unmarshal([]byte(rhythmJSON), &result.Rhythm); err != nil {
		return RecentResponse{}, fmt.Errorf("decode recent rhythm: %w", err)
	}
	if result.Rhythm.Weekly == nil {
		result.Rhythm.Weekly = []RecentWeek{}
	}
	if summary.SessionCount > 0 {
		result.Rhythm.AvgSessionSeconds = summary.ActiveSeconds / summary.SessionCount
	}
	if summary.ActiveDays > 0 {
		value := float64(summary.SessionCount) / float64(summary.ActiveDays)
		result.Rhythm.SessionsPerActiveDay = &value
	}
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
	result.Milestones = recentMilestones(finished, started, returned, progress, location)
	return result, nil
}
