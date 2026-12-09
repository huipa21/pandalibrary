package importer

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"pandalibrary/internal/catalog"
	"pandalibrary/internal/db/sqlc"
)

// Quota enforces the global private-shelf limits inside a write transaction.
type Quota interface {
	CheckPersonal(ctx context.Context, tx *sql.Tx, userID, libraryID int64, addBooks, addFiles, addBytes int64) error
}

// checkQuota refuses imports that would push a personal shelf past its limits.
// Public libraries are never quota-limited, and a personal import without a
// configured quota fails instead of silently bypassing the limits.
func (s *Service) checkQuota(ctx context.Context, tx *sql.Tx, row sqlc.ImportJob, input manifest) error {
	identity, err := sqlc.New(tx).CatalogLibraryIdentity(ctx, row.LibraryID)
	if errors.Is(err, sql.ErrNoRows) {
		return catalog.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("read target library identity: %w", err)
	}
	if identity.Kind != "personal" {
		return nil
	}
	if s.options.Quota == nil {
		return errors.New("private shelf quota is not configured")
	}
	if !row.UserID.Valid || row.UserID.Int64 < 1 {
		return errors.New("private shelf import has no owner")
	}
	var addBooks, addFiles, addBytes int64
	if input.BookID == 0 {
		// Bookheap staging already counts the file and its bytes, so only the
		// new book row is added here.
		addBooks = 1
	} else {
		addFiles = 1
		addBytes = input.Staged.Size
	}
	return s.options.Quota.CheckPersonal(ctx, tx, row.UserID.Int64, row.LibraryID, addBooks, addFiles, addBytes)
}
