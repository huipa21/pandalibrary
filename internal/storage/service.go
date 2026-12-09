package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"pandalibrary/internal/db/sqlc"
)

const (
	maxLimitsBooks  = 1_000_000
	maxLimitsFiles  = 1_000_000
	maxLimitsBytes  = 1 << 50
	diskWalkTimeout = 10 * time.Second
)

var diskDirectories = []string{"files", "covers", "assets", "bookheap", "tmp"}

// Service reports storage usage and enforces the private-shelf quota.
type Service struct {
	writer  *sql.DB
	reader  *sql.DB
	dataDir string
	now     func() time.Time
}

// NewService validates its dependencies and returns a storage service.
func NewService(writer, reader *sql.DB, dataDir string) (*Service, error) {
	if writer == nil || reader == nil {
		return nil, errors.New("storage requires writer and reader databases")
	}
	return &Service{writer: writer, reader: reader, dataDir: dataDir, now: time.Now}, nil
}

// GetLimits returns the configured limits, falling back to defaults for missing,
// malformed, or unsupported values.
func (s *Service) GetLimits(ctx context.Context) (Limits, error) {
	return readLimits(ctx, sqlc.New(s.reader))
}

// readLimits shares the tolerant settings decoder between the read API and the
// quota checks that run inside a transaction.
func readLimits(ctx context.Context, queries *sqlc.Queries) (Limits, error) {
	raw, err := queries.StorageLimitsSetting(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultLimits(), nil
	}
	if err != nil {
		return Limits{}, fmt.Errorf("read storage limits: %w", err)
	}
	var limits Limits
	if err := json.Unmarshal([]byte(raw), &limits); err != nil {
		return DefaultLimits(), nil
	}
	if limits.Version != LimitsVersion ||
		limits.MaxBooks < 0 || limits.MaxFiles < 0 || limits.MaxBytes < 0 {
		return DefaultLimits(), nil
	}
	limits.Version = LimitsVersion
	return limits, nil
}

// PutLimits stores validated limits when userID is an administrator.
func (s *Service) PutLimits(ctx context.Context, userID int64, limits Limits) (Limits, error) {
	if userID < 1 {
		return Limits{}, ErrForbidden
	}
	queries := sqlc.New(s.writer)
	role, err := queries.StorageUserRole(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return Limits{}, ErrForbidden
	}
	if err != nil {
		return Limits{}, fmt.Errorf("read user role: %w", err)
	}
	if role != "admin" {
		return Limits{}, ErrForbidden
	}
	if err := validateLimits(limits); err != nil {
		return Limits{}, err
	}
	limits.Version = LimitsVersion
	encoded, err := json.Marshal(limits)
	if err != nil {
		return Limits{}, fmt.Errorf("encode storage limits: %w", err)
	}
	if err := queries.StorageReplaceLimits(ctx, sqlc.StorageReplaceLimitsParams{
		Value:     string(encoded),
		UpdatedAt: s.now().UnixMilli(),
	}); err != nil {
		return Limits{}, fmt.Errorf("write storage limits: %w", err)
	}
	return limits, nil
}

func validateLimits(limits Limits) error {
	switch {
	case limits.Version < 0:
		return fmt.Errorf("%w: version must not be negative", ErrInvalidLimits)
	case limits.MaxBooks < 0:
		return fmt.Errorf("%w: max_books must not be negative", ErrInvalidLimits)
	case limits.MaxBooks > maxLimitsBooks:
		return fmt.Errorf("%w: max_books must not exceed %d", ErrInvalidLimits, maxLimitsBooks)
	case limits.MaxFiles < 0:
		return fmt.Errorf("%w: max_files must not be negative", ErrInvalidLimits)
	case limits.MaxFiles > maxLimitsFiles:
		return fmt.Errorf("%w: max_files must not exceed %d", ErrInvalidLimits, maxLimitsFiles)
	case limits.MaxBytes < 0:
		return fmt.Errorf("%w: max_bytes must not be negative", ErrInvalidLimits)
	case limits.MaxBytes > maxLimitsBytes:
		return fmt.Errorf("%w: max_bytes must not exceed %d", ErrInvalidLimits, maxLimitsBytes)
	}
	return nil
}

