package stats

// Viewer is the trusted identity supplied by session authentication.
type Viewer struct {
	UserID               int64
	IsAdmin              bool
	PrivateShelfUnlocked bool
}

// Day is one local calendar day of visible reading activity.
type Day struct {
	Date          string `json:"date"`
	ActiveSeconds int64  `json:"active_seconds"`
	SessionCount  int64  `json:"session_count"`
}
