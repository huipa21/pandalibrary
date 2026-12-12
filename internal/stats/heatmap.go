package stats

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"fmt"
)

//go:embed heatmap.sql
var heatmapQuery string

// ReadingHeatmap returns one snapshot of a viewer's visible yearly reading
// activity. Only Read, not other terminal states, counts as a finished book.
func (s *Service) ReadingHeatmap(ctx context.Context, viewer Viewer, year int, timezone string) (HeatmapResponse, error) {
	if viewer.UserID < 1 || year < 1 || year > 9998 {
		return HeatmapResponse{}, fmt.Errorf("%w: year must be 1..9998 and viewer must be valid", ErrInvalid)
	}
	cal, err := parseCalendar(fmt.Sprintf("%04d-01-01", year), fmt.Sprintf("%04d-12-31", year), timezone)
	if err != nil {
		return HeatmapResponse{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	start, end := cal.days[0].Start, cal.days[len(cal.days)-1].End
	days, err := json.Marshal(cal.days)
	if err != nil {
		return HeatmapResponse{}, fmt.Errorf("encode reading calendar: %w", err)
	}
	result := HeatmapResponse{
		Year: year, Timezone: timezone, Daily: make([]Day, len(cal.days)),
	}
	dayIndex := make(map[string]int, len(cal.days))
	for i, day := range cal.days {
		result.Daily[i].Date = day.Date
		dayIndex[day.Date] = i
	}
	hidden := hiddenFlag(viewer)
	var bucketJSON string
	// A single statement keeps activity and counts in one snapshot.
	err = s.reader.QueryRowContext(ctx, heatmapQuery,
		sql.Named("user_id", viewer.UserID),
		sql.Named("include_hidden", hidden),
		sql.Named("days", string(days)),
		sql.Named("start", start), sql.Named("end", end),
	).Scan(&bucketJSON, &result.Books.Read, &result.Books.ReadAndReading)
	if err != nil {
		return HeatmapResponse{}, fmt.Errorf("aggregate reading stats: %w", err)
	}
	var buckets []Day
	if err := json.Unmarshal([]byte(bucketJSON), &buckets); err != nil {
		return HeatmapResponse{}, fmt.Errorf("decode reading buckets: %w", err)
	}
	for _, bucket := range buckets {
		index, ok := dayIndex[bucket.Date]
		if !ok {
			return HeatmapResponse{}, fmt.Errorf("invalid reading bucket")
		}
		result.Daily[index].ActiveSeconds += bucket.ActiveSeconds
		result.Daily[index].SessionCount += bucket.SessionCount
	}
	return result, nil
}