// Report returns the administrator storage overview.
func (s *Service) Report(ctx context.Context) (Report, error) {
	queries := sqlc.New(s.reader)
	libraryRows, err := queries.StorageLibraryUsage(ctx)
	if err != nil {
		return Report{}, fmt.Errorf("read library storage usage: %w", err)
	}
	libraries := make([]LibraryUsage, 0, len(libraryRows))
	index := make(map[int64]int, len(libraryRows))
	for _, row := range libraryRows {
		library := LibraryUsage{
			ID:           row.ID,
			Name:         row.Name,
			Kind:         row.Kind,
			Books:        row.Books,
			Files:        row.Files,
			Bytes:        row.Bytes,
			TrashedBooks: row.TrashedBooks,
			TrashedFiles: row.TrashedFiles,
			TrashedBytes: row.TrashedBytes,
			Formats:      []FormatUsage{},
		}
		if row.PersonalOwnerID.Valid {
			ownerID := row.PersonalOwnerID.Int64
			library.OwnerID = &ownerID
		}
		if row.OwnerUsername.Valid {
			username := row.OwnerUsername.String
			library.OwnerUsername = &username
		}
		index[row.ID] = len(libraries)
		libraries = append(libraries, library)
	}
	formatRows, err := queries.StorageLibraryFormats(ctx)
	if err != nil {
		return Report{}, fmt.Errorf("read library format usage: %w", err)
	}
	for _, row := range formatRows {
		position, ok := index[row.LibraryID]
		if !ok {
			continue
		}
		libraries[position].Formats = append(libraries[position].Formats, FormatUsage{
			Format: row.Format,
			Files:  row.Files,
			Bytes:  row.Bytes,
		})
	}
	totalsRow, err := queries.StorageTotals(ctx)
	if err != nil {
		return Report{}, fmt.Errorf("read storage totals: %w", err)
	}
	heapRow, err := queries.StorageHeapUsage(ctx)
	if err != nil {
		return Report{}, fmt.Errorf("read bookheap usage: %w", err)
	}
	privateRows, err := queries.StoragePrivateHeap(ctx)
	if err != nil {
		return Report{}, fmt.Errorf("read private bookheap usage: %w", err)
	}
	privateHeap := make([]PrivateHeapUsage, 0, len(privateRows))
	for _, row := range privateRows {
		if !row.UserID.Valid {
			continue
		}
		username := row.Username
		if username == "" {
			username = "#" + strconv.FormatInt(row.UserID.Int64, 10)
		}
		privateHeap = append(privateHeap, PrivateHeapUsage{
			UserID:   row.UserID.Int64,
			Username: username,
			Items:    row.Items,
			Bytes:    row.Bytes,
		})
	}
	return Report{
		Libraries: libraries,
		Totals: Totals{
			Libraries:     totalsRow.Libraries,
			Books:         totalsRow.Books,
			Files:         totalsRow.Files,
			Bytes:         totalsRow.Bytes,
			PhysicalBytes: totalsRow.PhysicalBytes,
			TrashedBooks:  totalsRow.TrashedBooks,
			TrashedFiles:  totalsRow.TrashedFiles,
			TrashedBytes:  totalsRow.TrashedBytes,
			StagingFiles:  totalsRow.StagingFiles,
			StagingBytes:  totalsRow.StagingBytes,
		},
		PublicHeap: HeapUsage{
			Items: heapRow.PublicItems,
			Bytes: heapRow.PublicBytes,
		},
		PrivateHeap: privateHeap,
		Disk:        s.diskUsage(ctx),
	}, nil
}

// diskUsage walks the managed data directories. It returns nil when the
// directories are absent, unreadable, or the walk runs out of time; a partial
// disk figure must never block the rest of the report.
func (s *Service) diskUsage(ctx context.Context) *DiskUsage {
	if s.dataDir == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, diskWalkTimeout)
	defer cancel()
	var usage DiskUsage
	found := false
	for _, name := range diskDirectories {
		root := filepath.Join(s.dataDir, name)
		info, err := os.Lstat(root)
		if err != nil || !info.IsDir() {
			continue
		}
		found = true
		walkErr := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				if path == root {
					return walkErr
				}
				return nil
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if entry.IsDir() || !entry.Type().IsRegular() {
				return nil
			}
			info, err := entry.Info()
			if err != nil {
				return nil
			}
			usage.Files++
			usage.Bytes += info.Size()
			return nil
		})
		if walkErr != nil {
			return nil
		}
	}
	if !found {
		return nil
	}
	return &usage
}
