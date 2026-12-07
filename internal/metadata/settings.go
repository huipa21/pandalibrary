package metadata

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"pandalibrary/internal/catalog"
	"pandalibrary/internal/db/sqlc"
)

// metadataSettingsHash identifies a settings snapshot in the in-memory check
// cache. It is the hex-encoded SHA-256 of the settings JSON, recomputed on every
// successful UpdateSettings write.
func metadataSettingsHash(settings MetadataSettings) string {
	data, err := json.Marshal(settings)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// coverHostPattern accepts a plain hostname only: no scheme, port, path,
// wildcard, whitespace, or credentials.
var coverHostPattern = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?$`)

func validCoverHost(host string) bool {
	return host != "" && !strings.Contains(host, "..") && coverHostPattern.MatchString(host)
}

// validateMetadataSettings enforces the public settings contract. It is kept as
// a package-level helper (not a method) so it cannot clash with the shared
// MetadataSettings type owned by the provider-side worker.
func validateMetadataSettings(settings MetadataSettings) error {
	if settings.Version != 1 {
		return fmt.Errorf("%w: unsupported settings version", ErrInvalid)
	}
	if settings.Proxy != "" {
		u, err := url.Parse(settings.Proxy)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") ||
			u.Host == "" || u.User != nil || u.Fragment != "" {
			return fmt.Errorf("%w: proxy must be an http(s) URL without credentials", ErrInvalid)
		}
	}
	for provider, hosts := range settings.CoverHosts {
		if _, ok := providerOrigins[provider]; !ok {
			return fmt.Errorf("%w: unknown cover host provider %q", ErrInvalid, provider)
		}
		for _, host := range hosts {
			if !validCoverHost(host) {
				return fmt.Errorf("%w: invalid cover host %q", ErrInvalid, host)
			}
		}
	}
	return nil
}

// Settings returns the effective metadata settings. A missing row or a value
// that cannot be decoded falls back to the built-in defaults.
func (s *Service) Settings(ctx context.Context) (MetadataSettings, error) {
	var value string
	err := s.reader.QueryRowContext(ctx,
		`SELECT value FROM server_settings WHERE key = ?`, MetadataSettingsKey,
	).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultMetadataSettings(), nil
	}
	if err != nil {
		return MetadataSettings{}, fmt.Errorf("read metadata settings: %w", err)
	}
	var settings MetadataSettings
	if json.Unmarshal([]byte(value), &settings) != nil {
		return DefaultMetadataSettings(), nil
	}
	if settings.CoverHosts == nil {
		settings.CoverHosts = map[string][]string{}
	}
	if err := validateMetadataSettings(settings); err != nil {
		return DefaultMetadataSettings(), nil
	}
	return settings, nil
}

// UpdateSettings validates and replaces the global metadata settings, then
// invalidates provider lookups, the in-memory check cache, and the cover cache.
// All three SQL values are bound with ? placeholders.
func (s *Service) UpdateSettings(ctx context.Context, viewer catalog.Viewer, settings MetadataSettings) (MetadataSettings, error) {
	if err := admin(viewer); err != nil {
		return MetadataSettings{}, err
	}
	settings.Version = 1
	if settings.CoverHosts == nil {
		settings.CoverHosts = map[string][]string{}
	}
	if err := validateMetadataSettings(settings); err != nil {
		return MetadataSettings{}, err
	}
	encoded, err := json.Marshal(settings)
	if err != nil {
		return MetadataSettings{}, fmt.Errorf("encode metadata settings: %w", err)
	}
	if _, err := s.writer.ExecContext(ctx, `
		INSERT INTO server_settings (key, value, updated_at)
		VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at
	`, MetadataSettingsKey, string(encoded), s.now().UnixMilli()); err != nil {
		return MetadataSettings{}, fmt.Errorf("write metadata settings: %w", err)
	}
	q := sqlc.New(s.writer)
	for name := range providerOrigins {
		if err := q.MetadataClearProviderCache(ctx, name); err != nil {
			return MetadataSettings{}, fmt.Errorf("clear %s provider cache: %w", name, err)
		}
	}
	s.bumpSettings(settings)
	resetCoverCache()
	return settings, nil
}
