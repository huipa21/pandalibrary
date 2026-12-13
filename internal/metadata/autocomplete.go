package metadata

import (
	"context"
	"fmt"
	"strings"

	"pandalibrary/internal/catalog"
	"pandalibrary/internal/covers"
	"pandalibrary/internal/db/sqlc"
)

// AutoComplete fills only empty book fields from the first usable provider
// candidate. It is an internal, non-HTTP helper: writes use a trusted system
// viewer and never touch import state. Any failure is returned to the caller.
func (s *Service) AutoComplete(ctx context.Context, bookID int64) error {
	settings, err := s.Settings(ctx)
	if err != nil {
		return err
	}
	if !settings.AutoComplete {
		// Disabled: return immediately with zero outbound requests.
		return nil
	}

	// Internal system viewer, not exposed over HTTP.
	viewer := catalog.Viewer{UserID: 1, IsAdmin: true}
	book, err := s.catalog.GetBook(ctx, viewer, bookID)
	if err != nil {
		return fmt.Errorf("load book for autocomplete: %w", err)
	}
	query, err := normalizeQuery(bookQuery(book))
	if err != nil {
		// No usable derived query: nothing can be completed.
		return nil
	}
	rows, err := sqlc.New(s.reader).MetadataListProviders(ctx)
	if err != nil {
		return fmt.Errorf("list providers for autocomplete: %w", err)
	}

	skip := map[string]bool{}
	for _, source := range book.FieldSources {
		if source.Source == "file" || source.Source == "manual" {
			skip[source.Field] = true
		}
	}

	var chosen *Candidate
	var chosenRow sqlc.MetadataProvider
	var lastErr error
	for _, row := range rows {
		if row.Enabled == 0 {
			continue
		}
		provider, err := s.factory(row.Provider, row, settings)
		if err != nil {
			lastErr = err
			continue
		}
		candidates, err := provider.Search(ctx, query)
		if err != nil {
			lastErr = err
			continue
		}
		for i := range candidates {
			if strings.TrimSpace(candidates[i].Title) != "" && candidates[i].Reference != "" {
				chosen = &candidates[i]
				chosenRow = row
				break
			}
		}
		if chosen != nil {
			break
		}
	}
	if chosen == nil {
		if lastErr != nil {
			return fmt.Errorf("autocomplete lookup: %w", lastErr)
		}
		return nil
	}

	patch := catalog.BookPatch{}
	sources := map[string]catalog.MetadataSource{}
	src := catalog.MetadataSource{Provider: chosen.Provider, Reference: chosen.Reference}
	add := func(field string) { sources[field] = src }
	emptyText := func(v *string) bool { return v == nil || strings.TrimSpace(*v) == "" }
	filledText := func(v *string) bool { return v != nil && strings.TrimSpace(*v) != "" }

	// Only fill gaps, by value. Ratings and identifiers are intentionally excluded.
	if !skip["title"] && strings.TrimSpace(book.Title) == "" && strings.TrimSpace(chosen.Title) != "" {
		value := chosen.Title
		patch.Title = catalog.Optional[string]{Set: true, Value: &value}
		add("title")
	}
	if !skip["subtitle"] && emptyText(book.Subtitle) && filledText(chosen.Subtitle) {
		patch.Subtitle = catalog.Optional[string]{Set: true, Value: chosen.Subtitle}
		add("subtitle")
	}
	if !skip["original_title"] && emptyText(book.OriginalTitle) && filledText(chosen.OriginalTitle) {
		patch.OriginalTitle = catalog.Optional[string]{Set: true, Value: chosen.OriginalTitle}
		add("original_title")
	}
	if !skip["description"] && emptyText(book.Description) && filledText(chosen.Description) {
		patch.Description = catalog.Optional[string]{Set: true, Value: chosen.Description}
		add("description")
	}
	if !skip["publisher"] && emptyText(book.Publisher) && filledText(chosen.Publisher) {
		patch.Publisher = catalog.Optional[string]{Set: true, Value: chosen.Publisher}
		add("publisher")
	}
	if !skip["published_date"] && emptyText(book.PublishedDate) && filledText(chosen.PublishedDate) {
		patch.PublishedDate = catalog.Optional[string]{Set: true, Value: chosen.PublishedDate}
		add("published_date")
	}
	if !skip["language"] && emptyText(book.Language) && filledText(chosen.Language) {
		patch.Language = catalog.Optional[string]{Set: true, Value: chosen.Language}
		add("language")
	}
	if !skip["page_count"] && book.PageCount == nil && chosen.PageCount != nil {
		patch.PageCount = catalog.Optional[int64]{Set: true, Value: chosen.PageCount}
		add("page_count")
	}
	if !skip["series"] && book.Series == nil && chosen.Series != nil && strings.TrimSpace(chosen.Series.Name) != "" {
		patch.Series = catalog.Optional[catalog.SeriesInput]{Set: true, Value: &catalog.SeriesInput{
			Name: chosen.Series.Name, Index: chosen.Series.Index, Total: chosen.Series.Total,
		}}
		add("series")
	}
	if !skip["authors"] && len(book.Authors) == 0 && len(chosen.Authors) > 0 {
		authors := make([]catalog.AuthorInput, 0, len(chosen.Authors))
		for _, person := range chosen.Authors {
			authors = append(authors, catalog.AuthorInput{Name: person.Name, Role: person.Role})
		}
		patch.Authors = catalog.Optional[[]catalog.AuthorInput]{Set: true, Value: &authors}
		add("authors")
	}
	if !skip["tags"] && len(book.Tags) == 0 && len(chosen.Tags) > 0 {
		values := append([]string(nil), chosen.Tags...)
		patch.Tags = catalog.Optional[[]string]{Set: true, Value: &values}
		add("tags")
	}
	if !skip["genres"] && len(book.Genres) == 0 && len(chosen.Genres) > 0 {
		values := append([]string(nil), chosen.Genres...)
		patch.Genres = catalog.Optional[[]string]{Set: true, Value: &values}
		add("genres")
	}
	if !skip["moods"] && len(book.Moods) == 0 && len(chosen.Moods) > 0 {
		values := append([]string(nil), chosen.Moods...)
		patch.Moods = catalog.Optional[[]string]{Set: true, Value: &values}
		add("moods")
	}
	// A non-nil age_rating pointer (including 0) is not a gap.
	if !skip["age_rating"] && book.AgeRating == nil && chosen.AgeRating != nil {
		patch.AgeRating = catalog.Optional[int64]{Set: true, Value: chosen.AgeRating}
		add("age_rating")
	}
	if !skip["content_rating"] && emptyText(book.ContentRating) && filledText(chosen.ContentRating) {
		patch.ContentRating = catalog.Optional[string]{Set: true, Value: chosen.ContentRating}
		add("content_rating")
	}

	var cover *covers.Result
	if !skip["cover"] && book.CoverURL == nil && filledText(chosen.CoverURL) {
		if result, err := s.downloadCover(ctx, *chosen, chosenRow); err == nil {
			cover = &result
			add("cover")
		}
		// A failed cover download is best-effort: keep the already-built field
		// patch and provenance, but do not add "cover" or pass a cover result.
	}

	if len(sources) == 0 {
		return nil
	}
	// sources count must equal the number of written fields (cover-only must
	// carry "cover"), otherwise ApplyMetadataWithPatch rejects provenance.
	_, err = s.catalog.ApplyMetadataWithPatch(ctx, viewer, bookID, patch, sources, cover, catalog.BookPatch{})
	return err
}
