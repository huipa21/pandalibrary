package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"pandalibrary/internal/auth"
	"pandalibrary/internal/blobstore"
	"pandalibrary/internal/catalog"
	"pandalibrary/internal/metadata"

	"github.com/go-chi/chi/v5"
)

func TestMetadataAdminRoutesRedactionVisibilityAndSelections(t *testing.T) {
	fixture := newCatalogHTTPFixture(t)
	ctx := context.Background()
	store, err := blobstore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	books, err := catalog.NewService(fixture.db.Writer, fixture.db.Reader, store)
	if err != nil {
		t.Fatal(err)
	}
	service, err := metadata.NewService(fixture.db.Writer, fixture.db.Reader, books)
	if err != nil {
		t.Fatal(err)
	}
	authentication, err := auth.NewService(ctx, fixture.db.Writer, fixture.db.Reader, false)
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	protection, err := CookieProtection(&url.URL{Scheme: "https", Host: "books.example"}, logger)
	if err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	MetadataMount(service, authentication, logger)(router, protection)
	base := "/api/v1/books/101/metadata/"
	for _, test := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/admin/metadata/providers"},
		{http.MethodPost, "/api/v1/admin/metadata/providers"},
		{http.MethodPatch, "/api/v1/admin/metadata/providers/neodb"},
		{http.MethodDelete, "/api/v1/admin/metadata/providers/neodb"},
		{http.MethodGet, "/api/v1/admin/metadata/settings"},
		{http.MethodPut, "/api/v1/admin/metadata/settings"},
		{http.MethodPost, "/api/v1/admin/metadata/providers/check"},
		{http.MethodPost, "/api/v1/admin/metadata/providers/neodb/check"},
		{http.MethodPost, base + "candidates"},
		{http.MethodPost, base + "apply"},
		{http.MethodPost, base + "cover"},
	} {
		requireProblem(t, authRequest(t, router, test.method, test.path, nil, nil), http.StatusUnauthorized)
		requireProblem(t, authRequest(t, router, test.method, test.path, nil, fixture.reader), http.StatusForbidden)
	}
	const secret = "metadata-write-only-secret"
	configured := authRequest(t, router, http.MethodPatch, "/api/v1/admin/metadata/providers/neodb",
		map[string]any{"enabled": true, "api_token": secret, "priority": 1}, fixture.admin)
	if configured.Code != http.StatusOK || strings.Contains(configured.Body.String(), secret) ||
		strings.Contains(configured.Body.String(), "api_token") || !strings.Contains(configured.Body.String(), `"has_token":true`) {
		t.Fatalf("provider update = %d %s", configured.Code, configured.Body.String())
	}
	list := authRequest(t, router, http.MethodGet, "/api/v1/admin/metadata/providers", nil, fixture.admin)
	if list.Code != http.StatusOK || strings.Contains(list.Body.String(), secret) || strings.Contains(logs.String(), secret) ||
		!strings.Contains(list.Body.String(), `"catalog"`) {
		t.Fatal("provider configuration is not redacted or omits the builtin catalog")
	}
	for _, body := range []any{
		map[string]any{"base_url": "https://user:password@neodb.social"},
		map[string]any{"base_url": "file:///etc/passwd"},
		map[string]any{"unknown": true},
	} {
		requireProblem(t, authRequest(t, router, http.MethodPatch, "/api/v1/admin/metadata/providers/neodb", body, fixture.admin), http.StatusBadRequest)
	}
	duplicate := authRequest(t, router, http.MethodPost, "/api/v1/admin/metadata/providers",
		map[string]any{"provider": "openlibrary"}, fixture.admin)
	requireProblem(t, duplicate, http.StatusConflict)
	requireProblem(t, authRequest(t, router, http.MethodPost, "/api/v1/admin/metadata/providers",
		map[string]any{"provider": "unknown"}, fixture.admin), http.StatusBadRequest)
	removed := authRequest(t, router, http.MethodDelete, "/api/v1/admin/metadata/providers/douban", nil, fixture.admin)
	if removed.Code != http.StatusOK {
		t.Fatalf("remove provider = %d %s", removed.Code, removed.Body.String())
	}
	requireProblem(t, authRequest(t, router, http.MethodDelete, "/api/v1/admin/metadata/providers/douban", nil, fixture.admin), http.StatusNotFound)
	requireProblem(t, authRequest(t, router, http.MethodPost, "/api/v1/admin/metadata/providers",
		map[string]any{"provider": "douban", "priority": 10001}, fixture.admin), http.StatusBadRequest)
	added := authRequest(t, router, http.MethodPost, "/api/v1/admin/metadata/providers",
		map[string]any{"provider": "douban", "priority": 25}, fixture.admin)
	if added.Code != http.StatusCreated || !strings.Contains(added.Body.String(), `"priority":25`) ||
		strings.Contains(added.Body.String(), "api_token") {
		t.Fatalf("add provider = %d %s", added.Code, added.Body.String())
	}
	for _, path := range []string{
		"/api/v1/books/103/metadata/candidates", "/api/v1/books/999/metadata/candidates",
	} {
		requireProblem(t, authRequest(t, router, http.MethodPost, path, nil, fixture.admin), http.StatusNotFound)
	}
	// Disable all upstreams so this HTTP integration test cannot make live calls.
	if _, err := fixture.db.Writer.ExecContext(ctx, `UPDATE metadata_providers SET enabled = 0`); err != nil {
		t.Fatal(err)
	}
	lookup := authRequest(t, router, http.MethodPost, base+"candidates", nil, fixture.admin)
	var lookupDTO metadata.LookupResponse
	if lookup.Code != http.StatusOK || json.Unmarshal(lookup.Body.Bytes(), &lookupDTO) != nil ||
		lookupDTO.Query.Title != "Visible" || lookupDTO.Query.Author != "Shared Author" ||
		lookupDTO.RequestKey == "" || lookupDTO.Providers == nil || len(lookupDTO.Providers) != 0 ||
		lookup.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("lookup DTO = %d %s", lookup.Code, lookup.Body.String())
	}
	candidate := metadata.Candidate{Provider: "openlibrary", Reference: "/works/OL123W", Title: "Chosen Metadata Title",
		Authors: []metadata.Person{}, Tags: []string{}, Identifiers: []metadata.Identifier{}}
	cached, err := json.Marshal(metadata.ProviderResult{Provider: "openlibrary", Candidates: []metadata.Candidate{candidate}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.db.Writer.ExecContext(ctx, `
		UPDATE metadata_providers SET enabled = 1 WHERE provider = 'openlibrary';
		INSERT INTO metadata_cache (provider, request_key, status, schema_version, response, fetched_at, expires_at)
		VALUES ('openlibrary', ?, 200, 2, ?, ?, ?)`,
		lookupDTO.RequestKey, string(cached), time.Now().UnixMilli(), time.Now().Add(time.Hour).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	request := map[string]any{"request_key": lookupDTO.RequestKey,
		"fields": map[string]any{"title": map[string]string{"provider": "openlibrary", "reference": "/works/OL123W"}}}
	applied := authRequest(t, router, http.MethodPost, base+"apply", request, fixture.admin)
	var appliedDTO struct {
		Book catalog.Book `json:"book"`
	}
	if applied.Code != http.StatusOK || json.Unmarshal(applied.Body.Bytes(), &appliedDTO) != nil ||
		appliedDTO.Book.Title != candidate.Title || appliedDTO.Book.CoverURL == nil ||
		len(appliedDTO.Book.Authors) != 1 || appliedDTO.Book.Authors[0].Name != "Shared Author" {
		t.Fatalf("applied DTO = %d %s", applied.Code, applied.Body.String())
	}
	if len(appliedDTO.Book.FieldSources) != 1 || appliedDTO.Book.FieldSources[0].Source != "openlibrary" {
		t.Fatalf("provenance = %+v", appliedDTO.Book.FieldSources)
	}
	request["patch"] = map[string]any{"subtitle": nil, "description": "Manual description", "tags": []string{"Manual tag"}}
	applied = authRequest(t, router, http.MethodPost, base+"apply", request, fixture.admin)
	if applied.Code != http.StatusOK || json.Unmarshal(applied.Body.Bytes(), &appliedDTO) != nil ||
		appliedDTO.Book.Title != candidate.Title || appliedDTO.Book.Subtitle != nil ||
		appliedDTO.Book.Description == nil || *appliedDTO.Book.Description != "Manual description" ||
		len(appliedDTO.Book.Tags) != 1 || appliedDTO.Book.Tags[0].Name != "Manual tag" {
		t.Fatalf("mixed apply DTO = %d %s", applied.Code, applied.Body.String())
	}
	if len(appliedDTO.Book.FieldSources) != 4 {
		t.Fatalf("mixed provenance = %+v", appliedDTO.Book.FieldSources)
	}
	for _, source := range appliedDTO.Book.FieldSources {
		if source.Field == "title" {
			if source.Source != "openlibrary" || source.SourceRef == nil || *source.SourceRef != candidate.Reference {
				t.Fatalf("mixed provider provenance = %+v", source)
			}
		} else if source.Source != "manual" || source.SourceRef != nil {
			t.Fatalf("mixed manual provenance = %+v", source)
		}
	}
	for _, patch := range []any{
		map[string]any{"title": "Colliding manual title"},
		map[string]any{"library_id": nil},
		map[string]any{"cover": "https://evil.example"},
		map[string]any{"unknown": true},
	} {
		request["patch"] = patch
		requireProblem(t, authRequest(t, router, http.MethodPost, base+"apply", request, fixture.admin), http.StatusBadRequest)
	}
	request["patch"] = map[string]any{"description": "Must not save"}
	injected := map[string]any{"request_key": lookupDTO.RequestKey, "fields": map[string]any{
		"title": map[string]string{"provider": "openlibrary", "reference": candidate.Reference, "value": "Injected Title"},
	}}
	requireProblem(t, authRequest(t, router, http.MethodPost, base+"apply", injected, fixture.admin), http.StatusBadRequest)
	requireProblem(t, authRequest(t, router, http.MethodPost, base+"cover", map[string]string{
		"request_key": lookupDTO.RequestKey, "provider": "openlibrary", "reference": candidate.Reference, "url": "https://evil.example",
	}, fixture.admin), http.StatusBadRequest)
	missingCover := authRequest(t, router, http.MethodPost, base+"cover", metadata.CoverRequest{
		RequestKey: lookupDTO.RequestKey, Selection: metadata.Selection{Provider: "openlibrary", Reference: candidate.Reference},
	}, fixture.admin)
	requireProblem(t, missingCover, http.StatusNotFound)
	requireMetadataProblemCode(t, missingCover)
	var missingCoverProblem map[string]any
	if json.Unmarshal(missingCover.Body.Bytes(), &missingCoverProblem) != nil ||
		missingCoverProblem["code"] != "cover_url_missing" || missingCoverProblem["detail"] != nil {
		t.Fatalf("missing cover problem = %s", missingCover.Body.String())
	}
	if strings.Contains(logs.String(), "metadata request failed") {
		t.Fatalf("missing cover logged a gateway failure: %s", logs.String())
	}
	request["request_key"] = "book:101:" + strings.Repeat("a", 64)
	requireProblem(t, authRequest(t, router, http.MethodPost, base+"apply", request, fixture.admin), http.StatusConflict)
	unchanged, err := books.GetBook(ctx, catalog.Viewer{UserID: 1, IsAdmin: true}, 101)
	if err != nil || unchanged.Title != candidate.Title || unchanged.Description == nil || *unchanged.Description != "Manual description" {
		t.Fatalf("rejected HTTP saves mutated book = %+v, %v", unchanged, err)
	}
	requireProblem(t, authRequest(t, router, http.MethodPost, base+"candidates?base_url=https://evil.example", nil, fixture.admin), http.StatusBadRequest)
	// neodb is disabled, so the restricted custom search runs no provider.
	custom := authRequest(t, router, http.MethodPost, base+"candidates",
		map[string]any{"title": "  Custom Title ", "author": "Custom Author", "providers": []string{"neodb"}}, fixture.admin)
	var customDTO metadata.LookupResponse
	if custom.Code != http.StatusOK || json.Unmarshal(custom.Body.Bytes(), &customDTO) != nil ||
		customDTO.Query.Title != "Custom Title" || customDTO.Query.Author != "Custom Author" ||
		len(customDTO.Query.Providers) != 1 || customDTO.Query.Providers[0] != "neodb" || len(customDTO.Providers) != 0 ||
		!strings.HasPrefix(customDTO.RequestKey, "book:101:") || customDTO.RequestKey == lookupDTO.RequestKey {
		t.Fatalf("custom lookup = %d %s", custom.Code, custom.Body.String())
	}
	for _, body := range []any{
		map[string]any{},
		map[string]any{"author": "Only Author"},
		map[string]any{"title": "Valid", "providers": []string{"evil"}},
		map[string]any{"title": "Valid", "base_url": "https://evil.example"},
		map[string]any{"isbn": "not-an-isbn"},
		map[string]any{"title": strings.Repeat("x", 257)},
	} {
		requireProblem(t, authRequest(t, router, http.MethodPost, base+"candidates", body, fixture.admin), http.StatusBadRequest)
	}
	for _, test := range []struct {
		method string
		path   string
	}{
		{http.MethodPost, base + "candidates"},
		{http.MethodPost, base + "apply"},
		{http.MethodPost, base + "cover"},
		{http.MethodPatch, "/api/v1/admin/metadata/providers/neodb"},
		{http.MethodPut, "/api/v1/admin/metadata/settings"},
		{http.MethodPost, "/api/v1/admin/metadata/providers/check"},
		{http.MethodPost, "/api/v1/admin/metadata/providers/neodb/check"},
	} {
		req := httptest.NewRequest(test.method, test.path, nil)
		req.AddCookie(fixture.admin)
		req.Header.Set("Origin", "https://evil.example")
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, req)
		requireProblem(t, recorder, http.StatusForbidden)
	}
	if strings.Contains(logs.String(), secret) {
		t.Fatal("metadata logs contain provider credentials")
	}
}

func TestMetadataSettingsAndProviderCheckRoutes(t *testing.T) {
	fixture := newCatalogHTTPFixture(t)
	ctx := context.Background()
	store, err := blobstore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	books, err := catalog.NewService(fixture.db.Writer, fixture.db.Reader, store)
	if err != nil {
		t.Fatal(err)
	}
	service, err := metadata.NewService(fixture.db.Writer, fixture.db.Reader, books)
	if err != nil {
		t.Fatal(err)
	}
	authentication, err := auth.NewService(ctx, fixture.db.Writer, fixture.db.Reader, false)
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	protection, err := CookieProtection(&url.URL{Scheme: "https", Host: "books.example"}, logger)
	if err != nil {
		t.Fatal(err)
	}
	router := chi.NewRouter()
	MetadataMount(service, authentication, logger)(router, protection)

	const settingsPath = "/api/v1/admin/metadata/settings"
	get := authRequest(t, router, http.MethodGet, settingsPath, nil, fixture.admin)
	var settingsDTO struct {
		Settings metadata.MetadataSettings `json:"settings"`
	}
	if get.Code != http.StatusOK || json.Unmarshal(get.Body.Bytes(), &settingsDTO) != nil ||
		settingsDTO.Settings.Version != 1 || !settingsDTO.Settings.PrefetchCover ||
		settingsDTO.Settings.AutoComplete || settingsDTO.Settings.CoverHosts == nil {
		t.Fatalf("default settings = %d %s", get.Code, get.Body.String())
	}

	// PUT accepts the settings object itself, not a wrapper envelope.
	update := map[string]any{
		"version":          1,
		"auto_complete":    true,
		"prefetch_cover":   false,
		"proxy":            "",
		"cover_user_agent": "PandaLibrary-test-agent",
		"cover_referer":    "https://books.example/",
		"cover_hosts":      map[string][]string{"openlibrary": {"covers.openlibrary.org"}},
	}
	put := authRequest(t, router, http.MethodPut, settingsPath, update, fixture.admin)
	if put.Code != http.StatusOK || json.Unmarshal(put.Body.Bytes(), &settingsDTO) != nil ||
		!settingsDTO.Settings.AutoComplete || settingsDTO.Settings.PrefetchCover ||
		settingsDTO.Settings.CoverUserAgent != "PandaLibrary-test-agent" ||
		settingsDTO.Settings.CoverReferer != "https://books.example/" {
		t.Fatalf("update settings = %d %s", put.Code, put.Body.String())
	}
	get = authRequest(t, router, http.MethodGet, settingsPath, nil, fixture.admin)
	if get.Code != http.StatusOK || json.Unmarshal(get.Body.Bytes(), &settingsDTO) != nil ||
		!settingsDTO.Settings.AutoComplete || settingsDTO.Settings.PrefetchCover {
		t.Fatalf("persisted settings = %d %s", get.Code, get.Body.String())
	}

	// A rejected settings write is a problem response carrying the code member.
	invalid := authRequest(t, router, http.MethodPut, settingsPath, map[string]any{
		"version": 1, "proxy": "https://user:secret@proxy.example", "cover_hosts": map[string][]string{},
	}, fixture.admin)
	requireProblem(t, invalid, http.StatusBadRequest)
	requireMetadataProblemCode(t, invalid)

	// An unknown provider name is rejected during input validation, before any
	// probe is scheduled, so the aggregate check stays off the public network:
	// it returns a problem carrying the code member and never emits a report or
	// candidates.
	logs.Reset()
	all := authRequest(t, router, http.MethodPost, "/api/v1/admin/metadata/providers/check",
		map[string]any{"providers": []string{"unknown-provider"}}, fixture.admin)
	requireProblem(t, all, http.StatusBadRequest)
	requireMetadataProblemCode(t, all)
	if strings.Contains(all.Body.String(), "report") || strings.Contains(all.Body.String(), "candidates") ||
		strings.Contains(logs.String(), "metadata request failed") {
		t.Fatalf("check-all returned probe results or hit the gateway: %s | logs=%s", all.Body.String(), logs.String())
	}

	// Point neodb at a closed loopback port so the single-provider probe fails
	// immediately instead of contacting the public internet.
	if _, err := fixture.db.Writer.ExecContext(ctx,
		`UPDATE metadata_providers SET base_url = ? WHERE provider = ?`,
		"http://127.0.0.1:1", "neodb"); err != nil {
		t.Fatal(err)
	}
	single := authRequest(t, router, http.MethodPost, "/api/v1/admin/metadata/providers/neodb/check", nil, fixture.admin)
	var checkDTO struct {
		Check metadata.SourceCheck `json:"check"`
	}
	if single.Code != http.StatusOK || json.Unmarshal(single.Body.Bytes(), &checkDTO) != nil ||
		checkDTO.Check.Provider != "neodb" {
		t.Fatalf("single provider check = %d %s", single.Code, single.Body.String())
	}

	// Unknown single-provider checks also surface the fine-grained code.
	unknown := authRequest(t, router, http.MethodPost,
		"/api/v1/admin/metadata/providers/unknown-provider/check", nil, fixture.admin)
	requireProblem(t, unknown, http.StatusBadRequest)
	requireMetadataProblemCode(t, unknown)
}

// requireMetadataProblemCode verifies the RFC 9457 "code" extension member is
// present without echoing the underlying metadata error.
func requireMetadataProblemCode(t *testing.T, response *httptest.ResponseRecorder) {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("problem response is not JSON: %s", response.Body.String())
	}
	if _, ok := body["code"]; !ok {
		t.Fatalf("problem response lacks code: %s", response.Body.String())
	}
	if strings.Contains(response.Body.String(), metadata.ErrInvalid.Error()) {
		t.Fatalf("problem response leaks the raw metadata error: %s", response.Body.String())
	}
}

