package metadata

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"pandalibrary/internal/catalog"
	"pandalibrary/internal/db"
	"pandalibrary/internal/db/sqlc"
)

// cacheSchema 2 adds genres, moods, ratings, and series totals to cached
// candidates; 3 adds original_title.
const cacheSchema = 3

// Service owns provider configuration, bounded lookups, and cached selections.
type Service struct {
	writer  *sql.DB
	reader  *sql.DB
	catalog *catalog.Service
	now     func() time.Time
	config  sync.RWMutex
	limits  map[string]*tokenBucket
	// factory matches newAdapter(name, row, settings); it stays injectable so
	// tests can supply a stub provider instead of reaching real providers.
	factory func(string, sqlc.MetadataProvider, MetadataSettings) (Provider, error)

	// Settings/check in-memory state (owned here). Prefixed names avoid
	// collisions with provider-side symbols maintained by the sibling worker.
	settingsMu         sync.Mutex
	settingsGeneration uint64
	settingsHashValue  string
	metadataCheckCache map[metadataCheckCacheKey]SourceCheck
	metadataCheckProbe metadataCheckProbe
	prefetchWG         sync.WaitGroup
}

// NewService uses the existing catalog service for visibility and all book writes.
func NewService(writer, reader *sql.DB, books *catalog.Service) (*Service, error) {
	if writer == nil || reader == nil || books == nil {
		return nil, errors.New("metadata requires databases and catalog")
	}
	limits := map[string]*tokenBucket{}
	for name := range providerOrigins {
		limits[name] = &tokenBucket{tokens: 1, interval: time.Second}
	}
	return &Service{writer: writer, reader: reader, catalog: books, now: time.Now,
		limits: limits,
		factory: func(name string, row sqlc.MetadataProvider, st MetadataSettings) (Provider, error) {
			a, err := newAdapter(name, row, st)
			if err != nil {
				return nil, err
			}
			return a, nil
		},
		metadataCheckCache: map[metadataCheckCacheKey]SourceCheck{},
		metadataCheckProbe: metadataDefaultProbe,
	}, nil
}

type tokenBucket struct {
	mu       sync.Mutex
	tokens   float64
	last     time.Time
	interval time.Duration
}

