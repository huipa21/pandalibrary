package metadata

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"pandalibrary/internal/catalog"
	"pandalibrary/internal/covers"
)

func coverFixture(t *testing.T, handler http.HandlerFunc) (serviceFixture, LookupResponse, Selection) {
	t.Helper()
	// PrefetchCover is on by default, so Lookup starts a background prefetch.
	// Disable it for the fixture and drive prefetchBatch synchronously below,
	// so cache-hit assertions never depend on goroutine timing.
	resetCoverCache()
	t.Cleanup(resetCoverCache)
	f := newServiceFixture(t)
	disabled := DefaultMetadataSettings()
	disabled.PrefetchCover = false
	if _, err := f.service.UpdateSettings(context.Background(), administrator, disabled); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	t.Cleanup(f.service.waitPrefetch)
	_, err := f.service.UpdateProvider(context.Background(), administrator, "neodb", providerPatch(t,
		`{"enabled":true,"api_token":"fixture-token","base_url":"`+server.URL+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	installStub(f.service, func(name string, _ context.Context, _ Query) ([]Candidate, error) {
		candidate := stubCandidate(name)
		if name == "neodb" {
			candidate.CoverURL = text(server.URL + "/cover.png")
		}
		return []Candidate{candidate}, nil
	})
	result, err := f.service.Lookup(context.Background(), administrator, 101)
	if err != nil {
		t.Fatal(err)
	}
	f.service.waitPrefetch()
	f.service.prefetchBatch(context.Background(), result.Providers, DefaultMetadataSettings())
	return f, result, Selection{Provider: "neodb", Reference: "record123"}
}

func pngImage(t *testing.T) []byte {
	t.Helper()
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 10, 20))); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

func TestCoverNormalizationCoverOnlyApplyAndAtomicRollback(t *testing.T) {
	data := pngImage(t)
	f, lookup, selection := coverFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/cover.png" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("cover fetch sent credentials or wrong path")
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(data)
	})
	ctx := context.Background()
	request := CoverRequest{RequestKey: lookup.RequestKey, Selection: selection}
	normalized, err := f.service.Cover(ctx, administrator, 101, request)
	if err != nil || normalized.Width != 10 || normalized.Height != 20 || !bytes.HasPrefix(normalized.FullJPEG, []byte{0xff, 0xd8}) {
		t.Fatalf("normalized cover = %+v, %v", normalized, err)
	}
	book, err := f.service.Apply(ctx, administrator, 101, ApplyRequest{RequestKey: lookup.RequestKey, Fields: map[string]Selection{"cover": selection}})
	if err != nil || book.Title != "Original Title" || book.CoverSource == nil || *book.CoverSource != "neodb" || book.CoverURL == nil {
		t.Fatalf("cover-only apply = %+v %v", book, err)
	}
	var sourceFound bool
	for _, source := range book.FieldSources {
		if source.Field == "cover" {
			sourceFound = source.Source == "neodb" && source.SourceRef != nil && *source.SourceRef == selection.Reference
		}
	}
	if !sourceFound {
		t.Fatal("cover provenance missing")
	}
	content, err := f.books.OpenCover(ctx, administrator, 101, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := content.File.Close(); err != nil {
		t.Fatal(err)
	}
	book, err = f.service.Apply(ctx, administrator, 101, ApplyRequest{
		RequestKey: lookup.RequestKey, Fields: map[string]Selection{"cover": selection},
		Patch: catalog.BookPatch{Description: catalog.Optional[string]{Set: true, Value: text("Manual description")}},
	})
	if err != nil || book.Description == nil || *book.Description != "Manual description" ||
		book.CoverSource == nil || *book.CoverSource != "neodb" {
		t.Fatalf("mixed cover apply = %+v %v", book, err)
	}
	for _, source := range book.FieldSources {
		if source.Field == "description" && (source.Source != "manual" || source.SourceRef != nil) {
			t.Fatalf("mixed cover manual provenance = %+v", source)
		}
		if source.Field == "cover" && (source.Source != "neodb" || source.SourceRef == nil || *source.SourceRef != selection.Reference) {
			t.Fatalf("mixed cover provider provenance = %+v", source)
		}
	}
	if _, err := f.db.Writer.ExecContext(ctx, `
		UPDATE books SET cover_sha256 = NULL, cover_source = NULL WHERE id = 101;
		CREATE TRIGGER fail_cover_provenance BEFORE UPDATE ON book_field_sources
		WHEN NEW.field = 'cover' BEGIN SELECT RAISE(ABORT, 'fixture cover provenance failure'); END;
	`); err != nil {
		t.Fatal(err)
	}
	_, err = f.service.Apply(ctx, administrator, 101, ApplyRequest{RequestKey: lookup.RequestKey,
		Fields: map[string]Selection{"title": selection, "cover": selection},
		Patch:  catalog.BookPatch{Description: catalog.Optional[string]{Set: true}},
	})
	if err == nil {
		t.Fatal("provenance failure did not fail apply")
	}
	book, err = f.books.GetBook(ctx, administrator, 101)
	if err != nil || book.Title != "Original Title" || book.CoverURL != nil ||
		book.Description == nil || *book.Description != "Manual description" {
		t.Fatalf("cover and fields did not roll back together: %+v %v", book, err)
	}
	if _, err := f.service.Cover(ctx, catalog.Viewer{UserID: 2}, 101, request); !errors.Is(err, catalog.ErrForbidden) {
		t.Fatal("non-admin cover allowed")
	}
	if _, err := f.service.Cover(ctx, administrator, 102, request); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatal("hidden cover allowed")
	}
	request.Reference = "forged"
	if _, err := f.service.Cover(ctx, administrator, 101, request); !errors.Is(err, ErrConflict) {
		t.Fatal("non-cached cover allowed")
	}
}

