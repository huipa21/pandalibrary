package cloud

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"sort"
	"sync"
	"time"

	"pandalibrary/internal/blobstore"
	"pandalibrary/internal/db/sqlc"
)

// knownTargets lists the two supported slots. The database CHECK constraint uses
// the same names, so an unknown target can never be persisted.
var knownTargets = []string{"baidu", "onedrive"}

// Target is one configured bridge destination.
type Target struct {
	Name     string
	BaseURL  *url.URL
	User     string
	Password string
	MaxBytes int64
}

// Options configures a cloud backup service.
type Options struct {
	Writer      *sql.DB
	Reader      *sql.DB
	Blobs       *blobstore.Store
	DataDir     string
	Targets     []Target
	Concurrency int
	DBSnapshots int
	HotWindow   time.Duration
	EvictAfter  time.Duration
	FetchBlock  time.Duration
	CacheBytes  int64
	TierEnabled bool
	Logger      *slog.Logger
	Now         func() time.Time
}

// Service reconciles local blobs into cloud targets, evicts cold local blobs,
// and fetches them back on demand.
type Service struct {
	writer *sql.DB
	reader *sql.DB
	blobs  *blobstore.Store

	dataDir     string
	clients     map[string]*client
	limits      map[string]int64
	order       []string
	concurrency int
	dbSnapshots int
	hotWindow   time.Duration
	evictAfter  time.Duration
	fetchBlock  time.Duration
	cacheBytes  int64
	tierEnabled bool
	logger      *slog.Logger
	now         func() time.Time

	mu       sync.Mutex
	inflight map[string]*fetchState
}

// New validates the options and builds one HTTP client per target.
func New(opts Options) (*Service, error) {
	if opts.Writer == nil || opts.Reader == nil || opts.Blobs == nil || opts.DataDir == "" || opts.Logger == nil {
		return nil, errors.New("cloud service requires databases, a blob store, a data directory, and a logger")
	}
	if opts.Concurrency < 1 || opts.Concurrency > 8 {
		return nil, errors.New("cloud concurrency must be between 1 and 8")
	}
	service := &Service{
		writer:      opts.Writer,
		reader:      opts.Reader,
		blobs:       opts.Blobs,
		dataDir:     opts.DataDir,
		clients:     make(map[string]*client, len(opts.Targets)),
		limits:      make(map[string]int64, len(opts.Targets)),
		concurrency: opts.Concurrency,
		dbSnapshots: opts.DBSnapshots,
		hotWindow:   opts.HotWindow,
		evictAfter:  opts.EvictAfter,
		fetchBlock:  opts.FetchBlock,
		cacheBytes:  opts.CacheBytes,
		tierEnabled: opts.TierEnabled,
		logger:      opts.Logger,
		now:         opts.Now,
		inflight:    make(map[string]*fetchState),
	}
	if service.now == nil {
		service.now = time.Now
	}
	if service.dbSnapshots < 1 {
		service.dbSnapshots = 5
	}
	seen := make(map[string]bool, len(opts.Targets))
	for _, target := range opts.Targets {
		if target.Name == "" || target.BaseURL == nil {
			return nil, errors.New("cloud target requires a name and a base URL")
		}
		if seen[target.Name] {
			return nil, fmt.Errorf("duplicate cloud target %q", target.Name)
		}
		seen[target.Name] = true
		service.clients[target.Name] = newClient(target.BaseURL, target.User, target.Password)
		service.limits[target.Name] = target.MaxBytes
		service.order = append(service.order, target.Name)
	}
	sort.Strings(service.order)
	return service, nil
}

// Configured reports whether at least one target was configured.
func (s *Service) Configured() bool { return len(s.order) > 0 }

// TierEnabled reports whether cold blobs may be evicted once mirrored.
func (s *Service) TierEnabled() bool { return s.tierEnabled }

// Policy describes the tier windows for the administration view.
type Policy struct {
	TierEnabled bool  `json:"tier_enabled"`
	HotDays     int   `json:"hot_days"`
	EvictDays   int   `json:"evict_days"`
	CacheBytes  int64 `json:"cache_bytes"`
}

// Policy returns the configured tier windows.
func (s *Service) Policy() Policy {
	return Policy{
		TierEnabled: s.tierEnabled,
		HotDays:     int(s.hotWindow / (24 * time.Hour)),
		EvictDays:   int(s.evictAfter / (24 * time.Hour)),
		CacheBytes:  s.cacheBytes,
	}
}

