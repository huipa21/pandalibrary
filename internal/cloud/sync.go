package cloud

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"pandalibrary/internal/blobstore"
	"pandalibrary/internal/db/sqlc"
)

const (
	// maxAttempts bounds retries before an object is marked failed.
	maxAttempts = 6
	// uploadsPerRun bounds how many objects one target uploads per job run so the
	// maintenance job cannot run unbounded.
	uploadsPerRun = 500
	// maxScanEntries bounds the reconciler walk.
	maxScanEntries = 200000
)

var errLocalGone = errors.New("local object disappeared")

type localObject struct {
	rel  string
	kind string
	sha  string
	size int64
}

// Sync reconciles the local blob tree into the enabled targets and uploads what
// is missing. It is safe to run repeatedly: the queue is keyed by path.
func (s *Service) Sync(ctx context.Context) error {
	targets, err := s.EnabledTargets(ctx)
	if err != nil {
		return err
	}
	if len(targets) == 0 {
		return nil
	}
	if err := s.Resume(ctx); err != nil {
		return err
	}
	if err := s.Reconcile(ctx, targets); err != nil {
		return err
	}
	var wg sync.WaitGroup
	errs := make(chan error, len(targets))
	for _, target := range targets {
		wg.Add(1)
		go func(target string) {
			defer wg.Done()
			if err := s.drainTarget(ctx, target); err != nil {
				errs <- err
				return
			}
			if err := s.pruneSnapshots(ctx, target); err != nil {
				s.logger.WarnContext(ctx, "prune cloud database snapshots", "target", target, "error", err)
			}
		}(target)
	}
	wg.Wait()
	close(errs)
	return <-errs
}

// Resume requeues uploads interrupted by a previous shutdown.
func (s *Service) Resume(ctx context.Context) error {
	if !s.Configured() {
		return nil
	}
	if err := sqlc.New(s.writer).CloudResetUploading(ctx); err != nil {
		return fmt.Errorf("resume cloud uploads: %w", err)
	}
	return nil
}

// Reconcile enqueues every local blob the targets do not know about yet.
func (s *Service) Reconcile(ctx context.Context, targets []string) error {
	objects, snapshots, err := s.collect(ctx)
	if err != nil {
		return err
	}
	for _, target := range targets {
		existing, err := sqlc.New(s.reader).CloudExistingPaths(ctx, target)
		if err != nil {
			return fmt.Errorf("list cloud objects: %w", err)
		}
		known := make(map[string]struct{}, len(existing))
		for _, rel := range existing {
			known[rel] = struct{}{}
		}
		now := s.now().UnixMilli()
		queries := sqlc.New(s.writer)
		for _, object := range objects {
			if err := ctx.Err(); err != nil {
				return err
			}
			if _, ok := known[object.rel]; ok {
				continue
			}
			if err := queries.CloudEnqueueObject(ctx, sqlc.CloudEnqueueObjectParams{
				Target: target, RelPath: object.rel, Kind: object.kind, Sha256: object.sha,
				SizeBytes: object.size, UpdatedAt: now,
			}); err != nil {
				return fmt.Errorf("enqueue cloud object: %w", err)
			}
		}
		for _, name := range snapshots {
			rel := path.Join("backups", name)
			if _, ok := known[rel]; ok {
				continue
			}
			absolute := filepath.Join(s.dataDir, "backups", name)
			sha, size, err := hashFile(absolute)
			if err != nil {
				s.logger.WarnContext(ctx, "hash database snapshot for cloud backup", "file", name, "error", err)
				continue
			}
			if err := queries.CloudEnqueueObject(ctx, sqlc.CloudEnqueueObjectParams{
				Target: target, RelPath: rel, Kind: "db", Sha256: sha,
				SizeBytes: size, UpdatedAt: now,
			}); err != nil {
				return fmt.Errorf("enqueue cloud snapshot: %w", err)
			}
		}
	}
	return nil
}

