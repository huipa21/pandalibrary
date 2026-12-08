package catalog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"pandalibrary/internal/db/sqlc"
)

// PersonalLibrary returns the viewer's personal library. Personal libraries are
// invisible to every other account, including administrators, so a missing or
// inaccessible shelf yields ErrNotFound.
func (s *Service) PersonalLibrary(ctx context.Context, viewer Viewer) (Library, error) {
	if err := checkViewer(viewer); err != nil {
		return Library{}, err
	}
	library, err := readSnapshot(ctx, s.reader, func(queries *sqlc.Queries) (Library, error) {
		libraryID, err := queries.CatalogPersonalLibraryID(ctx, viewer.UserID)
		if errors.Is(err, sql.ErrNoRows) {
			return Library{}, ErrNotFound
		}
		if err != nil {
			return Library{}, fmt.Errorf("find personal library: %w", err)
		}
		row, err := queries.CatalogGetLibrary(ctx, sqlc.CatalogGetLibraryParams{
			LibraryID: libraryID, IsAdmin: adminFlag(viewer), UserID: viewer.UserID,
		})
		if errors.Is(err, sql.ErrNoRows) {
			return Library{}, ErrNotFound
		}
		if err != nil {
			return Library{}, fmt.Errorf("get personal library: %w", err)
		}
		return libraryWithCount(ctx, queries, viewer, row)
	})
	if err != nil {
		return Library{}, err
	}
	return s.applyLibraryPermissions(ctx, viewer, library)
}

// PersonalLibraryID returns the viewer's personal library ID, or ErrNotFound
// when the account has no personal shelf yet.
func (s *Service) PersonalLibraryID(ctx context.Context, viewer Viewer) (int64, error) {
	if err := checkViewer(viewer); err != nil {
		return 0, err
	}
	return readSnapshot(ctx, s.reader, func(queries *sqlc.Queries) (int64, error) {
		id, err := queries.CatalogPersonalLibraryID(ctx, viewer.UserID)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, ErrNotFound
		}
		if err != nil {
			return 0, fmt.Errorf("find personal library: %w", err)
		}
		return id, nil
	})
}

// Capabilities reports the viewer's catalog capabilities for the shell. A missing
// personal library is reported as a null ID rather than an error.
func (s *Service) Capabilities(ctx context.Context, viewer Viewer) (Capabilities, error) {
	if err := checkViewer(viewer); err != nil {
		return Capabilities{}, err
	}
	canUpload, err := s.CanUploadPublicLibrary(ctx, viewer)
	if err != nil {
		return Capabilities{}, err
	}
	capabilities := Capabilities{
		CanUploadPublic:      canUpload,
		PrivateShelfUnlocked: viewer.PrivateShelfUnlocked,
	}
	id, err := s.PersonalLibraryID(ctx, viewer)
	switch {
	case err == nil:
		capabilities.PersonalLibraryID = &id
	case errors.Is(err, ErrNotFound):
	default:
		return Capabilities{}, err
	}
	return capabilities, nil
}
