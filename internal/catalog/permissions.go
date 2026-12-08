package catalog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"pandalibrary/internal/db/sqlc"
)

// LibraryRole is a viewer's membership role inside one library.
type LibraryRole string

const (
	LibraryRoleReader LibraryRole = "reader"
	LibraryRoleEditor LibraryRole = "editor"
	LibraryRoleOwner  LibraryRole = "owner"
)

// Rank orders roles from least to most privileged; unknown roles rank below reader.
func (r LibraryRole) Rank() int {
	switch r {
	case LibraryRoleOwner:
		return 3
	case LibraryRoleEditor:
		return 2
	case LibraryRoleReader:
		return 1
	default:
		return 0
	}
}

// Valid reports whether the role is one of the stored membership roles.
func (r LibraryRole) Valid() bool {
	return r.Rank() > 0
}

// LibraryRole resolves the viewer's effective role in a library. Administrators
// are implicit owners of public libraries, and a personal library's owner is its
// owner. Personal libraries are invisible to everyone else, including admins.
// Nonexistent or invisible libraries return ErrNotFound.
func (s *Service) LibraryRole(ctx context.Context, viewer Viewer, libraryID int64) (LibraryRole, error) {
	if err := checkViewer(viewer); err != nil {
		return "", err
	}
	if libraryID < 1 {
		return "", ErrNotFound
	}
	return readSnapshot(ctx, s.reader, func(queries *sqlc.Queries) (LibraryRole, error) {
		identity, err := queries.CatalogLibraryIdentity(ctx, libraryID)
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrNotFound
		}
		if err != nil {
			return "", fmt.Errorf("read library identity: %w", err)
		}
		if identity.Kind == "personal" {
			if identity.PersonalOwnerID.Valid && identity.PersonalOwnerID.Int64 == viewer.UserID {
				return LibraryRoleOwner, nil
			}
			return "", ErrNotFound
		}
		if viewer.IsAdmin {
			return LibraryRoleOwner, nil
		}
		role, err := queries.CatalogLibraryRole(ctx, sqlc.CatalogLibraryRoleParams{
			LibraryID: libraryID, UserID: viewer.UserID,
		})
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrNotFound
		}
		if err != nil {
			return "", fmt.Errorf("read library role: %w", err)
		}
		return LibraryRole(role), nil
	})
}

// RequireLibraryRole returns ErrForbidden when the viewer's effective role ranks
// below minimum.
func (s *Service) RequireLibraryRole(ctx context.Context, viewer Viewer, libraryID int64, minimum LibraryRole) error {
	if !minimum.Valid() {
		return invalid("minimum library role is invalid")
	}
	role, err := s.LibraryRole(ctx, viewer, libraryID)
	if err != nil {
		return err
	}
	if role.Rank() < minimum.Rank() {
		return ErrForbidden
	}
	return nil
}
