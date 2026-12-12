package stats

// HeatmapResponse is one yearly snapshot of a viewer's visible reading activity.
type HeatmapResponse struct {
	Year     int          `json:"year"`
	Timezone string       `json:"timezone"`
	Daily    []Day        `json:"daily"`
	Books    ReadingBooks `json:"books"`
}

type ReadingBooks struct {
	Read           int64 `json:"read"`
	ReadAndReading int64 `json:"read_and_reading"`
}
