package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"pandalibrary/internal/db/sqlc"
)

// UsageForUser returns one account's private-shelf footprint.
func (s *Service) UsageForUser(ctx context.Context, userID int64) (Usage, error) {
	if userID < 1 {
		return Usage{}, ErrForbidden
	}
	row, err := sqlc.New(s.reader).StoragePersonalUsage(ctx, userID)
	if err != nil {
		return Usage{}, fmt.Errorf("read personal storage usage: %w", err)
	}
	return Usage{
		Books:        row.Books,
		Files:        row.Files,
		Bytes:        row.Bytes,
		TrashedBooks: row.TrashedBooks,
		TrashedFiles: row.TrashedFiles,
		TrashedBytes: row.TrashedBytes,
		StagingFiles: row.StagingFiles,
		StagingBytes: row.StagingBytes,
		TotalFiles:   row.Files + row.StagingFiles,
		TotalBytes:   row.Bytes + row.StagingBytes,
	}, nil
}

// CheckPersonal verifies that adding the given resources to userID's personal
// library stays within the configured limits. Administrators are exempt.
func (s *Service) CheckPersonal(ctx context.Context, tx *sql.Tx, userID, libraryID int64, addBooks, addFiles, addBytes int64) error {
	if userID < 1 || libraryID < 1 {
		return ErrForbidden
	}
	if addBooks < 0 || addFiles < 0 || addBytes < 0 {
		return fmt.Errorf("%w: resource deltas must not be negative", ErrInvalidLimits)
	}
	queries := sqlc.New(tx)
	role, err := queries.StorageUserRole(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrForbidden
	}
	if err != nil {
		return fmt.Errorf("read user role: %w", err)
	}
	if role == "admin" {
		return nil
	}
	personalLibraryID, err := queries.CatalogPersonalLibraryID(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrForbidden
	}
	if err != nil {
		return fmt.Errorf("read personal library: %w", err)
	}
	if personalLibraryID != libraryID {
		return ErrForbidden
	}
	limits, err := readLimits(ctx, queries)
	if err != nil {
		return err
	}
	usage, err := queries.StoragePersonalUsage(ctx, userID)
	if err != nil {
		return fmt.Errorf("read personal storage usage: %w", err)
	}
	checks := []struct {
		resource string
		limit    int64
		used     int64
		delta    int64
	}{
		{"books", limits.MaxBooks, usage.Books, addBooks},
		{"files", limits.MaxFiles, usage.Files + usage.StagingFiles, addFiles},
		{"bytes", limits.MaxBytes, usage.Bytes + usage.StagingBytes, addBytes},
	}
	for _, check := range checks {
		if check.limit <= 0 {
			continue
		}
		if check.used > check.limit || check.delta > check.limit-check.used {
			return &QuotaError{
				Resource:  check.resource,
				Limit:     check.limit,
				Used:      check.used,
				Requested: check.delta,
			}
		}
	}
	return nil
}
