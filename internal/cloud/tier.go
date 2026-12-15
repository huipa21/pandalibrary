package cloud

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"pandalibrary/internal/blobstore"
	"pandalibrary/internal/db/sqlc"
)

const (
	// evictionBatch bounds one sweep pass.
	evictionBatch = 200
	// verifySample bounds how many objects one verification run probes.
	verifySample = 50
)

// Sweep evicts local book blobs that are cold and fully mirrored. It refuses to
// delete anything whose cloud copy is not verified right now.
func (s *Service) Sweep(ctx context.Context) error {
	targets, err := s.EnabledTargets(ctx)
	if err != nil {
		return err
	}
	if len(targets) == 0 {
		// Tiering without a target would be data loss, so it stays disabled.
		return nil
	}
	cutoff := s.now().Add(-s.evictAfter).UnixMilli()
	if _, err := s.evictCandidates(ctx, targets, cutoff, 0); err != nil {
		return err
	}
	if s.cacheBytes <= 0 {
		return nil
	}
	return s.enforceBudget(ctx, targets)
}

// enforceBudget evicts warm blobs, oldest first, until the local book tree fits
// the configured budget. Hot blobs are never touched.
func (s *Service) enforceBudget(ctx context.Context, targets []string) error {
	used, err := s.localBookBytes(ctx)
	if err != nil {
		return err
	}
	need := used - s.cacheBytes
	if need <= 0 {
		return nil
	}
	cutoff := s.now().Add(-s.hotWindow).UnixMilli()
	for need > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		before := need
		evicted, err := s.evictCandidates(ctx, targets, cutoff, need)
		if err != nil {
			return err
		}
		need -= evicted
		if need >= before {
			// Nothing else can be evicted safely; stop instead of looping.
			return nil
		}
	}
	return nil
}

// evictCandidates removes eligible blobs and returns the bytes freed. A limit of
// zero means the whole batch is considered.
func (s *Service) evictCandidates(ctx context.Context, targets []string, cutoff int64, limit int64) (int64, error) {
	candidates, err := sqlc.New(s.reader).CloudEvictionCandidates(ctx, sqlc.CloudEvictionCandidatesParams{
		Cutoff: sql.NullInt64{Int64: cutoff, Valid: true}, PageLimit: evictionBatch,
	})
	if err != nil {
		return 0, fmt.Errorf("list eviction candidates: %w", err)
	}
	var freed int64
	for _, candidate := range candidates {
		if err := ctx.Err(); err != nil {
			return freed, err
		}
		if limit > 0 && freed >= limit {
			break
		}
		present, err := s.blobs.HasBook(candidate.Sha256, candidate.Format)
		if err != nil || !present {
			continue
		}
		safe, err := s.canEvict(ctx, targets, candidate)
		if err != nil {
			s.logger.WarnContext(ctx, "cloud copy check failed", "sha256", candidate.Sha256, "error", err)
			continue
		}
		if !safe {
			continue
		}
		if err := s.blobs.WithPublicationLock(ctx, func() error {
			return s.blobs.RemoveBook(candidate.Sha256, candidate.Format)
		}); err != nil {
			s.logger.WarnContext(ctx, "evict cold book blob", "sha256", candidate.Sha256, "error", err)
			continue
		}
		freed += candidate.SizeBytes
		s.logger.InfoContext(ctx, "evicted cold book blob", "sha256", candidate.Sha256, "bytes", candidate.SizeBytes)
	}
	return freed, nil
}

// canEvict reports whether every enabled target that can hold the object has a
// verified copy. One HEAD probe per decision confirms the remote still exists.
func (s *Service) canEvict(ctx context.Context, targets []string, candidate sqlc.CloudEvictionCandidatesRow) (bool, error) {
	rel, err := blobstore.BookPath(candidate.Sha256, candidate.Format)
	if err != nil {
		return false, nil
	}
	probed := false
	for _, target := range targets {
		status, err := sqlc.New(s.reader).CloudObjectStatus(ctx, sqlc.CloudObjectStatusParams{
			Target: target, RelPath: rel,
		})
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		switch status {
		case "unsupported":
			// The target cannot hold this object, so it does not block eviction.
			continue
		case "done":
			if probed {
				continue
			}
			size, err := s.clients[target].Head(ctx, rel)
			if errors.Is(err, ErrHeadUnsupported) {
				probed = true
				continue
			}
			if err != nil || size != candidate.SizeBytes {
				// The cloud copy is missing or truncated: requeue and keep local bytes.
				_ = s.reschedule(ctx, target, rel, fmt.Errorf("cloud copy missing before eviction: %w", err))
				return false, nil
			}
			probed = true
		default:
			return false, nil
		}
	}
	return probed, nil
}

func (s *Service) reschedule(ctx context.Context, target, rel string, cause error) error {
	message := cause.Error()
	if len(message) > 500 {
		message = message[:500]
	}
	return sqlc.New(s.writer).CloudReschedule(ctx, sqlc.CloudRescheduleParams{
		Error: sql.NullString{String: message, Valid: true}, UpdatedAt: s.now().UnixMilli(),
		Target: target, RelPath: rel,
	})
}

// localBookBytes sums the published book blobs to feed the budget valve.
func (s *Service) localBookBytes(ctx context.Context) (int64, error) {
	root := filepath.Join(s.dataDir, "files")
	if _, err := os.Stat(root); errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	var total int64
	scanned := 0
	walkErr := fs.WalkDir(os.DirFS(root), ".", func(_ string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		scanned++
		if scanned > maxScanEntries {
			return fs.SkipAll
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		total += info.Size()
		return nil
	})
	if walkErr != nil && !errors.Is(walkErr, fs.SkipAll) {
		return 0, fmt.Errorf("measure local book tree: %w", walkErr)
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	return total, nil
}

// Verify probes a sample of recorded objects and requeues any that disappeared.
func (s *Service) Verify(ctx context.Context) error {
	targets, err := s.EnabledTargets(ctx)
	if err != nil {
		return err
	}
	for _, target := range targets {
		rows, err := sqlc.New(s.reader).CloudDoneObjects(ctx, target)
		if err != nil {
			return fmt.Errorf("list cloud objects for verification: %w", err)
		}
		for _, row := range sampleObjects(rows) {
			if err := ctx.Err(); err != nil {
				return err
			}
			_, err := s.clients[target].Head(ctx, row.RelPath)
			if errors.Is(err, ErrNotFound) {
				if err := s.reschedule(ctx, target, row.RelPath, err); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// sampleObjects spreads the probe over the whole sorted set instead of always
// checking the same head of the list.
func sampleObjects(rows []sqlc.CloudDoneObjectsRow) []sqlc.CloudDoneObjectsRow {
	if len(rows) <= verifySample {
		return rows
	}
	stride := len(rows) / verifySample
	sampled := make([]sqlc.CloudDoneObjectsRow, 0, verifySample)
	for i := 0; i < len(rows) && len(sampled) < verifySample; i += stride {
		sampled = append(sampled, rows[i])
	}
	return sampled
}

func timeBackoff(attempts int) time.Duration {
	delay := 30 * time.Second
	for i := 1; i < attempts && delay < time.Hour; i++ {
		delay *= 2
	}
	if delay > time.Hour {
		delay = time.Hour
	}
	return delay
}
