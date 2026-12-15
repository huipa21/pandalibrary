package catalog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"time"

	"pandalibrary/internal/cloud"
	"pandalibrary/internal/db/sqlc"
)

// recoverBookFile fetches an evicted blob back into local storage. It returns
// ErrColdPending while the fetch is still running so the caller can answer with
// a retryable status.
func (s *Service) recoverBookFile(ctx context.Context, row sqlc.BookFile) (*os.File, error) {
	if s.fetcher == nil {
		return nil, ErrNotFound
	}
	ready, err := s.fetcher.Ensure(ctx, row.Sha256, row.Format, row.SizeBytes)
	if errors.Is(err, cloud.ErrNoCopy) {
		return nil, ErrNotFound
	}
	if errors.Is(err, cloud.ErrMismatch) {
		// Content that disagrees with the catalog is a real fault, not a retry.
		return nil, fmt.Errorf("recover book file: %w", err)
	}
	if err != nil {
		// A bridge or storage failure is transient: let the client retry shortly.
		return nil, ErrColdPending
	}
	if !ready {
		return nil, ErrColdPending
	}
	file, err := s.blobs.OpenBook(row.Sha256, row.Format)
	if err != nil {
		return nil, fmt.Errorf("open recovered book file: %w", err)
	}
	return file, nil
}

// touchBookFile records a read for tier decisions, at most once per hour.
func (s *Service) touchBookFile(ctx context.Context, fileID int64) {
	if fileID < 1 {
		return
	}
	now := s.now().UnixMilli()
	_ = sqlc.New(s.writer).CloudTouchBookFile(ctx, sqlc.CloudTouchBookFileParams{
		LastAccessAt:   sql.NullInt64{Int64: now, Valid: true},
		ID:             fileID,
		LastAccessAt_2: sql.NullInt64{Int64: now - time.Hour.Milliseconds(), Valid: true},
	})
}
