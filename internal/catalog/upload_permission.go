package catalog

import (
	"context"
	"fmt"

	"pandalibrary/internal/db/sqlc"
)

// CanUploadPublicLibrary reports whether viewer may use the shared bookheap
// upload flow: administrators, and users who own or edit at least one live
// public library. Readers and personal-library-only users are refused.
func (s *Service) CanUploadPublicLibrary(ctx context.Context, viewer Viewer) (bool, error) {
	if err := checkViewer(viewer); err != nil {
		return false, err
	}
	if viewer.IsAdmin {
		return true, nil
	}
	return readSnapshot(ctx, s.reader, func(queries *sqlc.Queries) (bool, error) {
		allowed, err := queries.CatalogHasUploadRole(ctx, viewer.UserID)
		if err != nil {
			return false, fmt.Errorf("read upload role: %w", err)
		}
		return allowed, nil
	})
}
