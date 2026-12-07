package metadata

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"time"

	"pandalibrary/internal/covers"
	"pandalibrary/internal/db/sqlc"
)

const (
	// coverCacheTTL bounds in-memory cover results and failure markers.
	coverCacheTTL = 10 * time.Minute
	// coverPrefetchLimit bounds concurrent prefetch downloads.
	coverPrefetchLimit = 4
	// coverPrefetchTimeout bounds the entire background prefetch batch, including
	// the settings read and every download. It is detached from LookupWith's own
	// 8s budget.
	coverPrefetchTimeout = 8 * time.Second
)

// coverKey keys the process-wide cover cache by provider candidate and cover
// URL, so two different images for the same record cannot share an entry.
type coverKey struct {
	provider  string
	reference string
	coverURL  string
}

type coverEntry struct {
	result  covers.Result
	code    string
	expires time.Time
}

var (
	coverCacheMu sync.RWMutex
	coverCache   = map[coverKey]coverEntry{}
)

func coverCacheKey(candidate Candidate) coverKey {
	coverURL := ""
	if candidate.CoverURL != nil {
		coverURL = *candidate.CoverURL
	}
	return coverKey{
		provider:  candidate.Provider,
		reference: candidate.Reference,
		coverURL:  coverURL,
	}
}

// coverCacheGet returns a live entry, dropping an expired one on the way.
func coverCacheGet(key coverKey) (coverEntry, bool) {
	coverCacheMu.RLock()
	entry, ok := coverCache[key]
	coverCacheMu.RUnlock()
	if !ok {
		return coverEntry{}, false
	}
	if !time.Now().Before(entry.expires) {
		coverCacheMu.Lock()
		if current, still := coverCache[key]; still && !time.Now().Before(current.expires) {
			delete(coverCache, key)
		}
		coverCacheMu.Unlock()
		return coverEntry{}, false
	}
	return entry, true
}

// coverCacheResult returns only a successful cached download. Failure markers
// are kept for prefetch bookkeeping but never short-circuit an on-demand retry.
func coverCacheResult(key coverKey) (covers.Result, bool) {
	entry, ok := coverCacheGet(key)
	if !ok || entry.code != "" {
		return covers.Result{}, false
	}
	return entry.result, true
}

// coverCachePut stores a normalized result (code empty) or a failure marker.
func coverCachePut(key coverKey, result covers.Result, code string) {
	coverCacheMu.Lock()
	coverCache[key] = coverEntry{result: result, code: code, expires: time.Now().Add(coverCacheTTL)}
	coverCacheMu.Unlock()
}

// resetCoverCache drops every in-memory cover entry. Fixtures and successful
// settings updates use it so stale results or failure markers cannot survive a
// configuration change; the cache is never persisted to the database.
func resetCoverCache() {
	coverCacheMu.Lock()
	coverCache = map[coverKey]coverEntry{}
	coverCacheMu.Unlock()
}

// waitPrefetch drains best-effort background cover prefetches. Tests call it
// before closing fixtures; production callers never wait on LookupWith's path.
func (s *Service) waitPrefetch() {
	s.prefetchWG.Wait()
}

// prefetchCovers starts a best-effort background prefetch and returns
// immediately. LookupWith must never wait for cover downloads.
func (s *Service) prefetchCovers(ctx context.Context, results []ProviderResult) {
	s.prefetchWG.Add(1)
	go func() {
		defer s.prefetchWG.Done()
		s.prefetchBatch(ctx, results)
	}()
}

// prefetchBatch warms the in-memory cache with the first usable cover of each
// provider. It is synchronous so tests can drive it deterministically; an
// optional settings snapshot overrides the database read. A failure is stored
// as a marker only, never a partial result.
func (s *Service) prefetchBatch(ctx context.Context, results []ProviderResult, override ...MetadataSettings) {
	batchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), coverPrefetchTimeout)
	defer cancel()

	type prefetchJob struct {
		provider  string
		candidate Candidate
		key       coverKey
	}
	jobs := make([]prefetchJob, 0, len(results))
	for _, result := range results {
		for i := range result.Candidates {
			candidate := result.Candidates[i]
			if candidate.CoverURL == nil || *candidate.CoverURL == "" {
				continue
			}
			candidate.Provider = result.Provider
			key := coverCacheKey(candidate)
			if _, ok := coverCacheResult(key); ok {
				break
			}
			jobs = append(jobs, prefetchJob{provider: result.Provider, candidate: candidate, key: key})
			break // first cover-bearing candidate per provider
		}
	}
	if len(jobs) == 0 {
		return
	}

	settings := MetadataSettings{}
	if len(override) > 0 {
		settings = override[0]
	} else {
		var err error
		settings, err = s.Settings(batchCtx)
		if err != nil {
			return
		}
	}
	if !settings.PrefetchCover {
		return
	}

	sem := make(chan struct{}, coverPrefetchLimit)
	var group sync.WaitGroup
	for _, job := range jobs {
		group.Add(1)
		go func(job prefetchJob) {
			defer group.Done()
			select {
			case sem <- struct{}{}:
			case <-batchCtx.Done():
				return
			}
			defer func() { <-sem }()
			row, err := sqlc.New(s.reader).MetadataGetProvider(batchCtx, job.provider)
			if errors.Is(err, sql.ErrNoRows) {
				row = sqlc.MetadataProvider{Provider: job.provider}
			} else if err != nil {
				coverCachePut(job.key, covers.Result{}, "cover_upstream_error")
				return
			}
			// downloadCover handles the cache read, staged download, and the
			// failure-marker cache write. Its error is intentionally ignored:
			// prefetching must never affect the LookupResponse.
			_, _ = s.downloadCover(batchCtx, job.candidate, row)
		}(job)
	}
	group.Wait()
}