// Configuration changes must not make lookups wait beyond their context deadline.
func waitForLock(ctx context.Context, tryLock func() bool) error {
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if tryLock() {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func (b *tokenBucket) wait(ctx context.Context) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		b.mu.Lock()
		now := time.Now()
		if !b.last.IsZero() {
			b.tokens = min(1, b.tokens+float64(now.Sub(b.last))/float64(b.interval))
		}
		b.last = now
		if b.tokens >= 1 {
			b.tokens--
			b.mu.Unlock()
			return nil
		}
		delay := time.Duration((1 - b.tokens) * float64(b.interval))
		b.mu.Unlock()
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

func admin(viewer catalog.Viewer) error {
	if viewer.UserID < 1 || !viewer.IsAdmin {
		return catalog.ErrForbidden
	}
	return nil
}

func providerUsesToken(name string) bool {
	return name == "googlebooks" || name == "neodb" || name == "hardcover"
}

func settings(row sqlc.MetadataProvider) ProviderSettings {
	var base *string
	if row.BaseUrl.Valid {
		base = &row.BaseUrl.String
	}
	return ProviderSettings{Provider: row.Provider, Enabled: row.Enabled != 0,
		Priority: row.Priority, BaseURL: base, HasToken: row.ApiToken.Valid,
		UpdatedAt: time.UnixMilli(row.UpdatedAt).UTC()}
}

// ListProviders returns public settings only, never tokens or token hashes.
func (s *Service) ListProviders(ctx context.Context, viewer catalog.Viewer) ([]ProviderSettings, error) {
	if err := admin(viewer); err != nil {
		return nil, err
	}
	rows, err := sqlc.New(s.reader).MetadataListProviders(ctx)
	if err != nil {
		return nil, fmt.Errorf("list metadata providers: %w", err)
	}
	result := make([]ProviderSettings, 0, len(rows))
	for _, row := range rows {
		result = append(result, settings(row))
	}
	return result, nil
}

// builtinProviders lists every supported provider in default priority order.
// Keep these defaults in sync with the metadata_providers migrations.
var builtinProviders = []ProviderCatalogEntry{
	{Provider: "amazon", DefaultPriority: 5},
	{Provider: "openlibrary", DefaultPriority: 10},
	{Provider: "goodreads", DefaultPriority: 15},
	{Provider: "googlebooks", DefaultPriority: 20},
	{Provider: "neodb", DefaultPriority: 30},
	{Provider: "hardcover", DefaultPriority: 40},
	{Provider: "crossref", DefaultPriority: 50},
	{Provider: "openbd", DefaultPriority: 60},
	{Provider: "douban", DefaultPriority: 70},
}

// BuiltinProviders returns the addable provider catalog so clients can offer it after a removal.
func BuiltinProviders() []ProviderCatalogEntry {
	return slices.Clone(builtinProviders)
}

func builtinPriority(name string) (int64, bool) {
	for _, entry := range builtinProviders {
		if entry.Provider == name {
			return entry.DefaultPriority, true
		}
	}
	return 0, false
}

// applyProviderPatch validates and applies one settings change to row.
func applyProviderPatch(name string, row *sqlc.MetadataProvider, patch ProviderPatch) error {
	if patch.Enabled.Set {
		if patch.Enabled.Value == nil {
			return ErrInvalid
		}
		row.Enabled = 0
		if *patch.Enabled.Value {
			row.Enabled = 1
		}
	}
	if patch.Priority.Set {
		if patch.Priority.Value == nil || *patch.Priority.Value < 0 || *patch.Priority.Value > 10000 {
			return ErrInvalid
		}
		row.Priority = *patch.Priority.Value
	}
	if patch.APIToken.Set {
		row.ApiToken = sql.NullString{}
		if patch.APIToken.Value != nil {
			token := strings.TrimSpace(*patch.APIToken.Value)
			if token == "" || len(token) > 8192 || strings.ContainsAny(token, "\r\n\t\x00") || !utf8.ValidString(token) || !providerUsesToken(name) {
				return ErrInvalid
			}
			row.ApiToken = sql.NullString{String: token, Valid: true}
		}
	}
	if patch.BaseURL.Set {
		row.BaseUrl = sql.NullString{}
		if patch.BaseURL.Value != nil {
			row.BaseUrl = sql.NullString{String: strings.TrimSpace(*patch.BaseURL.Value), Valid: true}
		}
	}
	if row.Enabled != 0 && (name == "neodb" || name == "hardcover") && !row.ApiToken.Valid {
		return ErrInvalid
	}
	var base *string
	if row.BaseUrl.Valid {
		base = &row.BaseUrl.String
	}
	u, err := parseBase(name, base)
	if err != nil {
		return ErrInvalid
	}
	if base != nil {
		row.BaseUrl.String = u.String()
	}
	return nil
}

// CreateProvider adds a builtin provider back with its default priority.
func (s *Service) CreateProvider(ctx context.Context, viewer catalog.Viewer, input ProviderCreate) (ProviderSettings, error) {
	if err := admin(viewer); err != nil {
		return ProviderSettings{}, err
	}
	defaultPriority, ok := builtinPriority(input.Provider)
	if !ok {
		return ProviderSettings{}, ErrInvalid
	}
	if err := waitForLock(ctx, s.config.TryLock); err != nil {
		return ProviderSettings{}, err
	}
	defer s.config.Unlock()
	var result ProviderSettings
	err := db.WithTx(ctx, s.writer, func(tx *sql.Tx) error {
		q := sqlc.New(tx)
		if _, err := q.MetadataGetProvider(ctx, input.Provider); err == nil {
			return ErrExists
		} else if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("check provider settings: %w", err)
		}
		row := sqlc.MetadataProvider{Provider: input.Provider, Priority: defaultPriority}
		enabled := input.Enabled
		patch := ProviderPatch{Enabled: catalog.Optional[bool]{Set: true, Value: &enabled}}
		if input.Priority != nil {
			patch.Priority = catalog.Optional[int64]{Set: true, Value: input.Priority}
		}
		if input.BaseURL != nil {
			patch.BaseURL = catalog.Optional[string]{Set: true, Value: input.BaseURL}
		}
		if input.APIToken != nil {
			patch.APIToken = catalog.Optional[string]{Set: true, Value: input.APIToken}
		}
		if err := applyProviderPatch(input.Provider, &row, patch); err != nil {
			return err
		}
		row.UpdatedAt = s.now().UnixMilli()
		if err := q.MetadataInsertProvider(ctx, sqlc.MetadataInsertProviderParams{
			Provider: row.Provider, Enabled: row.Enabled, ApiToken: row.ApiToken,
			BaseUrl: row.BaseUrl, Priority: row.Priority, UpdatedAt: row.UpdatedAt,
		}); err != nil {
			return fmt.Errorf("add provider settings: %w", err)
		}
		if err := q.MetadataClearProviderCache(ctx, input.Provider); err != nil {
			return fmt.Errorf("invalidate provider cache: %w", err)
		}
		result = settings(row)
		return nil
	})
	return result, err
}

// DeleteProvider removes a provider from the configuration; builtin providers can be added again.
func (s *Service) DeleteProvider(ctx context.Context, viewer catalog.Viewer, name string) error {
	if err := admin(viewer); err != nil {
		return err
	}
	if _, ok := providerOrigins[name]; !ok {
		return ErrNotFound
	}
	if err := waitForLock(ctx, s.config.TryLock); err != nil {
		return err
	}
	defer s.config.Unlock()
	return db.WithTx(ctx, s.writer, func(tx *sql.Tx) error {
		q := sqlc.New(tx)
		removed, err := q.MetadataDeleteProvider(ctx, name)
		if err != nil {
			return fmt.Errorf("remove provider settings: %w", err)
		}
		if removed == 0 {
			return ErrNotFound
		}
		if err := q.MetadataClearProviderCache(ctx, name); err != nil {
			return fmt.Errorf("invalidate provider cache: %w", err)
		}
		return nil
	})
}

// UpdateProvider applies write-only credential changes and invalidates its cache atomically.
func (s *Service) UpdateProvider(ctx context.Context, viewer catalog.Viewer, name string, patch ProviderPatch) (ProviderSettings, error) {
	if err := admin(viewer); err != nil {
		return ProviderSettings{}, err
	}
	if _, ok := providerOrigins[name]; !ok {
		return ProviderSettings{}, ErrNotFound
	}
	if !patch.Enabled.Set && !patch.Priority.Set && !patch.BaseURL.Set && !patch.APIToken.Set {
		return ProviderSettings{}, ErrInvalid
	}
	if err := waitForLock(ctx, s.config.TryLock); err != nil {
		return ProviderSettings{}, err
	}
	defer s.config.Unlock()
	var result ProviderSettings
	err := db.WithTx(ctx, s.writer, func(tx *sql.Tx) error {
		q := sqlc.New(tx)
		row, err := q.MetadataGetProvider(ctx, name)
		if err != nil {
			return fmt.Errorf("load provider settings: %w", err)
		}
		if err := applyProviderPatch(name, &row, patch); err != nil {
			return err
		}
		row.UpdatedAt = s.now().UnixMilli()
		if _, err := q.MetadataUpdateProvider(ctx, sqlc.MetadataUpdateProviderParams{
			Provider: name, Enabled: row.Enabled, Priority: row.Priority, BaseUrl: row.BaseUrl,
			ApiToken: row.ApiToken, UpdatedAt: row.UpdatedAt,
		}); err != nil {
			return fmt.Errorf("update provider settings: %w", err)
		}
		if err := q.MetadataClearProviderCache(ctx, name); err != nil {
			return fmt.Errorf("invalidate provider cache: %w", err)
		}
		result = settings(row)
		return nil
	})
	return result, err
}

func bookQuery(book catalog.Book) Query {
	for _, scheme := range []string{"isbn13", "isbn10"} {
		for _, id := range book.Identifiers {
			if id.Scheme == scheme && strings.TrimSpace(id.Value) != "" {
				return Query{ISBN: normalizeISBN(id.Value)}
			}
		}
	}
	q := Query{Title: book.Title}
	for _, person := range book.Authors {
		if person.Role == "author" {
			q.Author = person.Name
			break
		}
	}
	if book.Language != nil {
		q.Language = *book.Language
	}
	return q
}

func requestKey(bookID int64, query Query) string {
	// Provider filters do not change any provider's results, so they share cache rows.
	query.Providers = nil
	data, _ := json.Marshal(query)
	sum := sha256.Sum256(data)
	return fmt.Sprintf("book:%d:%s", bookID, hex.EncodeToString(sum[:]))
}

const maxQueryText = 256

func normalizeISBN(value string) string {
	return strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(value))
}

