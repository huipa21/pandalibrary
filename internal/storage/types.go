// Package storage reports library disk usage and enforces private-shelf quotas.
// It depends only on database/sql and the generated sqlc queries so catalog,
// importer and bookheap can each depend on it without an import cycle.
package storage

import (
	"errors"
	"fmt"
)

const (
	// LimitsSettingsKey is the server_settings row holding the private-shelf limits.
	LimitsSettingsKey = "storage.private_limits.v1"
	// LimitsVersion is the schema version written with every limits value.
	LimitsVersion = 1
)

var (
	// ErrForbidden reports that the caller may not change storage settings.
	ErrForbidden = errors.New("administrator access required")
	// ErrInvalidLimits reports a limits value outside the supported range.
	ErrInvalidLimits = errors.New("invalid storage limits")
)

// Limits holds the global private-shelf quota. Zero means unlimited.
type Limits struct {
	Version  int   `json:"version"`
	MaxBooks int64 `json:"max_books"`
	MaxFiles int64 `json:"max_files"`
	MaxBytes int64 `json:"max_bytes"`
}

// DefaultLimits returns the limits used when nothing has been configured:
// 100 books, unlimited files and 1 GiB.
func DefaultLimits() Limits {
	return Limits{Version: LimitsVersion, MaxBooks: 100, MaxFiles: 0, MaxBytes: 1 << 30}
}

// QuotaError reports a private-shelf limit that an operation would exceed.
type QuotaError struct {
	Resource  string
	Limit     int64
	Used      int64
	Requested int64
}

func (e *QuotaError) Error() string {
	return fmt.Sprintf("private shelf quota exceeded: %s limit %d, used %d, requested %d",
		e.Resource, e.Limit, e.Used, e.Requested)
}

// QuotaExceeded exposes the failure without importing this package. HTTP layers
// map books to 409 and files/bytes to 413.
func (e *QuotaError) QuotaExceeded() (resource string, limit, used, requested int64) {
	return e.Resource, e.Limit, e.Used, e.Requested
}

// Usage is one account's private-shelf footprint. Books, Files and Bytes include
// trashed rows; Trashed* is the subset still in the trash. Staging* counts
// private bookheap uploads, which already occupy disk. Total* add staging to the
// committed totals.
type Usage struct {
	Books        int64 `json:"books"`
	Files        int64 `json:"files"`
	Bytes        int64 `json:"bytes"`
	TrashedBooks int64 `json:"trashed_books"`
	TrashedFiles int64 `json:"trashed_files"`
	TrashedBytes int64 `json:"trashed_bytes"`
	StagingFiles int64 `json:"staging_files"`
	StagingBytes int64 `json:"staging_bytes"`
	TotalFiles   int64 `json:"total_files"`
	TotalBytes   int64 `json:"total_bytes"`
}

// FormatUsage is one file format's share of a library.
type FormatUsage struct {
	Format string `json:"format"`
	Files  int64  `json:"files"`
	Bytes  int64  `json:"bytes"`
}

// LibraryUsage is one library's aggregate usage. Private libraries expose the
// owner's username but never book titles or file names.
type LibraryUsage struct {
	ID            int64         `json:"id"`
	Name          string        `json:"name"`
	Kind          string        `json:"kind"`
	OwnerID       *int64        `json:"owner_id"`
	OwnerUsername *string       `json:"owner_username"`
	Books         int64         `json:"books"`
	Files         int64         `json:"files"`
	Bytes         int64         `json:"bytes"`
	TrashedBooks  int64         `json:"trashed_books"`
	TrashedFiles  int64         `json:"trashed_files"`
	TrashedBytes  int64         `json:"trashed_bytes"`
	Formats       []FormatUsage `json:"formats"`
}

// HeapUsage is one bookheap's item count and logical size.
type HeapUsage struct {
	Items int64 `json:"items"`
	Bytes int64 `json:"bytes"`
}

// PrivateHeapUsage is one user's private bookheap footprint.
type PrivateHeapUsage struct {
	UserID   int64  `json:"user_id"`
	Username string `json:"username"`
	Items    int64  `json:"items"`
	Bytes    int64  `json:"bytes"`
}

// Totals aggregates every live library.
type Totals struct {
	Libraries     int64 `json:"libraries"`
	Books         int64 `json:"books"`
	Files         int64 `json:"files"`
	Bytes         int64 `json:"bytes"`
	PhysicalBytes int64 `json:"physical_bytes"`
	TrashedBooks  int64 `json:"trashed_books"`
	TrashedFiles  int64 `json:"trashed_files"`
	TrashedBytes  int64 `json:"trashed_bytes"`
	StagingFiles  int64 `json:"staging_files"`
	StagingBytes  int64 `json:"staging_bytes"`
}

// DiskUsage is the physical size of the managed data directories.
type DiskUsage struct {
	Files int64 `json:"files"`
	Bytes int64 `json:"bytes"`
}

// Report is the administrator storage overview.
type Report struct {
	Libraries   []LibraryUsage     `json:"libraries"`
	Totals      Totals             `json:"totals"`
	PublicHeap  HeapUsage          `json:"public_heap"`
	PrivateHeap []PrivateHeapUsage `json:"private_heap"`
	Disk        *DiskUsage         `json:"disk"`
}
