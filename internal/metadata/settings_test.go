package metadata

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"pandalibrary/internal/catalog"
	"pandalibrary/internal/covers"
	"pandalibrary/internal/db/sqlc"
)

func TestSettingsDefaultsAndCorruptFallback(t *testing.T) {
	f := newServiceFixture(t)
	ctx := context.Background()
	got, err := f.service.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	def := DefaultMetadataSettings()
	if got.Version != 1 || got.AutoComplete != def.AutoComplete || got.PrefetchCover != def.PrefetchCover ||
		got.Proxy != "" || got.CoverUserAgent != "" || got.CoverReferer != "" || len(got.CoverHosts) != 0 {
		t.Fatalf("defaults = %+v, want %+v", got, def)
	}
	// server_settings has a json_valid CHECK, so store well-formed JSON that is
	// not a decodable settings object (version as a string).
	if _, err := f.db.Writer.ExecContext(ctx,
		`INSERT INTO server_settings (key, value, updated_at) VALUES (?, ?, ?)`,
		MetadataSettingsKey, `{"version":"oops"}`, 1); err != nil {
		t.Fatal(err)
	}
	got, err = f.service.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != 1 || got.AutoComplete != def.AutoComplete || got.PrefetchCover != def.PrefetchCover || len(got.CoverHosts) != 0 {
		t.Fatalf("corrupt fallback = %+v, want defaults", got)
	}
}

func TestUpdateSettingsRejectsInvalidProxyAndCoverHosts(t *testing.T) {
	f := newServiceFixture(t)
	ctx := context.Background()
	cases := []struct {
		name   string
		mutate func(*MetadataSettings)
	}{
		{"proxy scheme", func(s *MetadataSettings) { s.Proxy = "ftp://proxy.example" }},
		{"proxy userinfo", func(s *MetadataSettings) { s.Proxy = "http://user:pass@proxy.example" }},
		{"proxy no host", func(s *MetadataSettings) { s.Proxy = "http://" }},
		{"unknown provider host", func(s *MetadataSettings) {
			s.CoverHosts = map[string][]string{"unknown": {"cdn.example"}}
		}},
		{"host with scheme", func(s *MetadataSettings) {
			s.CoverHosts = map[string][]string{"openlibrary": {"https://cdn.example"}}
		}},
		{"host with path", func(s *MetadataSettings) {
			s.CoverHosts = map[string][]string{"openlibrary": {"cdn.example/covers"}}
		}},
		{"host wildcard", func(s *MetadataSettings) {
			s.CoverHosts = map[string][]string{"openlibrary": {"*.cdn.example"}}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			settings := DefaultMetadataSettings()
			tc.mutate(&settings)
			if _, err := f.service.UpdateSettings(ctx, administrator, settings); !errors.Is(err, ErrInvalid) {
				t.Fatalf("err = %v, want ErrInvalid", err)
			}
		})
	}
	if _, err := f.service.UpdateSettings(ctx, catalog.Viewer{UserID: 2}, DefaultMetadataSettings()); !errors.Is(err, catalog.ErrForbidden) {
		t.Fatalf("non-admin err = %v, want ErrForbidden", err)
	}
}

func TestUpdateSettingsPersistsAndInvalidates(t *testing.T) {
	f := newServiceFixture(t)
	ctx := context.Background()
	resetCoverCache()
	t.Cleanup(resetCoverCache)
	successCandidate := stubCandidate("openlibrary")
	successCandidate.CoverURL = text("https://covers.openlibrary.org/cached.png")
	failureCandidate := stubCandidate("openlibrary")
	failureCandidate.CoverURL = text("https://covers.openlibrary.org/failed.png")
	successKey := coverCacheKey(successCandidate)
	failureKey := coverCacheKey(failureCandidate)
	coverCachePut(successKey, covers.Result{FullSHA256: "cached"}, "")
	coverCachePut(failureKey, covers.Result{}, "cover_upstream_error")
	if _, ok := coverCacheResult(successKey); !ok {
		t.Fatal("fixture success entry was not cached")
	}
	if _, ok := coverCacheGet(failureKey); !ok {
		t.Fatal("fixture failure marker was not cached")
	}
	if err := sqlc.New(f.db.Writer).MetadataUpsertCache(ctx, sqlc.MetadataUpsertCacheParams{
		Provider: "openlibrary", RequestKey: "book:101:seed", Status: 200, SchemaVersion: cacheSchema,
		Response: `{"provider":"openlibrary","candidates":[]}`, FetchedAt: 1, ExpiresAt: 9999999999999,
	}); err != nil {
		t.Fatal(err)
	}
	f.service.settingsMu.Lock()
	f.service.metadataCheckCache[metadataCheckCacheKey{provider: "openlibrary", generation: 0, hash: "stale"}] = SourceCheck{Provider: "openlibrary"}
	f.service.settingsMu.Unlock()

	settings := DefaultMetadataSettings()
	settings.AutoComplete = true
	settings.PrefetchCover = false
	settings.Proxy = "http://127.0.0.1:3128"
	settings.CoverHosts = map[string][]string{"openlibrary": {"covers.openlibrary.org"}}
	saved, err := f.service.UpdateSettings(ctx, administrator, settings)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Version != 1 || !saved.AutoComplete || saved.PrefetchCover {
		t.Fatalf("saved = %+v", saved)
	}
	got, err := f.service.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !got.AutoComplete || got.PrefetchCover || got.Proxy != settings.Proxy ||
		got.CoverHosts["openlibrary"][0] != "covers.openlibrary.org" {
		t.Fatalf("round trip = %+v", got)
	}
	var stored string
	if err := f.db.Reader.QueryRowContext(ctx,
		`SELECT value FROM server_settings WHERE key = ?`, MetadataSettingsKey,
	).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	var decoded MetadataSettings
	if err := json.Unmarshal([]byte(stored), &decoded); err != nil || !decoded.AutoComplete {
		t.Fatalf("stored = %s, err = %v", stored, err)
	}
	f.service.settingsMu.Lock()
	gen := f.service.settingsGeneration
	hash := f.service.settingsHashValue
	cacheLen := len(f.service.metadataCheckCache)
	f.service.settingsMu.Unlock()
	if gen == 0 || hash == "" || hash == "stale" || cacheLen != 0 {
		t.Fatalf("generation = %d, hash = %q, check cache = %d", gen, hash, cacheLen)
	}
	if _, ok := coverCacheGet(successKey); ok {
		t.Fatal("successful cover entry survived settings update")
	}
	if _, ok := coverCacheGet(failureKey); ok {
		t.Fatal("cover failure marker survived settings update")
	}
	var count int
	if err := f.db.Reader.QueryRowContext(ctx,
		`SELECT count(*) FROM metadata_cache WHERE provider = ?`, "openlibrary",
	).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("provider cache not cleared: %d rows", count)
	}
}
