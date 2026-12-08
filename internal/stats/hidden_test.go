package stats

import (
	"context"
	"errors"
	"testing"
)

func seedHiddenPersonalStats(t *testing.T, f *statsFixture) int64 {
	t.Helper()
	for _, statement := range []string{
		`INSERT INTO libraries (id, name, slug, kind, personal_owner_id, created_at, updated_at)
			VALUES (30, 'Private Shelf', 'personal-2', 'personal', 2, 1, 1)`,
		`INSERT INTO books (id, library_id, title, sort_title, owner_id, visibility, created_at, updated_at)
			VALUES (105, 30, 'Secret', 'secret', 2, 'private', 1, 1)`,
		`INSERT INTO book_hidden (user_id, book_id, hidden_by, created_at) VALUES (2, 105, 2, 1)`,
	} {
		f.exec(t, statement)
	}
	start := instant(t, "2026-02-10T12:00:00Z")
	f.session(t, 2, 105, start, 120)
	f.finish(t, 2, 105, start, "finished")
	f.exec(t, `UPDATE user_books SET started_at = ? WHERE user_id = 2 AND book_id = 105`, start-1000)
	return start
}

func TestStatsIncludeHiddenPersonalBooksOnlyWhenUnlocked(t *testing.T) {
	f := newStatsFixture(t)
	seedHiddenPersonalStats(t, f)
	ctx := context.Background()
	locked := Viewer{UserID: 2}
	unlocked := Viewer{UserID: 2, PrivateShelfUnlocked: true}

	lockedStats, err := f.service.Get(ctx, locked, "2026-02-10", "2026-02-10", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	unlockedStats, err := f.service.Get(ctx, unlocked, "2026-02-10", "2026-02-10", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	if len(lockedStats.Daily) != 1 || lockedStats.Daily[0].ActiveSeconds != 0 || lockedStats.Daily[0].SessionCount != 0 ||
		len(lockedStats.TimePerBook) != 0 || lockedStats.Streaks.LongestDays != 0 {
		t.Fatalf("locked stats = %+v", lockedStats)
	}
	if len(unlockedStats.Daily) != 1 || unlockedStats.Daily[0].ActiveSeconds != 120 || unlockedStats.Daily[0].SessionCount != 1 ||
		len(unlockedStats.TimePerBook) != 1 || unlockedStats.TimePerBook[0].BookID != 105 ||
		unlockedStats.Streaks.LongestDays != 1 {
		t.Fatalf("unlocked stats = %+v", unlockedStats)
	}

	lockedHistory, err := f.service.History(ctx, locked, 2026, "UTC", 50, "")
	if err != nil || len(lockedHistory.Items) != 0 {
		t.Fatalf("locked history = %+v, %v", lockedHistory, err)
	}
	unlockedHistory, err := f.service.History(ctx, unlocked, 2026, "UTC", 50, "")
	if err != nil || len(unlockedHistory.Items) != 1 || unlockedHistory.Items[0].BookID != 105 {
		t.Fatalf("unlocked history = %+v, %v", unlockedHistory, err)
	}

	lockedReading, err := f.service.Reading(ctx, locked, 2026, "UTC")
	if err != nil || lockedReading.Books.Read != 0 || len(lockedReading.Completions) != 0 {
		t.Fatalf("locked reading = %+v, %v", lockedReading, err)
	}
	unlockedReading, err := f.service.Reading(ctx, unlocked, 2026, "UTC")
	if err != nil || unlockedReading.Books.Read != 1 || len(unlockedReading.Completions) != 1 ||
		unlockedReading.Completions[0].BookID != 105 {
		t.Fatalf("unlocked reading = %+v, %v", unlockedReading, err)
	}

	period := ReadingPeriod{Unit: PeriodMonth, Anchor: "2026-02-01"}
	lockedRecent, err := f.service.ReadingRecent(ctx, locked, period, "UTC")
	if err != nil || len(lockedRecent.Books) != 0 {
		t.Fatalf("locked recent = %+v, %v", lockedRecent, err)
	}
	unlockedRecent, err := f.service.ReadingRecent(ctx, unlocked, period, "UTC")
	if err != nil || len(unlockedRecent.Books) != 1 || unlockedRecent.Books[0].BookID != 105 {
		t.Fatalf("unlocked recent = %+v, %v", unlockedRecent, err)
	}
	if _, err := f.service.ReadingRecentBook(ctx, locked, 105, period, "UTC"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("locked recent book error = %v, want invalid", err)
	}
	unlockedBook, err := f.service.ReadingRecentBook(ctx, unlocked, 105, period, "UTC")
	if err != nil || unlockedBook.BookID != 105 || unlockedBook.ActiveSeconds != 120 {
		t.Fatalf("unlocked recent book = %+v, %v", unlockedBook, err)
	}

	lockedBooks, err := f.service.Books(ctx, locked, "UTC")
	if err != nil {
		t.Fatal(err)
	}
	unlockedBooks, err := f.service.Books(ctx, unlocked, "UTC")
	if err != nil {
		t.Fatal(err)
	}
	// User 2 has two hidden rows: the fixture's public book 102 and the personal
	// book 105; unlocking reveals both.
	if unlockedBooks.TotalBooks != lockedBooks.TotalBooks+2 {
		t.Fatalf("books totals locked=%d unlocked=%d", lockedBooks.TotalBooks, unlockedBooks.TotalBooks)
	}
}