func TestCoverDownloadLimitsAndImageValidation(t *testing.T) {
	bomb := pngImage(t)
	binary.BigEndian.PutUint32(bomb[16:20], 100000)
	binary.BigEndian.PutUint32(bomb[20:24], 100000)
	binary.BigEndian.PutUint32(bomb[29:33], crc32.ChecksumIEEE(bomb[12:29]))
	for _, test := range []struct {
		name string
		body []byte
		size int
		want string
	}{
		{"invalid-image", []byte("<html>not an image</html>"), 0, "cover_decode_failed"},
		{"pixel-limit", bomb, 0, "cover_too_large"},
		{"content-length-limit", []byte("x"), covers.MaxInputBytes + 1, "cover_too_large"},
		{"stream-limit", []byte(strings.Repeat("x", covers.MaxInputBytes+1)), 0, "cover_too_large"},
	} {
		t.Run(test.name, func(t *testing.T) {
			f, lookup, selection := coverFixture(t, func(w http.ResponseWriter, _ *http.Request) {
				if test.size > 0 {
					w.Header().Set("Content-Length", strconv.Itoa(test.size))
				} else {
					w.(http.Flusher).Flush()
				}
				_, _ = w.Write(test.body)
			})
			_, err := f.service.Cover(context.Background(), administrator, 101, CoverRequest{RequestKey: lookup.RequestKey, Selection: selection})
			if got := ErrorCode(err); got != test.want {
				t.Fatalf("cover error code = %q, want %q (err=%v)", got, test.want, err)
			}
		})
	}
}

func TestErrorCodeClassification(t *testing.T) {
	for _, test := range []struct {
		err  error
		want string
	}{
		{nil, ""},
		{failure("cover_dns_failed"), "cover_dns_failed"},
		{fmt.Errorf("cover stage: %w", failure("cover_timeout")), "cover_timeout"},
		{context.DeadlineExceeded, "timeout"},
		{errors.New("opaque failure"), "metadata_failed"},
	} {
		if got := ErrorCode(test.err); got != test.want {
			t.Fatalf("ErrorCode(%v) = %q, want %q", test.err, got, test.want)
		}
	}
}

func TestApplyReferenceModeExpandsPopulatedFields(t *testing.T) {
	data := pngImage(t)
	f, lookup, selection := coverFixture(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(data)
	})
	ctx := context.Background()
	// An unknown mode, a reference request carrying fields, and a reference
	// request without a selection are all invalid.
	for _, request := range []ApplyRequest{
		{RequestKey: lookup.RequestKey, Mode: ApplyMode("unknown"), Fields: map[string]Selection{"title": selection}},
		{RequestKey: lookup.RequestKey, Mode: ApplyModeReference, Fields: map[string]Selection{"title": selection}, Reference: &selection},
		{RequestKey: lookup.RequestKey, Mode: ApplyModeReference},
	} {
		if _, err := f.service.Apply(ctx, administrator, 101, request); !errors.Is(err, ErrInvalid) {
			t.Fatalf("invalid reference request accepted: %+v (%v)", request, err)
		}
	}
	book, err := f.service.Apply(ctx, administrator, 101, ApplyRequest{
		RequestKey: lookup.RequestKey, Mode: ApplyModeReference, Reference: &selection,
	})
	if err != nil {
		t.Fatalf("reference apply: %v", err)
	}
	seen := map[string]string{}
	for _, source := range book.FieldSources {
		seen[source.Field] = source.Source
	}
	for _, field := range []string{"title", "description", "authors", "identifiers", "cover"} {
		if seen[field] != "neodb" {
			t.Fatalf("reference provenance for %q = %q, book sources = %+v", field, seen[field], book.FieldSources)
		}
	}
	if seen["genres"] != "" {
		t.Fatalf("empty genre was expanded: %+v", book.FieldSources)
	}
}

