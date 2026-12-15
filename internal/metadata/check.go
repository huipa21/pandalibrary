package metadata

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"pandalibrary/internal/catalog"
	"pandalibrary/internal/db/sqlc"
)

const metadataStageOK = "ok"

// metadataCheckCacheKey keys the in-memory check cache by provider plus the
// settings generation/hash that produced the result.
type metadataCheckCacheKey struct {
	provider   string
	generation uint64
	hash       string
}

// metadataCheckProbe runs the three live stages for one provider. It is
// injectable so tests can supply fixtures instead of reaching the public net.
type metadataCheckProbe func(ctx context.Context, s *Service, name string, row sqlc.MetadataProvider, settings MetadataSettings) (StageResult, StageResult, StageResult)

// bumpSettings advances the in-memory settings version and drops cached checks.
// Called only after a successful UpdateSettings write.
func (s *Service) bumpSettings(settings MetadataSettings) {
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	s.settingsGeneration++
	s.settingsHashValue = metadataSettingsHash(settings)
	s.metadataCheckCache = map[metadataCheckCacheKey]SourceCheck{}
}

// metadataSettingsVersion returns the current generation and settings hash,
// seeding the hash from stored settings on first use (a process restart begins
// at generation 0 with an empty cache).
func (s *Service) metadataSettingsVersion(ctx context.Context) (uint64, string, error) {
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	if s.settingsHashValue == "" {
		st, err := s.Settings(ctx)
		if err != nil {
			return 0, "", err
		}
		s.settingsHashValue = metadataSettingsHash(st)
	}
	return s.settingsGeneration, s.settingsHashValue, nil
}

func (s *Service) metadataCheckCacheGet(key metadataCheckCacheKey) (SourceCheck, bool) {
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	check, ok := s.metadataCheckCache[key]
	return check, ok
}

func (s *Service) metadataCheckCachePut(key metadataCheckCacheKey, gen uint64, hash string, check SourceCheck) {
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	// Re-read generation/hash under the lock. If settings changed while the
	// probe ran, drop the stale result instead of caching it (dictionary-style
	// race check).
	if s.settingsGeneration != gen || s.settingsHashValue != hash {
		return
	}
	if s.metadataCheckCache == nil {
		s.metadataCheckCache = map[metadataCheckCacheKey]SourceCheck{}
	}
	s.metadataCheckCache[key] = check
}

func metadataStageResult(start time.Time, err error) StageResult {
	rtt := time.Since(start).Milliseconds()
	if err == nil {
		return StageResult{OK: true, Code: metadataStageOK, RTTMs: rtt}
	}
	return StageResult{OK: false, Code: ErrorCode(err), RTTMs: rtt}
}

// metadataDefaultProbe is the live three-stage probe: a guarded networkPolicy
// request, a probeISBN search through the provider adapter, then a download of
// the first candidate's cover.
func metadataDefaultProbe(ctx context.Context, s *Service, name string, row sqlc.MetadataProvider, settings MetadataSettings) (StageResult, StageResult, StageResult) {
	// Stage 1: network reachability through networkPolicy.client.
	network := func() StageResult {
		start := time.Now()
		var basePtr *string
		if row.BaseUrl.Valid {
			basePtr = &row.BaseUrl.String
		}
		base, err := parseBase(name, basePtr)
		if err != nil {
			return metadataStageResult(start, err)
		}
		policy := networkPolicy{provider: name, base: base, explicit: row.BaseUrl.Valid}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base.String()+"/", nil)
		if err != nil {
			return metadataStageResult(start, err)
		}
		resp, err := policy.client().Do(req)
		if err != nil {
			return metadataStageResult(start, err)
		}
		_ = resp.Body.Close()
		return metadataStageResult(start, nil)
	}()

	// Stage 2: probeISBN through Provider.Search.
	var first *Candidate
	lookup := func() StageResult {
		start := time.Now()
		provider, err := s.factory(name, row, settings)
		if err != nil {
			return metadataStageResult(start, err)
		}
		candidates, err := provider.Search(ctx, Query{ISBN: probeISBN})
		if err != nil {
			return metadataStageResult(start, err)
		}
		if len(candidates) > 0 {
			first = &candidates[0]
		}
		return metadataStageResult(start, nil)
	}()

	// Stage 3: download the first candidate's cover.
	cover := func() StageResult {
		start := time.Now()
		if first == nil || first.CoverURL == nil || *first.CoverURL == "" {
			return metadataStageResult(start, failure("cover_url_missing"))
		}
		_, err := s.downloadCover(ctx, *first, row)
		return metadataStageResult(start, err)
	}()

	return network, lookup, cover
}

