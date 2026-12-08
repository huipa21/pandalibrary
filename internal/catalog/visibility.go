package catalog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"pandalibrary/internal/db/sqlc"
)

// SetVisibility keeps the retired visibility toggle as a compatibility shim.
// Public-library books are always "public" (internal 'library'); personal-shelf
// books are always "private". Moving a book between the two is the only way to
// change its visibility. An administrator may still claim an ownerless public
// book, matching the previous admin-only behavior.
func (s *Service) SetVisibility(ctx context.Context, viewer Viewer, id int64, visibility string) (Book, error) {
	if err := checkViewer(viewer); err != nil {
		return Book{}, err
	}
	if id < 1 || (visibility != "public" && visibility != "private") {
		return Book{}, invalid("visibility must be public or private")
	}
	book, err := s.GetBook(ctx, viewer, id)
	if err != nil {
		return Book{}, err
	}
	if err := s.RequireLibraryRole(ctx, viewer, book.LibraryID, LibraryRoleEditor); err != nil {
		return Book{}, err
	}
	identity, err := s.libraryIdentity(ctx, book.LibraryID)
	if err != nil {
		return Book{}, err
	}
	if identity.Kind == "personal" {
		if visibility != "private" {
			return Book{}, invalid("personal shelf books are always private; move the book to publish it")
		}
		return book, nil
	}
	if visibility != "public" {
		return Book{}, invalid("public library books are always public; move the book to the personal shelf to make it private")
	}
	if viewer.IsAdmin && book.OwnerID == nil {
		now := s.now().UnixMilli()
		if _, err := s.writer.ExecContext(ctx, `UPDATE books SET owner_id = COALESCE(owner_id, ?), updated_at = ? WHERE id = ?`,
			viewer.UserID, now, id); err != nil {
			return Book{}, fmt.Errorf("claim ownerless book: %w", err)
		}
		return s.GetBook(ctx, viewer, id)
	}
	return book, nil
}

func (s *Service) libraryIdentity(ctx context.Context, libraryID int64) (sqlc.CatalogLibraryIdentityRow, error) {
	return readSnapshot(ctx, s.reader, func(queries *sqlc.Queries) (sqlc.CatalogLibraryIdentityRow, error) {
		identity, err := queries.CatalogLibraryIdentity(ctx, libraryID)
		if errors.Is(err, sql.ErrNoRows) {
			return sqlc.CatalogLibraryIdentityRow{}, ErrNotFound
		}
		if err != nil {
			return sqlc.CatalogLibraryIdentityRow{}, fmt.Errorf("read library identity: %w", err)
		}
		return identity, nil
	})
}
