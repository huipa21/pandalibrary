package catalog

import (
	"context"
	"database/sql"
	"fmt"

	"pandalibrary/internal/db/sqlc"
)

// assignableShelf accepts only the viewer's own personal manual collection.
// Shared collections are no longer supported, and automatic collections derive
// membership from rules rather than assigned books.
func assignableShelf(ctx context.Context, queries *sqlc.Queries, viewer Viewer, shelfID int64) error {
	if shelfID < 1 {
		return invalid("shelf ID is invalid")
	}
	shelf, err := shelfForViewer(ctx, queries, viewer, shelfID)
	if err != nil {
		return err
	}
	if err := checkShelfManager(viewer, shelf); err != nil {
		return err
	}
	if shelf.Mode != ShelfModeManual {
		return conflict("automatic shelves cannot receive assigned books")
	}
	return nil
}

// CheckAssignableShelf reports whether viewer may add new books to shelfID. It returns
// ErrNotFound for missing or invisible shelves, ErrForbidden for shelves the viewer
// cannot write (including other users' private shelves), and ErrConflict for automatic
// collections. Favorites is an ordinary manual shelf owned by the viewer.
func (s *Service) CheckAssignableShelf(ctx context.Context, viewer Viewer, shelfID int64) error {
	if err := checkViewer(viewer); err != nil {
		return err
	}
	_, err := readSnapshot(ctx, s.reader, func(queries *sqlc.Queries) (struct{}, error) {
		return struct{}{}, assignableShelf(ctx, queries, viewer, shelfID)
	})
	return err
}

// AddAssignedBookTx appends bookID to shelfID inside tx after re-checking the rules of
// CheckAssignableShelf for viewer. Errors wrapping ErrNotFound, ErrForbidden, ErrConflict
// or ErrInvalid mean the shelf is no longer a valid target; other errors are failures.
func AddAssignedBookTx(ctx context.Context, tx *sql.Tx, viewer Viewer, shelfID, bookID int64, now int64) error {
	if err := checkViewer(viewer); err != nil {
		return err
	}
	if bookID < 1 {
		return invalid("book ID is invalid")
	}
	queries := sqlc.New(tx)
	if err := assignableShelf(ctx, queries, viewer, shelfID); err != nil {
		return err
	}
	if err := putShelfBook(ctx, queries, viewer, shelfID, bookID, nil, now); err != nil {
		return fmt.Errorf("add assigned book to shelf: %w", err)
	}
	return nil
}
