package display

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

const (
	// CoverSettingsKey is the server_settings key holding the book cover defaults.
	CoverSettingsKey = "book_cover.defaults.v1"
	// CoverCurrentVersion is the schema version written by this package.
	CoverCurrentVersion = 1

	minCoverSize    = 100
	maxCoverSize    = 280
	maxCoverSpacing = 48
)

var (
	// ErrInvalidCoverDefaults marks cover settings rejected by validation.
	ErrInvalidCoverDefaults = errors.New("invalid book cover defaults")
	// ErrCorruptCoverDefaults marks a stored cover value that can no longer be interpreted.
	ErrCorruptCoverDefaults = errors.New("stored book cover defaults are invalid")
)

// CoverSize describes one responsive breakpoint for book cover tiles.
type CoverSize struct {
	Size    int `json:"size"`
	Spacing int `json:"spacing"`
}

// CoverDefaults are the global cover sizes consumed by the public web application.
type CoverDefaults struct {
	Version     int       `json:"version"`
	Phone       CoverSize `json:"phone"`
	Tablet      CoverSize `json:"tablet"`
	SmallScreen CoverSize `json:"small_screen"`
	LargeScreen CoverSize `json:"large_screen"`
}

// DefaultCoverDefaults is the book cover layout before an administrator changes it.
var DefaultCoverDefaults = CoverDefaults{
	Version:     CoverCurrentVersion,
	Phone:       CoverSize{Size: 120, Spacing: 8},
	Tablet:      CoverSize{Size: 160, Spacing: 12},
	SmallScreen: CoverSize{Size: 208, Spacing: 20},
	LargeScreen: CoverSize{Size: 240, Spacing: 24},
}

// CoverService reads and writes global book cover defaults.
type CoverService struct {
	writer *sql.DB
	reader *sql.DB
	now    func() time.Time
}

// NewCoverService constructs a book cover defaults service.
func NewCoverService(writer, reader *sql.DB) (*CoverService, error) {
	if writer == nil || reader == nil {
		return nil, errors.New("book cover service requires writer and reader databases")
	}
	return &CoverService{writer: writer, reader: reader, now: time.Now}, nil
}

// Get returns the global cover defaults, or DefaultCoverDefaults when none have been saved.
func (s *CoverService) Get(ctx context.Context) (CoverDefaults, error) {
	var value string
	err := s.reader.QueryRowContext(ctx,
		`SELECT value FROM server_settings WHERE key = ?`, CoverSettingsKey,
	).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultCoverDefaults, nil
	}
	if err != nil {
		return CoverDefaults{}, fmt.Errorf("read book cover defaults: %w", err)
	}
	var settings CoverDefaults
	if err := json.Unmarshal([]byte(value), &settings); err != nil {
		return CoverDefaults{}, fmt.Errorf("%w: stored value is not valid JSON", ErrCorruptCoverDefaults)
	}
	settings = settings.withDefaults()
	if err := settings.Validate(); err != nil {
		return CoverDefaults{}, fmt.Errorf("%w: %v", ErrCorruptCoverDefaults, err)
	}
	return settings, nil
}

// Put validates and replaces the global cover defaults.
func (s *CoverService) Put(ctx context.Context, settings CoverDefaults) (CoverDefaults, error) {
	settings.Version = CoverCurrentVersion
	if err := settings.Validate(); err != nil {
		return CoverDefaults{}, err
	}
	encoded, err := json.Marshal(settings)
	if err != nil {
		return CoverDefaults{}, fmt.Errorf("encode book cover defaults: %w", err)
	}
	if _, err := s.writer.ExecContext(ctx, `
		INSERT INTO server_settings (key, value, updated_at)
		VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at
	`, CoverSettingsKey, string(encoded), s.now().UnixMilli()); err != nil {
		return CoverDefaults{}, fmt.Errorf("write book cover defaults: %w", err)
	}
	return settings, nil
}

func (s CoverDefaults) withDefaults() CoverDefaults {
	if s.Version == 0 {
		s.Version = CoverCurrentVersion
	}
	if s.Phone == (CoverSize{}) {
		s.Phone = DefaultCoverDefaults.Phone
	}
	if s.Tablet == (CoverSize{}) {
		s.Tablet = DefaultCoverDefaults.Tablet
	}
	if s.SmallScreen == (CoverSize{}) {
		s.SmallScreen = DefaultCoverDefaults.SmallScreen
	}
	if s.LargeScreen == (CoverSize{}) {
		s.LargeScreen = DefaultCoverDefaults.LargeScreen
	}
	return s
}

// Validate enforces the public JSON contract for book cover defaults.
func (s CoverDefaults) Validate() error {
	if s.Version != CoverCurrentVersion {
		return coverInvalid("version must be %d", CoverCurrentVersion)
	}
	for _, field := range []struct {
		name  string
		value CoverSize
	}{
		{"phone", s.Phone},
		{"tablet", s.Tablet},
		{"small_screen", s.SmallScreen},
		{"large_screen", s.LargeScreen},
	} {
		if err := validateCoverSize(field.name, field.value); err != nil {
			return err
		}
	}
	return nil
}

func validateCoverSize(field string, value CoverSize) error {
	if value.Size < minCoverSize || value.Size > maxCoverSize {
		return coverInvalid("%s.size must be between %d and %d", field, minCoverSize, maxCoverSize)
	}
	if value.Spacing < 0 || value.Spacing > maxCoverSpacing || value.Spacing%2 != 0 {
		return coverInvalid("%s.spacing must be an even number between 0 and %d", field, maxCoverSpacing)
	}
	return nil
}

func coverInvalid(format string, arguments ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidCoverDefaults, fmt.Sprintf(format, arguments...))
}
