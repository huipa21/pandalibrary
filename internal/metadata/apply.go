package metadata

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"syscall"
	"time"

	"pandalibrary/internal/catalog"
	"pandalibrary/internal/covers"
	"pandalibrary/internal/db/sqlc"
)

// Apply combines server-cached selections and manual edits with per-field provenance.
func (s *Service) Apply(ctx context.Context, viewer catalog.Viewer, bookID int64, request ApplyRequest) (catalog.Book, error) {
	if err := admin(viewer); err != nil {
		return catalog.Book{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if err := s.catalog.CheckVisible(ctx, viewer, bookID); err != nil {
		return catalog.Book{}, err
	}
	if !validSelectionKey(bookID, request.RequestKey) {
		return catalog.Book{}, ErrInvalid
	}
	// The default (empty) mode and the explicit "fields" mode keep their
	// original behaviour. "reference" expands one cached candidate into the
	// merge fields that actually carry a value.
	switch request.Mode {
	case "", ApplyModeFields:
		if len(request.Fields) == 0 || len(request.Fields) > maxApplyFields {
			return catalog.Book{}, ErrInvalid
		}
	case ApplyModeReference:
		if len(request.Fields) != 0 || request.Reference == nil {
			return catalog.Book{}, ErrInvalid
		}
	default:
		return catalog.Book{}, ErrInvalid
	}
	if err := waitForLock(ctx, s.config.TryRLock); err != nil {
		return catalog.Book{}, err
	}
	defer s.config.RUnlock()
	if request.Mode == ApplyModeReference {
		candidate, _, err := s.selected(ctx, request.RequestKey, *request.Reference)
		if err != nil {
			return catalog.Book{}, err
		}
		request.Fields = referenceFields(candidate, *request.Reference)
		if len(request.Fields) == 0 || len(request.Fields) > maxApplyFields {
			return catalog.Book{}, ErrInvalid
		}
	}
	var patch catalog.BookPatch
	sources := map[string]catalog.MetadataSource{}
	var cover *covers.Result
	for field, selection := range request.Fields {
		candidate, row, err := s.selected(ctx, request.RequestKey, selection)
		if err != nil {
			return catalog.Book{}, err
		}
		sources[field] = catalog.MetadataSource{Provider: candidate.Provider, Reference: candidate.Reference}
		switch field {
		case "title":
			patch.Title = catalog.Optional[string]{Set: true, Value: &candidate.Title}
		case "subtitle":
			patch.Subtitle = catalog.Optional[string]{Set: true, Value: candidate.Subtitle}
		case "original_title":
			patch.OriginalTitle = catalog.Optional[string]{Set: true, Value: candidate.OriginalTitle}
		case "description":
			patch.Description = catalog.Optional[string]{Set: true, Value: candidate.Description}
		case "publisher":
			patch.Publisher = catalog.Optional[string]{Set: true, Value: candidate.Publisher}
		case "published_date":
			patch.PublishedDate = catalog.Optional[string]{Set: true, Value: candidate.PublishedDate}
		case "language":
			patch.Language = catalog.Optional[string]{Set: true, Value: candidate.Language}
		case "page_count":
			patch.PageCount = catalog.Optional[int64]{Set: true, Value: candidate.PageCount}
		case "series":
			patch.Series.Set = true
			if candidate.Series != nil {
				patch.Series.Value = &catalog.SeriesInput{Name: candidate.Series.Name, Index: candidate.Series.Index, Total: candidate.Series.Total}
			}
		case "authors":
			authors := make([]catalog.AuthorInput, 0, len(candidate.Authors))
			for _, person := range candidate.Authors {
				authors = append(authors, catalog.AuthorInput{Name: person.Name, Role: person.Role})
			}
			patch.Authors = catalog.Optional[[]catalog.AuthorInput]{Set: true, Value: &authors}
		case "tags":
			patch.Tags = catalog.Optional[[]string]{Set: true, Value: &candidate.Tags}
		case "genres":
			patch.Genres = catalog.Optional[[]string]{Set: true, Value: nonNil(candidate.Genres)}
		case "moods":
			patch.Moods = catalog.Optional[[]string]{Set: true, Value: nonNil(candidate.Moods)}
		case "age_rating":
			patch.AgeRating = catalog.Optional[int64]{Set: true, Value: candidate.AgeRating}
		case "content_rating":
			patch.ContentRating = catalog.Optional[string]{Set: true, Value: candidate.ContentRating}
		case "ratings":
			// Ratings replace all rows, so merge the selected provider's row into the current ones.
			book, err := s.catalog.GetBook(ctx, viewer, bookID)
			if err != nil {
				return catalog.Book{}, err
			}
			ratings := upsertRating(book.Ratings, candidate)
			patch.Ratings = catalog.Optional[[]catalog.ProviderRating]{Set: true, Value: &ratings}
		case "identifiers":
			ids := make([]catalog.Identifier, 0, len(candidate.Identifiers))
			for _, id := range candidate.Identifiers {
				ids = append(ids, catalog.Identifier{Scheme: id.Scheme, Value: id.Value})
			}
			patch.Identifiers = catalog.Optional[[]catalog.Identifier]{Set: true, Value: &ids}
		case "cover":
			normalized, err := s.downloadCover(ctx, candidate, row)
			if err != nil {
				return catalog.Book{}, err
			}
			cover = &normalized
		default:
			return catalog.Book{}, ErrInvalid
		}
	}
	return s.catalog.ApplyMetadataWithPatch(ctx, viewer, bookID, patch, sources, cover, request.Patch)
}

// maxApplyFields is the number of distinct merge fields Apply accepts.
const maxApplyFields = 18

// referenceFields expands a cached candidate into every merge field that has a
// value, including "cover" only when the cover URL is non-empty. The returned
// map can never exceed maxApplyFields entries (one per distinct field name).
func referenceFields(candidate Candidate, selection Selection) map[string]Selection {
	fields := map[string]Selection{}
	filled := func(value *string) bool { return value != nil && strings.TrimSpace(*value) != "" }
	add := func(field string, present bool) {
		if present {
			fields[field] = selection
		}
	}
	add("title", strings.TrimSpace(candidate.Title) != "")
	add("subtitle", filled(candidate.Subtitle))
	add("original_title", filled(candidate.OriginalTitle))
	add("description", filled(candidate.Description))
	add("publisher", filled(candidate.Publisher))
	add("published_date", filled(candidate.PublishedDate))
	add("language", filled(candidate.Language))
	add("page_count", candidate.PageCount != nil)
	add("series", candidate.Series != nil)
	add("authors", len(candidate.Authors) > 0)
	add("tags", len(candidate.Tags) > 0)
	add("genres", len(candidate.Genres) > 0)
	add("moods", len(candidate.Moods) > 0)
	add("age_rating", candidate.AgeRating != nil)
	add("content_rating", filled(candidate.ContentRating))
	add("ratings", candidate.Rating != nil || candidate.RatingCount != nil)
	add("identifiers", len(candidate.Identifiers) > 0)
	add("cover", filled(candidate.CoverURL))
	return fields
}

func nonNil(values []string) *[]string {
	if values == nil {
		values = []string{}
	}
	return &values
}

// upsertRating replaces the candidate provider's row and keeps other providers' rows.
// A candidate without a rating removes that provider's row.
func upsertRating(existing []catalog.ProviderRating, candidate Candidate) []catalog.ProviderRating {
	result := make([]catalog.ProviderRating, 0, len(existing)+1)
	for _, row := range existing {
		if row.Provider != candidate.Provider {
			result = append(result, row)
		}
	}
	if candidate.Rating != nil || candidate.RatingCount != nil {
		result = append(result, catalog.ProviderRating{Provider: candidate.Provider, Rating: candidate.Rating, Count: candidate.RatingCount})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Provider < result[j].Provider })
	return result
}

// Cover retrieves a cached candidate's cover for administrator preview.
func (s *Service) Cover(ctx context.Context, viewer catalog.Viewer, bookID int64, request CoverRequest) (covers.Result, error) {
	if err := admin(viewer); err != nil {
		return covers.Result{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if err := s.catalog.CheckVisible(ctx, viewer, bookID); err != nil {
		return covers.Result{}, err
	}
	if !validSelectionKey(bookID, request.RequestKey) {
		return covers.Result{}, ErrInvalid
	}
	if err := waitForLock(ctx, s.config.TryRLock); err != nil {
		return covers.Result{}, err
	}
	defer s.config.RUnlock()
	candidate, row, err := s.selected(ctx, request.RequestKey, request.Selection)
	if err != nil {
		return covers.Result{}, err
	}
	return s.downloadCover(ctx, candidate, row)
}

// downloadCover reads the prefetch cache, performs the staged download on a
// miss, and stores either the normalized result or a failure marker. Only
// successful entries are cache hits; failure markers never prevent Cover,
// Apply, or a post-conflict retry from downloading again.
func (s *Service) downloadCover(ctx context.Context, candidate Candidate, row sqlc.MetadataProvider) (covers.Result, error) {
	key := coverCacheKey(candidate)
	if cached, ok := coverCacheResult(key); ok {
		return cached, nil
	}
	result, code := s.fetchCover(ctx, candidate, row)
	coverCachePut(key, result, code)
	if code != "" {
		return covers.Result{}, failure(code)
	}
	return result, nil
}

// fetchCover performs the staged cover download and returns a granular failure
// code. The underlying network error is never wrapped or logged, so provider
// details cannot leak into responses or logs.
func (s *Service) fetchCover(ctx context.Context, candidate Candidate, row sqlc.MetadataProvider) (covers.Result, string) {
	if candidate.CoverURL == nil || strings.TrimSpace(*candidate.CoverURL) == "" {
		return covers.Result{}, "cover_url_missing"
	}
	var base *string
	if row.BaseUrl.Valid {
		base = &row.BaseUrl.String
	}
	parsedBase, err := parseBase(row.Provider, base)
	if err != nil {
		return covers.Result{}, "cover_url_unsafe"
	}
	st, err := s.Settings(ctx)
	if err != nil {
		return covers.Result{}, "cover_upstream_error"
	}
	policy := networkPolicy{provider: row.Provider, base: parsedBase, explicit: row.BaseUrl.Valid, cover: true}
	policy.applySettings(st)
	target, err := url.Parse(*candidate.CoverURL)
	if err != nil || policy.validate(target) != nil {
		return covers.Result{}, "cover_url_unsafe"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return covers.Result{}, "cover_url_unsafe"
	}
	// applySettings trims the configured UA/Referer; reject control characters
	// so an administrator-supplied value cannot inject extra headers.
	userAgentValue := userAgent
	if policy.coverUserAgent != "" && !strings.ContainsAny(policy.coverUserAgent, "\r\n") {
		userAgentValue = policy.coverUserAgent
	}
	req.Header.Set("User-Agent", userAgentValue)
	req.Header.Set("Accept", "image/jpeg, image/png, image/webp, image/gif")
	if policy.coverReferer != "" && !strings.ContainsAny(policy.coverReferer, "\r\n") {
		req.Header.Set("Referer", policy.coverReferer)
	}
	response, err := policy.client().Do(req)
	if err != nil {
		return covers.Result{}, coverFailureCode(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return covers.Result{}, "cover_http_status"
	}
	if response.ContentLength > covers.MaxInputBytes {
		return covers.Result{}, "cover_too_large"
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, covers.MaxInputBytes+1))
	if err != nil {
		return covers.Result{}, "cover_upstream_error"
	}
	if len(data) > covers.MaxInputBytes {
		return covers.Result{}, "cover_too_large"
	}
	normalized, err := covers.Normalize(data)
	if err != nil {
		if errors.Is(err, covers.ErrImageTooLarge) {
			return covers.Result{}, "cover_too_large"
		}
		return covers.Result{}, "cover_decode_failed"
	}
	return normalized, ""
}

// coverFailureCode classifies a transport failure into one of the granular
// cover codes. Ordering matters: unsafe URLs and DNS failures are checked
// before generic network timeouts/connection errors.
func coverFailureCode(err error) string {
	switch {
	case errors.Is(err, errUnsafeURL):
		return "cover_url_unsafe"
	case errors.Is(err, errResolutionFailed):
		return "cover_dns_failed"
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return "cover_timeout"
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return "cover_dns_failed"
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return "cover_timeout"
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) && opErr.Op == "dial" {
		return "cover_connect_failed"
	}
	if errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ECONNRESET) ||
		errors.Is(err, syscall.ENETUNREACH) || errors.Is(err, syscall.EHOSTUNREACH) {
		return "cover_connect_failed"
	}
	return "cover_upstream_error"
}
