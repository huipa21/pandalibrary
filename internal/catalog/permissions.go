package catalog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"pandalibrary/internal/db/sqlc"
)

// requireManageLibrary reports whether viewer may manage libraryID. Personal
// libraries are managed only by their owner and are invisible to everyone else,
// including administrators; the public library is managed by administrators.
func (s *Service) requireManageLibrary(ctx context.Context, viewer Viewer, libraryID int64) error {
	if err := checkViewer(viewer); err != nil {
		return err
	}
	_, err := readSnapshot(ctx, s.reader, func(queries *sqlc.Queries) (struct{}, error) {
		return struct{}{}, requireManageLibraryTx(ctx, queries, viewer, libraryID)
	})
	return err
}

// RequireManageLibrary exposes requireManageLibrary to callers outside the
// catalog package (imports, bookheap).
func (s *Service) RequireManageLibrary(ctx context.Context, viewer Viewer, libraryID int64) error {
	return s.requireManageLibrary(ctx, viewer, libraryID)
}

func requireManageLibraryTx(ctx context.Context, queries *sqlc.Queries, viewer Viewer, libraryID int64) error {
	if libraryID < 1 {
		return ErrNotFound
	}
	identity, err := queries.CatalogLibraryIdentity(ctx, libraryID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("read library identity: %w", err)
	}
	if identity.Kind == "personal" {
		if identity.PersonalOwnerID.Valid && identity.PersonalOwnerID.Int64 == viewer.UserID {
			return nil
		}
		return ErrNotFound
	}
	if viewer.IsAdmin {
		return nil
	}
	return ErrForbidden
}