// SnapshotRetention reports how many database snapshots stay in cloud storage.
func (s *Service) SnapshotRetention() int { return s.dbSnapshots }

// Targets returns the configured target names in a stable order.
func (s *Service) Targets() []string { return append([]string(nil), s.order...) }

type backupSettings struct {
	Targets map[string]bool `json:"targets"`
}

// EnabledTargets returns the configured targets the administrator enabled. With
// no stored setting every configured target is enabled.
func (s *Service) EnabledTargets(ctx context.Context) ([]string, error) {
	raw, err := sqlc.New(s.reader).CloudBackupSettings(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return s.Targets(), nil
	}
	if err != nil {
		return nil, fmt.Errorf("load cloud backup settings: %w", err)
	}
	var parsed backupSettings
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return nil, fmt.Errorf("invalid cloud backup settings: %w", err)
	}
	enabled := make([]string, 0, len(s.order))
	for _, name := range s.order {
		if parsed.Targets[name] {
			enabled = append(enabled, name)
		}
	}
	return enabled, nil
}

// SetTargets stores which configured targets are enabled.
func (s *Service) SetTargets(ctx context.Context, requested map[string]bool) error {
	normalized := make(map[string]bool, len(s.order))
	for name, on := range requested {
		if _, ok := s.clients[name]; !ok {
			return fmt.Errorf("%w: target %q is not configured", ErrInvalidRef, name)
		}
		normalized[name] = on
	}
	payload, err := json.Marshal(backupSettings{Targets: normalized})
	if err != nil {
		return fmt.Errorf("encode cloud backup settings: %w", err)
	}
	if err := sqlc.New(s.writer).CloudSaveBackupSettings(ctx, sqlc.CloudSaveBackupSettingsParams{
		Value: string(payload), UpdatedAt: s.now().UnixMilli(),
	}); err != nil {
		return fmt.Errorf("save cloud backup settings: %w", err)
	}
	return nil
}

// Status describes one target slot for the administration view.
type Status struct {
	Target      string `json:"target"`
	Configured  bool   `json:"configured"`
	Enabled     bool   `json:"enabled"`
	Done        int64  `json:"done"`
	Pending     int64  `json:"pending"`
	Uploading   int64  `json:"uploading"`
	Failed      int64  `json:"failed"`
	Unsupported int64  `json:"unsupported"`
	Bytes       int64  `json:"bytes"`
}

// Statuses aggregates the queue per known target slot.
func (s *Service) Statuses(ctx context.Context) ([]Status, error) {
	enabled, err := s.EnabledTargets(ctx)
	if err != nil {
		return nil, err
	}
	enabledSet := make(map[string]bool, len(enabled))
	for _, name := range enabled {
		enabledSet[name] = true
	}
	rows, err := sqlc.New(s.reader).CloudCounts(ctx)
	if err != nil {
		return nil, fmt.Errorf("load cloud queue counts: %w", err)
	}
	index := make(map[string]Status, len(knownTargets))
	for _, name := range knownTargets {
		_, configured := s.clients[name]
		index[name] = Status{Target: name, Configured: configured, Enabled: enabledSet[name]}
	}
	for _, row := range rows {
		status, ok := index[row.Target]
		if !ok {
			continue
		}
		switch row.Status {
		case "done":
			status.Done = row.Objects
			status.Bytes += row.Bytes
		case "pending":
			status.Pending = row.Objects
		case "uploading":
			status.Uploading = row.Objects
		case "failed":
			status.Failed = row.Objects
		case "unsupported":
			status.Unsupported = row.Objects
		}
		index[row.Target] = status
	}
	statuses := make([]Status, 0, len(knownTargets))
	for _, name := range knownTargets {
		status := index[name]
		if !status.Configured && status.Done == 0 && status.Pending == 0 && status.Uploading == 0 &&
			status.Failed == 0 && status.Unsupported == 0 {
			continue
		}
		statuses = append(statuses, status)
	}
	return statuses, nil
}

// RetryFailed requeues every failed upload for one target.
func (s *Service) RetryFailed(ctx context.Context, target string) error {
	if _, ok := s.clients[target]; !ok {
		return fmt.Errorf("%w: target %q is not configured", ErrInvalidRef, target)
	}
	if err := sqlc.New(s.writer).CloudRetryFailed(ctx, sqlc.CloudRetryFailedParams{
		UpdatedAt: s.now().UnixMilli(), Target: target,
	}); err != nil {
		return fmt.Errorf("retry failed cloud uploads: %w", err)
	}
	return nil
}
