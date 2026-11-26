package stats

import (
	"sort"
	"time"
)

type recentFinishedEvent struct {
	BookID        int64  `json:"book_id"`
	Title         string `json:"title"`
	StartedAt     int64  `json:"started_at"`
	EndedAt       int64  `json:"ended_at"`
	ActiveSeconds int64  `json:"active_seconds"`
}

type recentStartedEvent struct {
	BookID int64  `json:"book_id"`
	Title  string `json:"title"`
	At     int64  `json:"at"`
}

type recentReturnedEvent struct {
	BookID     int64  `json:"book_id"`
	Title      string `json:"title"`
	StartedAt  int64  `json:"started_at"`
	PreviousAt int64  `json:"previous_at"`
}

type recentProgressEvent struct {
	BookID          int64    `json:"book_id"`
	Title           string   `json:"title"`
	StartedAt       int64    `json:"started_at"`
	StartPercentage *float64 `json:"start_percentage"`
	EndPercentage   *float64 `json:"end_percentage"`
	PreviousAt      *int64   `json:"previous_at"`
	PreviousEnd     *float64 `json:"previous_end"`
	PreviousStart   *float64 `json:"previous_start"`
}

func localISO(unixMS int64, location *time.Location) string {
	return time.UnixMilli(unixMS).In(location).Format(time.DateOnly)
}

func calendarDaysBetween(first, last string) int {
	start, err := time.Parse(time.DateOnly, first)
	if err != nil {
		return 0
	}
	end, err := time.Parse(time.DateOnly, last)
	if err != nil {
		return 0
	}
	return int(end.Sub(start) / (24 * time.Hour))
}

func recentMilestones(
	finished []recentFinishedEvent, started []recentStartedEvent,
	returned []recentReturnedEvent, progress []recentProgressEvent,
	location *time.Location,
) []RecentMilestone {
	milestones := []RecentMilestone{}
	for _, event := range finished {
		first := localISO(event.StartedAt, location)
		last := localISO(event.EndedAt, location)
		active, days := event.ActiveSeconds, calendarDaysBetween(first, last)
		if days < 0 {
			continue
		}
		milestones = append(milestones, RecentMilestone{
			Kind: "finished", BookID: event.BookID, Title: event.Title,
			At: event.EndedAt, Date: last, ActiveSeconds: &active, Days: &days,
		})
	}

	earliestStart := map[int64]RecentMilestone{}
	for _, event := range started {
		existing, ok := earliestStart[event.BookID]
		if ok && existing.At <= event.At {
			continue
		}
		earliestStart[event.BookID] = RecentMilestone{
			Kind: "started", BookID: event.BookID, Title: event.Title,
			At: event.At, Date: localISO(event.At, location),
		}
	}
	for _, event := range earliestStart {
		milestones = append(milestones, event)
	}

	latestReturn := map[int64]RecentMilestone{}
	for _, event := range returned {
		first := localISO(event.PreviousAt, location)
		last := localISO(event.StartedAt, location)
		gap := calendarDaysBetween(first, last)
		if gap < 14 {
			continue
		}
		existing, ok := latestReturn[event.BookID]
		if ok && existing.At >= event.StartedAt {
			continue
		}
		gapDays := gap
		latestReturn[event.BookID] = RecentMilestone{
			Kind: "returned", BookID: event.BookID, Title: event.Title,
			At: event.StartedAt, Date: last, GapDays: &gapDays,
		}
	}
	for _, event := range latestReturn {
		milestones = append(milestones, event)
	}

	type progressState struct {
		lastEnd, lastStart *float64
		seen               map[int]bool
	}
	states := map[int64]*progressState{}
	thresholds := []float64{0.25, 0.50, 0.75}
	for _, event := range progress {
		state, ok := states[event.BookID]
		if !ok {
			state = &progressState{seen: map[int]bool{}}
			// A previous session exists only when either previous value is non-null.
			if event.PreviousEnd != nil {
				state.lastEnd = event.PreviousEnd
			} else if event.PreviousStart != nil {
				state.lastStart = event.PreviousStart
			}
			states[event.BookID] = state
		}
		var baseline *float64
		if state.lastEnd != nil {
			baseline = state.lastEnd
		} else if state.lastStart != nil {
			baseline = state.lastStart
		}
		if baseline == nil && event.PreviousAt == nil {
			// With no earlier session at all, the first session's start is the only honest baseline.
			baseline = event.StartPercentage
		}
		if baseline != nil && event.EndPercentage != nil {
			for _, threshold := range thresholds {
				key := int(threshold * 100)
				if !state.seen[key] && *baseline < threshold && *event.EndPercentage >= threshold {
					state.seen[key] = true
					value := threshold
					milestones = append(milestones, RecentMilestone{
						Kind: "progress", BookID: event.BookID, Title: event.Title,
						At: event.StartedAt, Date: localISO(event.StartedAt, location),
						Percentage: &value,
					})
				}
			}
		}
		state.lastEnd, state.lastStart = event.EndPercentage, event.StartPercentage
	}

	sort.SliceStable(milestones, func(i, j int) bool {
		if milestones[i].At != milestones[j].At {
			return milestones[i].At > milestones[j].At
		}
		return milestones[i].BookID < milestones[j].BookID
	})
	if len(milestones) > 50 {
		milestones = milestones[:50]
	}
	return milestones
}
