package stats

// RecentResponse is one local-calendar snapshot of a viewer's recent reading.
type RecentResponse struct {
	From       string            `json:"from"`
	To         string            `json:"to"`
	Timezone   string            `json:"timezone"`
	Days       int               `json:"days"`
	Summary    RecentSummary     `json:"summary"`
	Books      []RecentBook      `json:"books"`
	Daily      []RecentDaily     `json:"daily"`
	Current    []RecentCurrent   `json:"current"`
	Rhythm     RecentRhythm      `json:"rhythm"`
	Milestones []RecentMilestone `json:"milestones"`
}

type RecentTotals struct {
	ActiveSeconds int64 `json:"active_seconds"`
	SessionCount  int64 `json:"session_count"`
	Books         int64 `json:"books"`
	ActiveDays    int64 `json:"active_days"`
}

type RecentSummary struct {
	RecentTotals
	AvgActiveDaySeconds int64        `json:"avg_active_day_seconds"`
	Previous            RecentTotals `json:"previous"`
	DeltaPercent        *float64     `json:"delta_percent"`
}

type RecentBook struct {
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
}

type RecentDaily struct {
	Date          string            `json:"date"`
	ActiveSeconds int64             `json:"active_seconds"`
	SessionCount  int64             `json:"session_count"`
	Books         []RecentDailyBook `json:"books"`
}

type RecentDailyBook struct {
	BookID        int64 `json:"book_id"`
	ActiveSeconds int64 `json:"active_seconds"`
}

type RecentCurrent struct {
	BookID        int64    `json:"book_id"`
	Title         string   `json:"title"`
	Authors       []string `json:"authors"`
	CoverURL      *string  `json:"cover_url"`
	LastRead      *string  `json:"last_read"`
	LastSessionAt *int64   `json:"last_session_at"`
}

type RecentRhythm struct {
	AvgSessionSeconds     int64        `json:"avg_session_seconds"`
	LongestSessionSeconds int64        `json:"longest_session_seconds"`
	SessionsPerActiveDay  *float64     `json:"sessions_per_active_day"`
	MostReadDay           *RecentDay   `json:"most_read_day"`
	FocusPercent          *float64     `json:"focus_percent"`
	Weekly                []RecentWeek `json:"weekly"`
}

type RecentDay struct {
	Date          string `json:"date"`
	ActiveSeconds int64  `json:"active_seconds"`
}

type RecentWeek struct {
	WeekStart     string `json:"week_start"`
	BookID        int64  `json:"book_id"`
	ActiveSeconds int64  `json:"active_seconds"`
}

type RecentMilestone struct {
	Kind          string   `json:"kind"`
	BookID        int64    `json:"book_id"`
	Title         string   `json:"title"`
	At            int64    `json:"at"`
	Date          string   `json:"date"`
	ActiveSeconds *int64   `json:"active_seconds,omitempty"`
	Days          *int     `json:"days,omitempty"`
	GapDays       *int     `json:"gap_days,omitempty"`
	Percentage    *float64 `json:"percentage,omitempty"`
}

type RecentBookResponse struct {
	BookID                int64                `json:"book_id"`
	Title                 string               `json:"title"`
	Authors               []string             `json:"authors"`
	CoverURL              *string              `json:"cover_url"`
	From                  string               `json:"from"`
	To                    string               `json:"to"`
	Timezone              string               `json:"timezone"`
	Days                  int                  `json:"days"`
	ActiveSeconds         int64                `json:"active_seconds"`
	SessionCount          int64                `json:"session_count"`
	LastRead              *string              `json:"last_read"`
	LastSessionAt         *int64               `json:"last_session_at"`
	LatestPercentage      *float64             `json:"latest_percentage"`
	Weekly                []RecentBookWeek     `json:"weekly"`
	Progress              []RecentBookProgress `json:"progress"`
	ProgressPerHour       *float64             `json:"progress_per_hour"`
	EstimatedCompletionOn *string              `json:"estimated_completion_on"`
}

type RecentBookWeek struct {
	WeekStart     string `json:"week_start"`
	ActiveSeconds int64  `json:"active_seconds"`
	SessionCount  int64  `json:"session_count"`
}

type RecentBookProgress struct {
	RecordedOn string  `json:"recorded_on"`
	Percentage float64 `json:"percentage"`
}
