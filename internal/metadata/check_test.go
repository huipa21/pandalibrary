package metadata

import (
	"context"
	"errors"
	"reflect"
	"sync/atomic"
	"testing"

	"pandalibrary/internal/catalog"
	"pandalibrary/internal/db/sqlc"
)

func installCheckProbe(s *Service, network, lookup, cover StageResult) {
	s.metadataCheckProbe = func(_ context.Context, _ *Service, _ string, _ sqlc.MetadataProvider, _ MetadataSettings) (StageResult, StageResult, StageResult) {
		return network, lookup, cover
	}
}

func providerConfigSnapshot(t *testing.T, ctx context.Context, f serviceFixture) []sqlc.MetadataProvider {
	t.Helper()
	rows, err := sqlc.New(f.db.Reader).MetadataListProviders(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func TestCheckProviderStageCodesAndNoWrites(t *testing.T) {
	f := newServiceFixture(t)
	ctx := context.Background()
	installCheckProbe(f.service,
		StageResult{OK: true, Code: "ok", RTTMs: 1},
		StageResult{OK: true, Code: "ok", RTTMs: 2},
		StageResult{OK: false, Code: "cover_dns_failed", RTTMs: 3})

	before := providerConfigSnapshot(t, ctx, f)
	var cacheBefore int
	if err := f.db.Reader.QueryRowContext(ctx, `SELECT count(*) FROM metadata_cache`).Scan(&cacheBefore); err != nil {
		t.Fatal(err)
	}

	check, err := f.service.CheckProvider(ctx, administrator, "openlibrary")
	if err != nil {
		t.Fatal(err)
	}
	if check.Provider != "openlibrary" || !check.Network.OK || !check.Lookup.OK ||
		check.Cover.OK || check.Cover.Code != "cover_dns_failed" {
		t.Fatalf("stage results = %+v", check)
	}
	if check.Recommended || check.ErrorCode != "cover_dns_failed" {
		t.Fatalf("recommended = %v, error code = %q", check.Recommended, check.ErrorCode)
	}
	if check.RecommendedPriority != 10 {
		t.Fatalf("recommended priority = %d, want 10", check.RecommendedPriority)
	}

	// CheckProvider must never write enabled/priority or any cache row.
	after := providerConfigSnapshot(t, ctx, f)
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("provider config changed by check:\nbefore=%+v\nafter=%+v", before, after)
	}
	var cacheAfter int
	if err := f.db.Reader.QueryRowContext(ctx, `SELECT count(*) FROM metadata_cache`).Scan(&cacheAfter); err != nil {
		t.Fatal(err)
	}
	if cacheAfter != cacheBefore {
		t.Fatalf("metadata_cache rows changed: %d -> %d", cacheBefore, cacheAfter)
	}
}

func TestCheckProviderRecommendedAndCaching(t *testing.T) {
	f := newServiceFixture(t)
	ctx := context.Background()
	var calls atomic.Int64
	ok := StageResult{OK: true, Code: "ok", RTTMs: 1}
	f.service.metadataCheckProbe = func(_ context.Context, _ *Service, _ string, _ sqlc.MetadataProvider, _ MetadataSettings) (StageResult, StageResult, StageResult) {
		calls.Add(1)
		return ok, ok, ok
	}
	check, err := f.service.CheckProvider(ctx, administrator, "openlibrary")
	if err != nil {
		t.Fatal(err)
	}
	if !check.Recommended || check.ErrorCode != "" || check.RecommendedPriority != 10 {
		t.Fatalf("recommended check = %+v", check)
	}
	// Same generation/hash must hit the in-memory cache.
	if _, err := f.service.CheckProvider(ctx, administrator, "openlibrary"); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatalf("probe ran %d times, want 1 (cache hit)", calls.Load())
	}
	// A settings change bumps generation, clears the cache, forces a new probe.
	if _, err := f.service.UpdateSettings(ctx, administrator, DefaultMetadataSettings()); err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.CheckProvider(ctx, administrator, "openlibrary"); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 {
		t.Fatalf("probe ran %d times after invalidation, want 2", calls.Load())
	}
}

func TestCheckProviderRequiresAdminAndKnownProvider(t *testing.T) {
	f := newServiceFixture(t)
	ctx := context.Background()
	ok := StageResult{OK: true, Code: "ok"}
	installCheckProbe(f.service, ok, ok, ok)
	if _, err := f.service.CheckProvider(ctx, catalog.Viewer{UserID: 2}, "openlibrary"); !errors.Is(err, catalog.ErrForbidden) {
		t.Fatalf("non-admin err = %v", err)
	}
	if _, err := f.service.CheckProvider(ctx, administrator, "unknown"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown provider err = %v", err)
	}
}

func TestCheckAllDefaultsToAllBuiltinsAndReportsHash(t *testing.T) {
	f := newServiceFixture(t)
	ctx := context.Background()
	ok := StageResult{OK: true, Code: "ok"}
	installCheckProbe(f.service, ok, ok, ok)
	report, err := f.service.CheckAll(ctx, administrator, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Providers) != len(builtinProviders) || len(report.Providers) != 9 {
		t.Fatalf("providers = %d, want 9", len(report.Providers))
	}
	if report.GeneratedAt <= 0 || report.SettingsHash == "" {
		t.Fatalf("report metadata = %+v", report)
	}
	for i, entry := range builtinProviders {
		if report.Providers[i].Provider != entry.Provider {
			t.Fatalf("provider[%d] = %q, want %q", i, report.Providers[i].Provider, entry.Provider)
		}
	}
	// Explicit list is de-duplicated and honoured.
	report, err = f.service.CheckAll(ctx, administrator, []string{"openlibrary", "openlibrary", "googlebooks"})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Providers) != 2 || report.Providers[0].Provider != "openlibrary" || report.Providers[1].Provider != "googlebooks" {
		t.Fatalf("explicit providers = %+v", report.Providers)
	}
	if _, err := f.service.CheckAll(ctx, catalog.Viewer{UserID: 2}, nil); !errors.Is(err, catalog.ErrForbidden) {
		t.Fatalf("non-admin CheckAll err = %v", err)
	}
}

func TestCheckAllValidatesProviderInput(t *testing.T) {
	f := newServiceFixture(t)
	ctx := context.Background()
	ok := StageResult{OK: true, Code: "ok"}
	installCheckProbe(f.service, ok, ok, ok)

	tooMany := make([]string, 0, len(builtinProviders)+1)
	for i := 0; i <= len(builtinProviders); i++ {
		tooMany = append(tooMany, "openlibrary")
	}
	if _, err := f.service.CheckAll(ctx, administrator, tooMany); !errors.Is(err, ErrInvalid) {
		t.Fatalf("oversized provider list err = %v, want ErrInvalid", err)
	}
	for _, providers := range [][]string{
		{"unknown"}, {"openlibrary", "unknown"}, {""},
	} {
		if _, err := f.service.CheckAll(ctx, administrator, providers); !errors.Is(err, ErrInvalid) {
			t.Fatalf("unknown provider list %v err = %v, want ErrInvalid", providers, err)
		}
	}

	names := make([]string, 0, len(builtinProviders))
	for _, entry := range builtinProviders {
		names = append(names, entry.Provider)
	}
	report, err := f.service.CheckAll(ctx, administrator, names)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Providers) != len(builtinProviders) {
		t.Fatalf("accepted provider count = %d, want %d", len(report.Providers), len(builtinProviders))
	}
}
