package metadata

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func enableAutoComplete(t *testing.T, f serviceFixture) {
	t.Helper()
	settings := DefaultMetadataSettings()
	settings.AutoComplete = true
	if _, err := f.service.UpdateSettings(context.Background(), administrator, settings); err != nil {
		t.Fatal(err)
	}
}

func TestAutoCompleteDisabledMakesZeroRequests(t *testing.T) {
	f := newServiceFixture(t)
	ctx := context.Background()
	var calls atomic.Int64
	installStub(f.service, func(name string, _ context.Context, _ Query) ([]Candidate, error) {
		calls.Add(1)
		return []Candidate{stubCandidate(name)}, nil
	})
	// DefaultMetadataSettings has AutoComplete=false.
	if err := f.service.AutoComplete(ctx, 101); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 0 {
		t.Fatalf("disabled autocomplete made %d outbound lookups", calls.Load())
	}
	book, err := f.books.GetBook(ctx, administrator, 101)
	if err != nil {
		t.Fatal(err)
	}
	if book.Description != nil || book.Publisher != nil {
		t.Fatalf("disabled autocomplete changed the book: %+v", book)
	}
}

func TestAutoCompleteFillsOnlyEmptyFields(t *testing.T) {
	f := newServiceFixture(t)
	ctx := context.Background()
	enableAutoComplete(t, f)
	// Clear subtitle but keep its "manual" field source: it must stay empty.
	if _, err := f.db.Writer.ExecContext(ctx,
		`UPDATE books SET subtitle = NULL WHERE id = ?`, 101); err != nil {
		t.Fatal(err)
	}
	installStub(f.service, func(name string, _ context.Context, _ Query) ([]Candidate, error) {
		return []Candidate{stubCandidate(name)}, nil
	})
	if err := f.service.AutoComplete(ctx, 101); err != nil {
		t.Fatal(err)
	}
	book, err := f.books.GetBook(ctx, administrator, 101)
	if err != nil {
		t.Fatal(err)
	}
	// Existing values preserved.
	if book.Title != "Original Title" || book.Language == nil || *book.Language != "en" || len(book.Authors) != 1 {
		t.Fatalf("existing values overwritten: %+v", book)
	}
	// file/manual sourced fields are skipped even when empty.
	if book.Subtitle != nil {
		t.Fatalf("manual-sourced subtitle was filled: %+v", book.Subtitle)
	}
	// Genuine gaps filled from the candidate.
	if book.Description == nil || *book.Description != "Chosen Description" ||
		book.Publisher == nil || book.PageCount == nil || book.Series == nil {
		t.Fatalf("empty fields not filled: %+v", book)
	}
	if len(book.Tags) != 1 || book.Tags[0].Name != "Chosen Tag" {
		t.Fatalf("tags = %+v", book.Tags)
	}
	// Provenance recorded for each written field.
	seen := map[string]bool{}
	for _, source := range book.FieldSources {
		seen[source.Field] = true
	}
	for _, field := range []string{"description", "publisher", "published_date", "page_count", "series", "tags"} {
		if !seen[field] {
			t.Fatalf("missing provenance for %q: %+v", field, book.FieldSources)
		}
	}
}

func TestAutoCompleteFailureKeepsExistingValues(t *testing.T) {
	f := newServiceFixture(t)
	ctx := context.Background()
	enableAutoComplete(t, f)
	installStub(f.service, func(_ string, _ context.Context, _ Query) ([]Candidate, error) {
		return nil, errors.New("upstream unavailable")
	})
	before, err := f.books.GetBook(ctx, administrator, 101)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.service.AutoComplete(ctx, 101); err == nil {
		t.Fatal("expected an error when every enabled provider fails")
	}
	after, err := f.books.GetBook(ctx, administrator, 101)
	if err != nil {
		t.Fatal(err)
	}
	if after.Title != before.Title || after.Description != nil ||
		after.Publisher != nil || after.PageCount != nil {
		t.Fatalf("failure changed existing values: before=%+v after=%+v", before, after)
	}
	var sources int
	if err := f.db.Reader.QueryRowContext(ctx,
		`SELECT count(*) FROM book_field_sources WHERE book_id = ? AND source NOT IN ('file', 'manual')`, 101,
	).Scan(&sources); err != nil {
		t.Fatal(err)
	}
	if sources != 0 {
		t.Fatalf("failure wrote %d provider provenance rows", sources)
	}
	// The lookup state itself must stay intact (no provider cache pollution).
	var cache int
	if err := f.db.Reader.QueryRowContext(ctx, `SELECT count(*) FROM metadata_cache`).Scan(&cache); err != nil {
		t.Fatal(err)
	}
	if cache != 0 {
		t.Fatalf("failure wrote %d metadata cache rows", cache)
	}
}

