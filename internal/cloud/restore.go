package cloud

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"

	"pandalibrary/internal/db/sqlc"
)

// RestoreReport summarises one target restore.
type RestoreReport struct {
	Target   string `json:"target"`
	Restored int    `json:"restored"`
	Skipped  int    `json:"skipped"`
	Failed   int    `json:"failed"`
}

// RestoreTarget downloads every missing object recorded as done for a target.
// It is intended for disaster recovery while the server is stopped; it writes
// through the blob root so paths cannot escape the data directory.
func (s *Service) RestoreTarget(ctx context.Context, target string) (RestoreReport, error) {
	report := RestoreReport{Target: target}
	if _, ok := s.clients[target]; !ok {
		return report, fmt.Errorf("%w: target %q is not configured", ErrInvalidRef, target)
	}
	rows, err := sqlc.New(s.reader).CloudDoneObjects(ctx, target)
	if err != nil {
		return report, fmt.Errorf("list cloud objects: %w", err)
	}
	root, err := os.OpenRoot(s.dataDir)
	if err != nil {
		return report, fmt.Errorf("open data root: %w", err)
	}
	defer func() { _ = root.Close() }()

	for _, row := range rows {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		if _, statErr := root.Lstat(row.RelPath); statErr == nil {
			report.Skipped++
			continue
		} else if !errors.Is(statErr, fs.ErrNotExist) {
			return report, fmt.Errorf("inspect local object: %w", statErr)
		}
		if err := s.restoreOne(ctx, root, target, row); err != nil {
			report.Failed++
			s.logger.WarnContext(ctx, "restore cloud object failed", "target", target, "path", row.RelPath, "error", err)
			continue
		}
		report.Restored++
	}
	return report, nil
}

func (s *Service) restoreOne(ctx context.Context, root *os.Root, target string, row sqlc.CloudDoneObjectsRow) error {
	body, length, err := s.clients[target].Get(ctx, row.RelPath)
	if err != nil {
		return err
	}
	defer func() { _ = body.Close() }()
	if length >= 0 && length != row.SizeBytes {
		return fmt.Errorf("%w: cloud size %d differs from recorded size %d", ErrMismatch, length, row.SizeBytes)
	}
	if err := root.MkdirAll(path.Dir(row.RelPath), 0o750); err != nil {
		return fmt.Errorf("create restore directory: %w", err)
	}
	if err := root.MkdirAll("tmp", 0o750); err != nil {
		return fmt.Errorf("create restore staging directory: %w", err)
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return fmt.Errorf("generate restore staging name: %w", err)
	}
	temporary := path.Join("tmp", "restore-"+hex.EncodeToString(nonce[:]))
	file, err := root.OpenFile(temporary, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("create restore staging file: %w", err)
	}
	// Removing the staging name never touches the published link.
	defer func() { _ = root.Remove(temporary) }()

	digest := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(file, digest), io.LimitReader(body, row.SizeBytes+1))
	if copyErr == nil && written != row.SizeBytes {
		copyErr = fmt.Errorf("%w: restored %d of %d bytes", ErrMismatch, written, row.SizeBytes)
	}
	if copyErr == nil && hex.EncodeToString(digest.Sum(nil)) != row.Sha256 {
		copyErr = fmt.Errorf("%w: restored content digest differs", ErrMismatch)
	}
	if copyErr == nil {
		copyErr = file.Sync()
	}
	if err := errors.Join(copyErr, file.Close()); err != nil {
		return fmt.Errorf("write restored object: %w", err)
	}
	if err := root.Link(temporary, row.RelPath); err != nil {
		return fmt.Errorf("publish restored object: %w", err)
	}
	// The deferred cleanup unlinks the staging name; the published link survives.
	return nil
}