// collect walks the managed blob directories and returns the newest database
// snapshots. Thumbnails and comment images are included so a restore is complete.
func (s *Service) collect(ctx context.Context) ([]localObject, []string, error) {
	objects := make([]localObject, 0, 1024)
	scanned := 0
	for _, dir := range []string{"files", "covers", "assets"} {
		root := filepath.Join(s.dataDir, dir)
		if _, err := os.Stat(root); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		err := fs.WalkDir(os.DirFS(root), ".", func(name string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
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
			rel := path.Join(dir, name)
			kind, hash, ok := classify(rel)
			if !ok {
				return nil
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			if info.Size() <= 0 {
				return nil
			}
			objects = append(objects, localObject{rel: rel, kind: kind, sha: hash, size: info.Size()})
			return nil
		})
		if err != nil && !errors.Is(err, fs.SkipAll) {
			return nil, nil, fmt.Errorf("scan %s: %w", dir, err)
		}
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
	}
	snapshots := make([]string, 0, s.dbSnapshots)
	entries, err := os.ReadDir(filepath.Join(s.dataDir, "backups"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, nil, fmt.Errorf("list backups: %w", err)
	}
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !isDBSnapshot(entry.Name()) {
			continue
		}
		snapshots = append(snapshots, entry.Name())
	}
	sort.Sort(sort.Reverse(sort.StringSlice(snapshots)))
	if len(snapshots) > s.dbSnapshots {
		snapshots = snapshots[:s.dbSnapshots]
	}
	return objects, snapshots, nil
}

// classify maps a data-dir-relative path to an object kind and its content hash.
func classify(rel string) (kind, hash string, ok bool) {
	parts := strings.Split(rel, "/")
	if len(parts) != 3 || len(parts[1]) != 2 {
		return "", "", false
	}
	name := parts[2]
	switch parts[0] {
	case "files":
		extension := path.Ext(name)
		if extension == "" {
			return "", "", false
		}
		digest := strings.TrimSuffix(name, extension)
		if !blobstore.ValidHash(digest) || digest[:2] != parts[1] {
			return "", "", false
		}
		if _, err := blobstore.ContentType(strings.TrimPrefix(extension, ".")); err != nil {
			return "", "", false
		}
		return "book", digest, true
	case "covers":
		if path.Ext(name) != ".jpg" {
			return "", "", false
		}
		digest := strings.TrimSuffix(strings.TrimSuffix(name, ".jpg"), "-w400")
		if !blobstore.ValidHash(digest) || digest[:2] != parts[1] {
			return "", "", false
		}
		return "cover", digest, true
	case "assets":
		extension := path.Ext(name)
		digest := strings.TrimSuffix(name, extension)
		if !blobstore.ValidHash(digest) || digest[:2] != parts[1] {
			return "", "", false
		}
		switch extension {
		case ".png", ".jpg", ".webp":
			return "asset", digest, true
		}
	}
	return "", "", false
}

// isDBSnapshot matches the scheduled maintenance database snapshot names.
func isDBSnapshot(name string) bool {
	if !strings.HasPrefix(name, "maintenance-") || !strings.HasSuffix(name, ".db") {
		return false
	}
	parts := strings.Split(strings.TrimSuffix(strings.TrimPrefix(name, "maintenance-"), ".db"), "-")
	return len(parts) == 2 && len(parts[1]) == 16
}

func hashFile(name string) (string, int64, error) {
	file, err := os.Open(name) // #nosec G304 -- callers pass names from the data directory
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = file.Close() }()
	hash := sha256.New()
	size, err := io.Copy(hash, file)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(hash.Sum(nil)), size, nil
}

func (s *Service) drainTarget(ctx context.Context, target string) error {
	var wg sync.WaitGroup
	errs := make(chan error, s.concurrency)
	for i := 0; i < s.concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := s.drainWorker(ctx, target); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	return <-errs
}