func metadataFirstFailure(network, lookup, cover StageResult) string {
	for _, stage := range []StageResult{network, lookup, cover} {
		if !stage.OK {
			return stage.Code
		}
	}
	return ""
}

// CheckProvider probes one provider's network, lookup, and cover stages. It
// only reads configuration; enabled/priority are never written.
func (s *Service) CheckProvider(ctx context.Context, viewer catalog.Viewer, provider string) (SourceCheck, error) {
	if err := admin(viewer); err != nil {
		return SourceCheck{}, err
	}
	if _, ok := providerOrigins[provider]; !ok {
		return SourceCheck{}, ErrInvalid
	}
	gen, hash, err := s.metadataSettingsVersion(ctx)
	if err != nil {
		return SourceCheck{}, err
	}
	key := metadataCheckCacheKey{provider: provider, generation: gen, hash: hash}
	if cached, ok := s.metadataCheckCacheGet(key); ok {
		return cached, nil
	}
	row, err := sqlc.New(s.reader).MetadataGetProvider(ctx, provider)
	if errors.Is(err, sql.ErrNoRows) {
		row = sqlc.MetadataProvider{Provider: provider}
	} else if err != nil {
		return SourceCheck{}, fmt.Errorf("load provider %s for check: %w", provider, err)
	}
	settings, err := s.Settings(ctx)
	if err != nil {
		return SourceCheck{}, err
	}
	probe := s.metadataCheckProbe
	if probe == nil {
		probe = metadataDefaultProbe
	}
	network, lookup, cover := probe(ctx, s, provider, row, settings)
	priority, _ := builtinPriority(provider)
	creds := !providerUsesToken(provider) || row.ApiToken.Valid
	result := SourceCheck{
		Provider:            provider,
		Network:             network,
		Lookup:              lookup,
		Cover:               cover,
		Recommended:         network.OK && lookup.OK && cover.OK && creds,
		RecommendedPriority: priority,
		ErrorCode:           metadataFirstFailure(network, lookup, cover),
	}
	s.metadataCheckCachePut(key, gen, hash, result)
	return result, nil
}

// CheckAll probes every requested provider (an empty slice means all nine
// builtins) within a shared 12s budget and a bounded parallelism semaphore.
// The request may contain at most nine known provider names.
func (s *Service) CheckAll(ctx context.Context, viewer catalog.Viewer, providers []string) (CheckReport, error) {
	if err := admin(viewer); err != nil {
		return CheckReport{}, err
	}
	// Bound the raw slice before deduplication and reject unknown names, so a
	// caller cannot cheaply create an unbounded number of probe goroutines.
	if len(providers) > len(providerOrigins) {
		return CheckReport{}, ErrInvalid
	}
	for _, name := range providers {
		if _, ok := providerOrigins[name]; !ok {
			return CheckReport{}, ErrInvalid
		}
	}
	names := make([]string, 0, len(providers))
	if len(providers) == 0 {
		for _, entry := range builtinProviders {
			names = append(names, entry.Provider)
		}
	} else {
		seen := map[string]bool{}
		for _, name := range providers {
			if seen[name] {
				continue
			}
			seen[name] = true
			names = append(names, name)
		}
	}
	_, hash, err := s.metadataSettingsVersion(ctx)
	if err != nil {
		return CheckReport{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	results := make([]SourceCheck, len(names))
	const maxParallel = 4
	sem := make(chan struct{}, maxParallel)
	var group sync.WaitGroup
	for i, name := range names {
		group.Go(func() {
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				results[i] = SourceCheck{Provider: name, ErrorCode: ErrorCode(ctx.Err())}
				return
			}
			defer func() { <-sem }()
			check, err := s.CheckProvider(ctx, viewer, name)
			if err != nil {
				results[i] = SourceCheck{Provider: name, ErrorCode: ErrorCode(err)}
				return
			}
			results[i] = check
		})
	}
	group.Wait()
	return CheckReport{
		Providers:    results,
		GeneratedAt:  s.now().UnixMilli(),
		SettingsHash: hash,
	}, nil
}
