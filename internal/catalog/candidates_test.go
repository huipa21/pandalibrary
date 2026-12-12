package catalog

import (
	"context"
	"fmt"
	"testing"
)

// seedCandidateBook inserts a live library book with one author so candidate
// scoring can be exercised without touching the catalog API.
func seedCandidateBook(t *testing.T, f catalogFixture, id int64, title, author string) {
	t.Helper()
	ctx := context.Background()
	authorID := id + 1000
	if _, err := f.db.Writer.ExecContext(ctx, `INSERT INTO books
		(id, library_id, title, sort_title, visibility, created_at, updated_at)
		VALUES (?, 10, ?, ?, 'library', 1, 1)`, id, title, title); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Writer.ExecContext(ctx, `INSERT INTO authors (id, name, sort_name, created_at)
		VALUES (?, ?, ?, 1) ON CONFLICT DO NOTHING`, authorID, author, author); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Writer.ExecContext(ctx, `INSERT INTO book_authors (book_id, author_id, role, position)
		SELECT ?, id, 'author', 0 FROM authors WHERE name = ?`, id, author); err != nil {
		t.Fatal(err)
	}
}

func TestBookCandidatesScoresAndOrdering(t *testing.T) {
	f := newCatalogFixture(t)
	seedCandidateBook(t, f, 200, "Exact Title", "Exact Author")
	seedCandidateBook(t, f, 201, "Exact Title", "Other Writer")
	seedCandidateBook(t, f, 202, "Other Book", "Exact Author")
	viewer := Viewer{UserID: 1, IsAdmin: true}

	candidates, err := f.service.BookCandidates(context.Background(), viewer, "Exact Title", "Exact Author", "", false)
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		bookID int64
		score  int64
	}{{200, 140}, {201, 100}, {202, 40}}
	if len(candidates) != len(want) {
		t.Fatalf("candidates = %+v", candidates)
	}
	for index, expected := range want {
		candidate := candidates[index]
		if candidate.BookID != expected.bookID || candidate.Score != expected.score ||
			candidate.LibraryID != 10 || candidate.LibraryName != "Main" {
			t.Fatalf("candidate %d = %+v, want %+v", index, candidate, expected)
		}
	}
}

func TestBookCandidatesFilterAndLimit(t *testing.T) {
	f := newCatalogFixture(t)
	seedCandidateBook(t, f, 203, "Filter Title", "Filter Writer")
	seedCandidateBook(t, f, 204, "Unrelated", "Unrelated")
	for index := int64(0); index < 12; index++ {
		seedCandidateBook(t, f, 300+index, "Limit Title", fmt.Sprintf("Limit Writer %d", index))
	}
	viewer := Viewer{UserID: 1, IsAdmin: true}

	// A score of zero is filtered out; the exact title alone scores 100.
	filtered, err := f.service.BookCandidates(context.Background(), viewer, "Filter Title", "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered) != 1 || filtered[0].BookID != 203 || filtered[0].Score != 100 {
		t.Fatalf("filtered candidates = %+v", filtered)
	}

	limited, err := f.service.BookCandidates(context.Background(), viewer, "Limit Title", "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(limited) != 10 {
		t.Fatalf("limited candidates = %d", len(limited))
	}
	for index, candidate := range limited {
		if candidate.BookID != 300+int64(index) {
			t.Fatalf("limited candidate %d = %+v", index, candidate)
		}
	}

	empty, err := f.service.BookCandidates(context.Background(), viewer, "Nothing Here", "Nobody", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(empty) != 0 {
		t.Fatalf("unexpected matches = %+v", empty)
	}
}
