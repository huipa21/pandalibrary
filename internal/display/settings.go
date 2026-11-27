// Package display stores the site-wide date, time, locale, and time-zone defaults.
package display

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
)

const (
	// SettingsKey is the server_settings key holding the global display defaults.
	SettingsKey = "display.defaults.v1"
	// CurrentVersion is the schema version written by this package.
	CurrentVersion = 1
	// Auto tells the browser to resolve the value locally.
	Auto = "auto"

	maxTimeZoneLength = 255
	maxPatternLength  = 64
)

var (
	// ErrInvalid marks settings rejected by validation.
	ErrInvalid = errors.New("invalid display settings")
	// ErrCorrupt marks a stored value that can no longer be interpreted.
	ErrCorrupt = errors.New("stored display settings are invalid")

	datePresets = map[string]struct{}{
		"iso": {}, "short": {}, "medium": {}, "long": {}, "full": {},
	}
	timePresets = map[string]struct{}{
		"short": {}, "12h": {}, "12h_seconds": {}, "24h": {}, "24h_seconds": {},
	}
	formatLocales = map[string]struct{}{
		"en-US": {}, "en-GB": {}, "zh-CN": {}, "zh-TW": {},
	}
)

// Format describes a preset or a custom Excel-style pattern.
type Format struct {
	Kind    string `json:"kind"`
	ID      string `json:"id,omitempty"`
	Pattern string `json:"pattern,omitempty"`
}

// Settings are the global defaults consumed by the public web application.
type Settings struct {
	Version      int    `json:"version"`
	TimeZone     string `json:"time_zone"`
	FormatLocale string `json:"format_locale"`
	DateFormat   Format `json:"date_format"`
	TimeFormat   Format `json:"time_format"`
}

// DefaultSettings is the site default before an administrator changes it.
var DefaultSettings = Settings{
	Version:      CurrentVersion,
	TimeZone:     Auto,
	FormatLocale: Auto,
	DateFormat:   Format{Kind: "preset", ID: "medium"},
	TimeFormat:   Format{Kind: "preset", ID: "short"},
}

// Service reads and writes global display defaults.
type Service struct {
	writer *sql.DB
	reader *sql.DB
	now    func() time.Time
}

// NewService constructs a display settings service.
func NewService(writer, reader *sql.DB) (*Service, error) {
	if writer == nil || reader == nil {
		return nil, errors.New("display service requires writer and reader databases")
	}
	return &Service{writer: writer, reader: reader, now: time.Now}, nil
}

// Get returns the global defaults, or DefaultSettings when none have been saved.
func (s *Service) Get(ctx context.Context) (Settings, error) {
	var value string
	err := s.reader.QueryRowContext(ctx,
		`SELECT value FROM server_settings WHERE key = ?`, SettingsKey,
	).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultSettings, nil
	}
	if err != nil {
		return Settings{}, fmt.Errorf("read display settings: %w", err)
	}
	var settings Settings
	if err := json.Unmarshal([]byte(value), &settings); err != nil {
		return Settings{}, fmt.Errorf("%w: stored value is not valid JSON", ErrCorrupt)
	}
	settings = settings.withDefaults()
	if err := settings.Validate(); err != nil {
		return Settings{}, fmt.Errorf("%w: %v", ErrCorrupt, err)
	}
	return settings, nil
}

// Put validates and replaces the global defaults.
func (s *Service) Put(ctx context.Context, settings Settings) (Settings, error) {
	settings.Version = CurrentVersion
	if err := settings.Validate(); err != nil {
		return Settings{}, err
	}
	encoded, err := json.Marshal(settings)
	if err != nil {
		return Settings{}, fmt.Errorf("encode display settings: %w", err)
	}
	if _, err := s.writer.ExecContext(ctx, `
		INSERT INTO server_settings (key, value, updated_at)
		VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at
	`, SettingsKey, string(encoded), s.now().UnixMilli()); err != nil {
		return Settings{}, fmt.Errorf("write display settings: %w", err)
	}
	return settings, nil
}

func (s Settings) withDefaults() Settings {
	if s.Version == 0 {
		s.Version = CurrentVersion
	}
	if s.TimeZone == "" {
		s.TimeZone = DefaultSettings.TimeZone
	}
	if s.FormatLocale == "" {
		s.FormatLocale = DefaultSettings.FormatLocale
	}
	if s.DateFormat == (Format{}) {
		s.DateFormat = DefaultSettings.DateFormat
	}
	if s.TimeFormat == (Format{}) {
		s.TimeFormat = DefaultSettings.TimeFormat
	}
	return s
}

