package stats

// SectionResponse is one local-calendar snapshot of a viewer's reading within
// one year and optional month. Month 0 means the whole year.
type SectionResponse struct {
	Year     int           `json:"year"`
	Month    int           `json:"month"`
	From     string        `json:"from"`
	To       string        `json:"to"`
	Timezone string        `json:"timezone"`
	Summary  RecentSummary `json:"summary"`
	Books    []RecentBook  `json:"books"`
	Daily    []RecentDaily `json:"daily"`
	Weekdays [7]int64      `json:"weekdays"`
	Hours    [24]int64     `json:"hours"`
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
}

type RecentBook struct {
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

type RecentDaily struct {
	Date          string            `json:"date"`
	ActiveSeconds int64             `json:"active_seconds"`
	Books         []RecentDailyBook `json:"books"`
}

type RecentDailyBook struct {
	BookID        int64 `json:"book_id"`
	ActiveSeconds int64 `json:"active_seconds"`
}
