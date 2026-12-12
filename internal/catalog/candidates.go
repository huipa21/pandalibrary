package catalog

import (
	"context"
	"database/sql"
	"fmt"

	"pandalibrary/internal/db/sqlc"
)

// BookCandidate is a viewer-visible catalog book that resembles an upload's
// metadata, ordered best match first.
type BookCandidate struct {
	BookID      int64  `json:"book_id"`
	Title       string `json:"title"`
	LibraryID   int64  `json:"library_id"`
	LibraryName string `json:"library_name"`
	Score       int64  `json:"score"`
}

// BookCandidates returns up to ten books whose title, author or ISBN match the
// upload. Hidden personal books stay excluded unless the private shelf is
// unlocked. An all-empty query returns an empty slice.
func (s *Service) BookCandidates(ctx context.Context, viewer Viewer, title, author, isbn string, includeHidden bool) ([]BookCandidate, error) {
	return s.BookCandidatesInLibrary(ctx, viewer, title, author, isbn, 0, includeHidden)
}

// BookCandidatesInLibrary is BookCandidates restricted to libraryID when it is
// positive; zero searches every visible library.
func (s *Service) BookCandidatesInLibrary(ctx context.Context, viewer Viewer, title, author, isbn string, libraryID int64, includeHidden bool) ([]BookCandidate, error) {
	candidates := []BookCandidate{}
	if title == "" && author == "" && isbn == "" {
		return candidates, nil
	}
	var hidden int64
	if includeHidden {
		hidden = 1
	}
	rows, err := sqlc.New(s.reader).CatalogBookCandidates(ctx, sqlc.CatalogBookCandidatesParams{
		Title: title, Author: author, Isbn: isbn,
		UserID:        sql.NullInt64{Int64: viewer.UserID, Valid: viewer.UserID > 0},
		LibraryID:     libraryID,
		IncludeHidden: hidden,
		PageLimit:     10,
	})
	if err != nil {
		return nil, fmt.Errorf("load book candidates: %w", err)
	}
	for _, row := range rows {
		candidates = append(candidates, BookCandidate{
			BookID: row.BookID, Title: row.Title, LibraryID: row.LibraryID,
			LibraryName: row.LibraryName, Score: row.Score,
		})
	}
	return candidates, nil
}