func TestCoverCannotEscapeExplicitNeoDBOrigin(t *testing.T) {
	f, lookup, selection := coverFixture(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://127.0.0.1:9/private", http.StatusFound)
	})
	_, err := f.service.Cover(context.Background(), administrator, 101, CoverRequest{RequestKey: lookup.RequestKey, Selection: selection})
	if err == nil {
		t.Fatal("private redirect outside explicit instance accepted")
	}
	candidate := stubCandidate("openlibrary")
	candidate.CoverURL = text("https://evil.example/arbitrary.jpg")
	_, row, err := f.service.selected(context.Background(), lookup.RequestKey, Selection{Provider: "openlibrary", Reference: "record123"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.downloadCover(context.Background(), candidate, row); ErrorCode(err) != "cover_url_unsafe" {
		t.Fatalf("arbitrary cover URL accepted: %v (code=%s)", err, ErrorCode(err))
	}
}

func TestCoverCacheKeyIncludesCoverURL(t *testing.T) {
	resetCoverCache()
	t.Cleanup(resetCoverCache)
	first := stubCandidate("openlibrary")
	first.CoverURL = text("https://covers.openlibrary.org/first.png")
	second := stubCandidate("openlibrary")
	second.CoverURL = text("https://covers.openlibrary.org/second.png")
	firstKey, secondKey := coverCacheKey(first), coverCacheKey(second)
	if firstKey == secondKey {
		t.Fatal("cover URL is not part of the cache key")
	}
	coverCachePut(firstKey, covers.Result{FullSHA256: "first"}, "")
	if _, ok := coverCacheResult(secondKey); ok {
		t.Fatal("different cover URL hit another candidate's cached image")
	}
	if got, ok := coverCacheResult(firstKey); !ok || got.FullSHA256 != "first" {
		t.Fatalf("same cover URL cache result = %+v, %v", got, ok)
	}
}

func TestCoverCacheFailureMarkersAllowRetry(t *testing.T) {
	data := pngImage(t)
	f, lookup, selection := coverFixture(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(data)
	})
	ctx := context.Background()
	candidate, _, err := f.service.selected(ctx, lookup.RequestKey, selection)
	if err != nil {
		t.Fatal(err)
	}
	key := coverCacheKey(candidate)
	request := CoverRequest{RequestKey: lookup.RequestKey, Selection: selection}

	coverCachePut(key, covers.Result{}, "cover_upstream_error")
	f.service.prefetchBatch(ctx, lookup.Providers, DefaultMetadataSettings())
	if _, ok := coverCacheResult(key); !ok {
		t.Fatal("failure marker blocked prefetch retry")
	}

	coverCachePut(key, covers.Result{}, "cover_upstream_error")
	normalized, err := f.service.Cover(ctx, administrator, 101, request)
	if err != nil || normalized.Width != 10 || normalized.Height != 20 {
		t.Fatalf("Cover retry after failure marker = %+v, %v", normalized, err)
	}

	coverCachePut(key, covers.Result{}, "cover_upstream_error")
	book, err := f.service.Apply(ctx, administrator, 101, ApplyRequest{
		RequestKey: lookup.RequestKey, Fields: map[string]Selection{"cover": selection},
	})
	if err != nil || book.CoverURL == nil {
		t.Fatalf("Apply retry after failure marker = %+v, %v", book, err)
	}
}

func TestLookupDoesNotWaitForCoverPrefetch(t *testing.T) {
	resetCoverCache()
	t.Cleanup(resetCoverCache)
	f := newServiceFixture(t)
	data := pngImage(t)
	entered := make(chan struct{}, 1)
	release := make(chan struct{}, 1)
	unblock := func() {
		select {
		case release <- struct{}{}:
		default:
		}
	}
	defer unblock()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case entered <- struct{}{}:
		default:
		}
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(data)
	}))
	t.Cleanup(server.Close)
	t.Cleanup(f.service.waitPrefetch)
	if _, err := f.service.UpdateProvider(context.Background(), administrator, "neodb", providerPatch(t,
		`{"enabled":true,"api_token":"fixture-token","base_url":"`+server.URL+`"}`)); err != nil {
		t.Fatal(err)
	}
	installStub(f.service, func(name string, _ context.Context, _ Query) ([]Candidate, error) {
		candidate := stubCandidate(name)
		if name == "neodb" {
			candidate.CoverURL = text(server.URL + "/cover.png")
		}
		return []Candidate{candidate}, nil
	})

	done := make(chan error, 1)
	go func() {
		_, err := f.service.Lookup(context.Background(), administrator, 101)
		done <- err
	}()
	select {
	case <-entered:
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
		unblock()
		f.service.waitPrefetch()
		return
	case <-time.After(time.Second):
		t.Fatal("background prefetch did not start")
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("Lookup blocked on background cover prefetch")
	}
	unblock()
	f.service.waitPrefetch()
}