func (s *Service) drainWorker(ctx context.Context, target string) error {
	queries := sqlc.New(s.writer)
	for uploaded := 0; uploaded < uploadsPerRun; uploaded++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		row, err := queries.CloudNextPending(ctx, target)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("claim cloud upload: %w", err)
		}
		claimed, err := queries.CloudMarkUploading(ctx, sqlc.CloudMarkUploadingParams{
			UpdatedAt: s.now().UnixMilli(), Target: target, RelPath: row.RelPath,
		})
		if err != nil {
			return fmt.Errorf("claim cloud upload: %w", err)
		}
		if claimed == 0 {
			continue
		}
		if err := s.uploadOne(ctx, target, row); err != nil {
			if errors.Is(err, errLocalGone) {
				if deleteErr := queries.CloudDeleteObject(ctx, sqlc.CloudDeleteObjectParams{
					Target: target, RelPath: row.RelPath,
				}); deleteErr != nil {
					return fmt.Errorf("drop stale cloud object: %w", deleteErr)
				}
				continue
			}
			s.logger.WarnContext(ctx, "cloud upload failed",
				"target", target, "path", row.RelPath, "attempt", row.Attempts+1, "error", err)
			if err := s.recordFailure(ctx, target, row, err); err != nil {
				return err
			}
			continue
		}
		now := s.now().UnixMilli()
		if err := queries.CloudMarkDone(ctx, sqlc.CloudMarkDoneParams{
			UpdatedAt: now, UploadedAt: sql.NullInt64{Int64: now, Valid: true},
			Target: target, RelPath: row.RelPath,
		}); err != nil {
			return fmt.Errorf("record cloud upload: %w", err)
		}
	}
	return nil
}

func (s *Service) uploadOne(ctx context.Context, target string, row sqlc.CloudNextPendingRow) error {
	if limit := s.limits[target]; limit > 0 && row.SizeBytes > limit {
		return ErrTooLarge
	}
	if row.SizeBytes <= 0 {
		return errEmptyObject
	}
	file, err := os.OpenInRoot(s.dataDir, row.RelPath)
	if errors.Is(err, fs.ErrNotExist) {
		return errLocalGone
	}
	if err != nil {
		return fmt.Errorf("open local object: %w", err)
	}
	defer func() { _ = file.Close() }()
	bridge := s.clients[target]
	if err := bridge.Put(ctx, row.RelPath, file, row.SizeBytes); err != nil {
		return err
	}
	size, err := bridge.Head(ctx, row.RelPath)
	if errors.Is(err, ErrHeadUnsupported) {
		return nil
	}
	if err != nil {
		return err
	}
	if size != row.SizeBytes {
		_ = bridge.Delete(ctx, row.RelPath)
		return fmt.Errorf("uploaded size %d differs from local size %d", size, row.SizeBytes)
	}
	return nil
}

// recordFailure applies exponential backoff and gives up after maxAttempts. The
// bookkeeping survives a cancelled job so a cut-off upload is not left
// "uploading" forever.
func (s *Service) recordFailure(ctx context.Context, target string, row sqlc.CloudNextPendingRow, cause error) error {
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	queries := sqlc.New(s.writer)
	message := cause.Error()
	if len(message) > 500 {
		message = message[:500]
	}
	if errors.Is(cause, ErrTooLarge) {
		return queries.CloudMarkUnsupported(writeCtx, sqlc.CloudMarkUnsupportedParams{
			Error: sql.NullString{String: message, Valid: true}, UpdatedAt: s.now().UnixMilli(),
			Target: target, RelPath: row.RelPath,
		})
	}
	attempts := row.Attempts + 1
	if attempts >= maxAttempts {
		return queries.CloudMarkFailed(writeCtx, sqlc.CloudMarkFailedParams{
			Error: sql.NullString{String: message, Valid: true}, UpdatedAt: s.now().UnixMilli(),
			Target: target, RelPath: row.RelPath,
		})
	}
	delay := timeBackoff(int(attempts))
	return queries.CloudReschedule(writeCtx, sqlc.CloudRescheduleParams{
		Error: sql.NullString{String: message, Valid: true}, UpdatedAt: s.now().Add(delay).UnixMilli(),
		Target: target, RelPath: row.RelPath,
	})
}

// pruneSnapshots keeps only the newest database snapshots on the target.
func (s *Service) pruneSnapshots(ctx context.Context, target string) error {
	rows, err := sqlc.New(s.reader).CloudDbSnapshots(ctx, target)
	if err != nil {
		return fmt.Errorf("list cloud snapshots: %w", err)
	}
	if len(rows) <= s.dbSnapshots {
		return nil
	}
	queries := sqlc.New(s.writer)
	for _, row := range rows[s.dbSnapshots:] {
		if err := s.clients[target].Delete(ctx, row.RelPath); err != nil {
			return err
		}
		if err := queries.CloudDeleteObject(ctx, sqlc.CloudDeleteObjectParams{
			Target: target, RelPath: row.RelPath,
		}); err != nil {
			return fmt.Errorf("drop pruned snapshot: %w", err)
		}
	}
	return nil
}