// Validate enforces the public JSON contract and Excel-style token rules.
func (s Settings) Validate() error {
	if s.Version != CurrentVersion {
		return invalid("version must be %d", CurrentVersion)
	}
	if err := validateTimeZone(s.TimeZone); err != nil {
		return err
	}
	if s.FormatLocale != Auto {
		if _, ok := formatLocales[s.FormatLocale]; !ok {
			return invalid("format_locale must be auto or a supported locale")
		}
	}
	if err := validateFormat("date_format", s.DateFormat, datePresets, true); err != nil {
		return err
	}
	if err := validateFormat("time_format", s.TimeFormat, timePresets, false); err != nil {
		return err
	}
	return nil
}

func validateTimeZone(value string) error {
	if value == Auto {
		return nil
	}
	if value == "" || value == "Local" || len(value) > maxTimeZoneLength || strings.TrimSpace(value) != value {
		return invalid("time_zone must be auto or an IANA timezone")
	}
	if _, err := time.LoadLocation(value); err != nil {
		return invalid("time_zone must be auto or an IANA timezone")
	}
	return nil
}

func validateFormat(field string, format Format, presets map[string]struct{}, date bool) error {
	switch format.Kind {
	case "preset":
		if format.Pattern != "" {
			return invalid("%s must not mix preset and custom fields", field)
		}
		if _, ok := presets[format.ID]; !ok {
			return invalid("%s has an unsupported preset", field)
		}
		return nil
	case "custom":
		if format.ID != "" {
			return invalid("%s must not mix preset and custom fields", field)
		}
		if err := validatePattern(format.Pattern, date); err != nil {
			return invalid("%s %s", field, err.Error())
		}
		return nil
	default:
		return invalid("%s kind must be preset or custom", field)
	}
}

type patternToken int

const (
	tokenLiteral patternToken = iota
	tokenDate
	tokenAmbiguous
	tokenTime
)

func validatePattern(pattern string, date bool) error {
	if pattern == "" {
		return errors.New("pattern must not be empty")
	}
	if len(pattern) > maxPatternLength {
		return fmt.Errorf("pattern must be at most %d characters", maxPatternLength)
	}
	for _, character := range pattern {
		if unicode.IsControl(character) {
			return errors.New("pattern must not contain control characters")
		}
	}
	hasDate, hasTime, hasAmbiguous, hasAny := false, false, false, false
	for _, token := range scanPattern(pattern) {
		switch token.kind {
		case tokenDate:
			hasDate = true
			hasAny = true
		case tokenTime:
			hasTime = true
			hasAny = true
		case tokenAmbiguous:
			hasAmbiguous = true
			hasAny = true
		}
		if date && token.kind == tokenTime {
			return errors.New("must not contain time tokens")
		}
		if !date && token.kind == tokenDate {
			return errors.New("must not contain date tokens")
		}
	}
	if !hasAny {
		return errors.New("pattern must contain a date or time token")
	}
	if date && !hasDate && !hasAmbiguous {
		return errors.New("pattern must contain a date token")
	}
	if !date && !hasTime && !hasAmbiguous {
		return errors.New("pattern must contain a time token")
	}
	return nil
}

type scannedToken struct {
	kind patternToken
}

func scanPattern(pattern string) []scannedToken {
	var tokens []scannedToken
	for index := 0; index < len(pattern); {
		switch pattern[index] {
		case '"':
			end := strings.IndexByte(pattern[index+1:], '"')
			if end < 0 {
				index = len(pattern)
			} else {
				index += end + 2
			}
		case '\\':
			index += 2
		default:
			token := nextToken(pattern[index:])
			if token == "" {
				index++
				continue
			}
			tokens = append(tokens, scannedToken{kind: classifyToken(token)})
			index += len(token)
		}
	}
	return tokens
}

// nextToken returns the longest Excel token at the start of value.
// Ambiguous m/mm tokens are classified as tokenAmbiguous because they mean
// month in a date pattern and minute in a time pattern.
func nextToken(value string) string {
	for _, token := range []string{
		"AM/PM", "yyyy", "yy", "mmmm", "mmm", "mm", "m", "dddd", "ddd", "dd", "d", "hh", "h", "ss", "s",
	} {
		if len(value) < len(token) {
			continue
		}
		if strings.EqualFold(value[:len(token)], token) {
			return value[:len(token)]
		}
	}
	return ""
}

func classifyToken(token string) patternToken {
	switch strings.ToLower(token) {
	case "yyyy", "yy", "mmmm", "mmm", "dddd", "ddd", "dd", "d":
		return tokenDate
	case "am/pm", "hh", "h", "ss", "s":
		return tokenTime
	case "mm", "m":
		return tokenAmbiguous
	default:
		return tokenLiteral
	}
}

func invalid(format string, arguments ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, arguments...))
}
