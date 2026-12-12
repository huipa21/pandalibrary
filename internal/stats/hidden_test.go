package stats

import (
	"context"
	"testing"
)

func seedHiddenPersonalStats(t *testing.T, f *statsFixture) int64 {
	t.Helper()
	for _, statement := range []string{
		// The fixture's personal library 30 already belongs to user 2, which
		// migration 00042 requires before a book there can be hidden.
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

	lockedReading, err := f.service.ReadingHeatmap(ctx, locked, 2026, "UTC")
	if err != nil || lockedReading.Books.Read != 0 {
		t.Fatalf("locked reading = %+v, %v", lockedReading, err)
	}
	unlockedReading, err := f.service.ReadingHeatmap(ctx, unlocked, 2026, "UTC")
	if err != nil || unlockedReading.Books.Read != 1 {
		t.Fatalf("unlocked reading = %+v, %v", unlockedReading, err)
	}

	lockedSection, err := f.service.ReadingSection(ctx, locked, 2026, 2, "UTC")
	if err != nil || len(lockedSection.Books) != 0 {
		t.Fatalf("locked section = %+v, %v", lockedSection, err)
	}
	unlockedSection, err := f.service.ReadingSection(ctx, unlocked, 2026, 2, "UTC")
	if err != nil || len(unlockedSection.Books) != 1 || unlockedSection.Books[0].BookID != 105 {
		t.Fatalf("unlocked section = %+v, %v", unlockedSection, err)
	}
	lockedBooks, err := f.service.Books(ctx, locked, "UTC")
	if err != nil {
		t.Fatal(err)
	}
	unlockedBooks, err := f.service.Books(ctx, unlocked, "UTC")
	if err != nil {
		t.Fatal(err)
	}
	// User 2 has two hidden rows: the fixture's private personal book 102 and the
	// private personal book 105; unlocking reveals both.
	if unlockedBooks.TotalBooks != lockedBooks.TotalBooks+2 {
		t.Fatalf("books totals locked=%d unlocked=%d", lockedBooks.TotalBooks, unlockedBooks.TotalBooks)
	}
}