var isbnPattern = regexp.MustCompile(`^(?:[0-9]{9}[0-9X]|[0-9]{13})$`)

// normalizeQuery validates an administrator-supplied lookup query.
func normalizeQuery(q Query) (Query, error) {
	result := Query{}
	for _, field := range []struct {
		value  string
		target *string
	}{{q.ISBN, &result.ISBN}, {q.Title, &result.Title}, {q.Author, &result.Author}, {q.Language, &result.Language}} {
		value := strings.TrimSpace(field.value)
		if !utf8.ValidString(value) || utf8.RuneCountInString(value) > maxQueryText ||
			strings.IndexFunc(value, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0 {
			return Query{}, ErrInvalid
		}
		*field.target = value
	}
	if result.ISBN != "" {
		result.ISBN = normalizeISBN(result.ISBN)
		if !isbnPattern.MatchString(result.ISBN) {
			return Query{}, ErrInvalid
		}
	}
	if result.ISBN == "" && result.Title == "" {
		return Query{}, ErrInvalid
	}
	if len(q.Providers) > len(providerOrigins) {
		return Query{}, ErrInvalid
	}
	seen := map[string]bool{}
	for _, name := range q.Providers {
		if _, ok := providerOrigins[name]; !ok {
			return Query{}, ErrInvalid
		}
		if !seen[name] {
			result.Providers = append(result.Providers, name)
			seen[name] = true
		}
	}
	return result, nil
}

// Lookup queries enabled providers concurrently, ordered by configured priority.
func (s *Service) Lookup(ctx context.Context, viewer catalog.Viewer, bookID int64) (LookupResponse, error) {
	return s.LookupWith(ctx, viewer, bookID, nil)
}

// LookupWith is Lookup with an optional administrator-supplied query; nil derives
// the query from the catalog book. Query.Providers restricts the enabled providers used.
func (s *Service) LookupWith(ctx context.Context, viewer catalog.Viewer, bookID int64, custom *Query) (LookupResponse, error) {
	if err := admin(viewer); err != nil {
		return LookupResponse{}, err
	}
	var query Query
	if custom != nil {
		normalized, err := normalizeQuery(*custom)
		if err != nil {
			return LookupResponse{}, err
		}
		query = normalized
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	book, err := s.catalog.GetBook(ctx, viewer, bookID)
	if err != nil {
		return LookupResponse{}, err
	}
	if custom == nil {
		query = bookQuery(book)
	}
	if err := waitForLock(ctx, s.config.TryRLock); err != nil {
		return LookupResponse{}, err
	}
	defer s.config.RUnlock()
	rows, err := sqlc.New(s.reader).MetadataListProviders(ctx)
	if err != nil {
		return LookupResponse{}, fmt.Errorf("load lookup providers: %w", err)
	}
	response := LookupResponse{RequestKey: requestKey(bookID, query), Query: query, Providers: []ProviderResult{}}
	enabled := []sqlc.MetadataProvider{}
	for _, row := range rows {
		if row.Enabled != 0 && (len(query.Providers) == 0 || slices.Contains(query.Providers, row.Provider)) {
			enabled = append(enabled, row)
		}
	}
	response.Providers = make([]ProviderResult, len(enabled))
	var group sync.WaitGroup
	for i, row := range enabled {
		group.Go(func() {
			response.Providers[i] = s.lookupProvider(ctx, row, response.RequestKey, query)
		})
	}
	group.Wait()
	s.prefetchCovers(context.WithoutCancel(ctx), response.Providers)
	return response, nil
}

func (s *Service) readCache(ctx context.Context, name, key string) (ProviderResult, bool, error) {
	row, err := sqlc.New(s.reader).MetadataGetCache(ctx, sqlc.MetadataGetCacheParams{Provider: name, RequestKey: key})
	if errors.Is(err, sql.ErrNoRows) {
		return ProviderResult{}, false, nil
	}
	if err != nil {
		return ProviderResult{}, false, err
	}
	if row.SchemaVersion != cacheSchema || row.ExpiresAt <= s.now().UnixMilli() {
		return ProviderResult{}, false, nil
	}
	var result ProviderResult
	if len(row.Response) > 2*maxResponseBytes || json.Unmarshal([]byte(row.Response), &result) != nil ||
		result.Provider != name || result.Candidates == nil ||
		(row.Status == 200 && result.Error != nil) || (row.Status == 404 && (result.Error != nil || len(result.Candidates) != 0)) ||
		(row.Status != 200 && row.Status != 404 && result.Error == nil) {
		return ProviderResult{}, false, failure("invalid_cache")
	}
	for _, candidate := range result.Candidates {
		if candidate.Provider != name || candidate.Reference == "" || candidate.Title == "" {
			return ProviderResult{}, false, failure("invalid_cache")
		}
	}
	return result, true, nil
}

func failedResult(name, code string) ProviderResult {
	return ProviderResult{Provider: name, Candidates: []Candidate{}, Error: lookupFailure(failure(code))}
}

func (s *Service) lookupProvider(ctx context.Context, row sqlc.MetadataProvider, key string, query Query) ProviderResult {
	cached, hit, err := s.readCache(ctx, row.Provider, key)
	if err != nil {
		return failedResult(row.Provider, "cache_read_failed")
	}
	if hit {
		return cached
	}
	current, err := s.Settings(ctx)
	if err != nil {
		return failedResult(row.Provider, "settings_read_failed")
	}
	provider, err := s.factory(row.Provider, row, current)
	var candidates []Candidate
	if err == nil {
		// Reserve time for persisting a timeout result within the overall budget.
		providerCtx, cancel := context.WithTimeout(ctx, 7*time.Second)
		err = s.limits[row.Provider].wait(providerCtx)
		if err == nil {
			candidates, err = provider.Search(providerCtx, query)
		}
		cancel()
	}
	result := ProviderResult{Provider: row.Provider, Candidates: []Candidate{}}
	status, ttl := int64(200), 30*24*time.Hour
	switch {
	case errors.Is(err, ErrNotFound), err == nil && len(candidates) == 0:
		status, ttl = 404, 7*24*time.Hour
	case err != nil:
		status, ttl = 503, 10*time.Minute
		result.Error = lookupFailure(err)
	default:
		result.Candidates = candidates
	}
	data, err := json.Marshal(result)
	if err != nil {
		return failedResult(row.Provider, "cache_encode_failed")
	}
	now := s.now()
	if err := sqlc.New(s.writer).MetadataUpsertCache(ctx, sqlc.MetadataUpsertCacheParams{
		Provider: row.Provider, RequestKey: key, Status: status, SchemaVersion: cacheSchema,
		Response: string(data), FetchedAt: now.UnixMilli(), ExpiresAt: now.Add(ttl).UnixMilli(),
	}); err != nil {
		result.Error = lookupFailure(failure("cache_write_failed"))
	}
	return result
}

func validSelectionKey(bookID int64, key string) bool {
	prefix := fmt.Sprintf("book:%d:", bookID)
	if !strings.HasPrefix(key, prefix) || len(key) != len(prefix)+64 {
		return false
	}
	_, err := hex.DecodeString(strings.TrimPrefix(key, prefix))
	return err == nil
}

func (s *Service) selected(ctx context.Context, key string, selection Selection) (Candidate, sqlc.MetadataProvider, error) {
	if _, ok := providerOrigins[selection.Provider]; !ok || selection.Reference == "" {
		return Candidate{}, sqlc.MetadataProvider{}, ErrInvalid
	}
	row, err := sqlc.New(s.reader).MetadataGetProvider(ctx, selection.Provider)
	if err != nil {
		return Candidate{}, row, fmt.Errorf("load selected provider: %w", err)
	}
	if row.Enabled == 0 {
		return Candidate{}, row, ErrConflict
	}
	result, hit, err := s.readCache(ctx, selection.Provider, key)
	if err != nil {
		return Candidate{}, row, fmt.Errorf("read selected candidate: %w", err)
	}
	if !hit || result.Error != nil {
		return Candidate{}, row, ErrConflict
	}
	for _, candidate := range result.Candidates {
		if candidate.Reference == selection.Reference {
			return candidate, row, nil
		}
	}
	return Candidate{}, row, ErrConflict
}