func TestAutoCompleteCoverFailureStillCommitsOtherFields(t *testing.T) {
	f := newServiceFixture(t)
	ctx := context.Background()
	resetCoverCache()
	t.Cleanup(resetCoverCache)
	enableAutoComplete(t, f)
	var coverCalls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		coverCalls.Add(1)
		http.Error(w, "no cover", http.StatusInternalServerError)
	}))
	t.Cleanup(server.Close)
	if _, err := f.service.UpdateProvider(ctx, administrator, "neodb", providerPatch(t,
		fmt.Sprintf(`{"enabled":true,"api_token":"fixture-token","base_url":%q}`, server.URL))); err != nil {
		t.Fatal(err)
	}
	installStub(f.service, func(name string, _ context.Context, _ Query) ([]Candidate, error) {
		if name != "neodb" {
			return nil, nil
		}
		candidate := stubCandidate(name)
		candidate.CoverURL = text(server.URL + "/cover.png")
		return []Candidate{candidate}, nil
	})
	if err := f.service.AutoComplete(ctx, 101); err != nil {
		t.Fatalf("cover failure blocked autocomplete: %v", err)
	}
	if coverCalls.Load() == 0 {
		t.Fatal("cover download was not attempted")
	}
	book, err := f.books.GetBook(ctx, administrator, 101)
	if err != nil {
		t.Fatal(err)
	}
	if book.Description == nil || *book.Description != "Chosen Description" ||
		book.Publisher == nil || book.PageCount == nil || book.Series == nil || len(book.Tags) != 1 {
		t.Fatalf("other fields were not committed: %+v", book)
	}
	if book.CoverURL != nil {
		t.Fatal("failed cover was applied")
	}
	seen := map[string]bool{}
	for _, source := range book.FieldSources {
		seen[source.Field] = true
	}
	if seen["cover"] {
		t.Fatal("cover provenance recorded after cover failure")
	}
	for _, field := range []string{"description", "publisher", "published_date", "page_count", "series", "tags"} {
		if !seen[field] {
			t.Fatalf("missing provenance for %q: %+v", field, book.FieldSources)
		}
	}
}

func TestAutoCompleteCoverOnlyFailureReturnsNil(t *testing.T) {
	f := newServiceFixture(t)
	ctx := context.Background()
	resetCoverCache()
	t.Cleanup(resetCoverCache)
	enableAutoComplete(t, f)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "no cover", http.StatusInternalServerError)
	}))
	t.Cleanup(server.Close)
	if _, err := f.service.UpdateProvider(ctx, administrator, "neodb", providerPatch(t,
		fmt.Sprintf(`{"enabled":true,"api_token":"fixture-token","base_url":%q}`, server.URL))); err != nil {
		t.Fatal(err)
	}
	installStub(f.service, func(name string, _ context.Context, _ Query) ([]Candidate, error) {
		if name != "neodb" {
			return nil, nil
		}
		return []Candidate{{
			Provider: name, Reference: "record123", Title: "Chosen Title",
			CoverURL: text(server.URL + "/cover.png"),
		}}, nil
	})
	if err := f.service.AutoComplete(ctx, 101); err != nil {
		t.Fatalf("cover-only failure returned %v, want nil", err)
	}
	book, err := f.books.GetBook(ctx, administrator, 101)
	if err != nil {
		t.Fatal(err)
	}
	if book.CoverURL != nil {
		t.Fatal("failed cover-only autocomplete changed cover")
	}
	for _, source := range book.FieldSources {
		if source.Source != "file" && source.Source != "manual" {
			t.Fatalf("cover-only failure wrote provider provenance: %+v", source)
		}
	}
}