// codedMetadataFailure mirrors the failure(code) errors produced by the
// metadata service: they expose a stable code but wrap no sentinel error, so
// writeError can only classify them through metadata.ErrorCode.
type codedMetadataFailure string

func (c codedMetadataFailure) Error() string { return "metadata provider: " + string(c) }
func (c codedMetadataFailure) Code() string  { return string(c) }

// TestMetadataWriteErrorCoverCodes guards the status mapping of the granular
// cover codes. After A1 unified cover errors under failure(code), writeError
// must still return 400/413/404 instead of letting every code fall through to
// the 502 gateway branch, and every branch must carry the code extension.
func TestMetadataWriteErrorCoverCodes(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	h := &metadataHTTP{common: &catalogHTTP{logger: logger}}
	for _, test := range []struct {
		code   string
		status int
		detail string
	}{
		{"cover_url_unsafe", http.StatusBadRequest, "The metadata request or provider cover is invalid."},
		{"cover_decode_failed", http.StatusBadRequest, "The metadata request or provider cover is invalid."},
		{"cover_too_large", http.StatusRequestEntityTooLarge, ""},
		{"cover_url_missing", http.StatusNotFound, ""},
		{"cover_upstream_error", http.StatusBadGateway, "The metadata operation failed."},
	} {
		t.Run(test.code, func(t *testing.T) {
			logs.Reset()
			response := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodPost, "/api/v1/books/101/metadata/cover", nil)
			h.writeError(response, request, codedMetadataFailure(test.code))
			requireProblem(t, response, test.status)
			requireMetadataProblemCode(t, response)
			var body map[string]any
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatalf("problem response is not JSON: %s", response.Body.String())
			}
			if body["code"] != test.code {
				t.Fatalf("code = %v, want %q: %s", body["code"], test.code, response.Body.String())
			}
			detail, hasDetail := body["detail"]
			if test.detail == "" {
				if hasDetail {
					t.Fatalf("unexpected detail: %s", response.Body.String())
				}
			} else if detail != test.detail {
				t.Fatalf("detail = %v, want %q: %s", detail, test.detail, response.Body.String())
			}
			if response.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("cache control = %q", response.Header().Get("Cache-Control"))
			}
			// The underlying error is never logged or returned, and only a
			// genuine gateway failure logs the 502 branch message.
			raw := codedMetadataFailure(test.code).Error()
			if strings.Contains(logs.String(), raw) || strings.Contains(response.Body.String(), raw) {
				t.Fatalf("raw metadata error leaked: logs=%q body=%s", logs.String(), response.Body.String())
			}
			if test.status != http.StatusBadGateway && strings.Contains(logs.String(), "metadata request failed") {
				t.Fatalf("cover failure fell through to the gateway branch: %s", logs.String())
			}
		})
	}
}
