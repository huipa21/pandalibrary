package catalog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"pandalibrary/internal/db/sqlc"
)

// PublicLibraryID returns the single public library's ID. The schema enforces
// that at most one exists; a database without one predates setup.
func (s *Service) PublicLibraryID(ctx context.Context) (int64, error) {
	id, err := sqlc.New(s.reader).CatalogPublicLibraryID(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, notFound(errors.New("no public library is configured"))
	}
	if err != nil {
		return 0, fmt.Errorf("read public library: %w", err)
	}
	return id, nil
}
