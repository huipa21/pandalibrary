package catalog

import (
	"context"
	"database/sql"
	"encoding/base64"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"pandalibrary/internal/db"
	"pandalibrary/internal/db/sqlc"
)

// Shelf is shelf metadata with a count filtered for the requesting viewer.
// OwnerID, Description, CreatedBy, and SystemKey are null when not present.
// Collections hold manual membership only; timestamps are UTC. An empty Icon
// selects the client's fallback.
type Shelf struct {
	ID               int64     `json:"id"`
	Kind             string    `json:"kind"`
	SystemKey        *string   `json:"system_key"`
	OwnerID          *int64    `json:"owner_id"`
	Name             string    `json:"name"`
	Icon             string    `json:"icon"`
	Description      *string   `json:"description"`
	CreatedBy        *int64    `json:"created_by"`
	VisibleBookCount int64     `json:"visible_book_count"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
	// PreviewCoverURLs holds up to shelfPreviewCoverLimit covers of the viewer's
	// visible books, in manual order, for the collection mosaic. Always a slice.
	PreviewCoverURLs []string `json:"preview_cover_urls"`
}

// ShelfInput creates a personal collection owned by the viewer. Collections are
// always private and manual.
type ShelfInput struct {
	Kind        string  `json:"kind"`
	Name        string  `json:"name"`
	Icon        string  `json:"icon"`
	Description *string `json:"description"`
}

// ShelfPatch distinguishes omitted fields from an explicit null description.
// Icon cannot be null; an empty string clears it and omission preserves it.
type ShelfPatch struct {
	Name        Optional[string] `json:"name"`
	Icon        Optional[string] `json:"icon"`
	Description Optional[string] `json:"description"`
}

func shelfDTO(row sqlc.Shelf, count int64) Shelf {
	return Shelf{
		ID: row.ID, Kind: row.Kind, SystemKey: stringPointer(row.SystemKey),
		OwnerID: &row.OwnerID, Name: row.Name, Icon: row.Icon, Description: stringPointer(row.Description),
		CreatedBy: intPointer(row.CreatedBy), VisibleBookCount: count,
		CreatedAt: utcMillis(row.CreatedAt), UpdatedAt: utcMillis(row.UpdatedAt),
		PreviewCoverURLs: []string{},
	}
}

func checkShelfMutable(shelf sqlc.Shelf) error {
	if shelf.SystemKey.Valid {
		return conflict("system shelves cannot be renamed or deleted")
	}
	return nil
}

func shelfDescription(value *string) (sql.NullString, error) {
	if value == nil {
		return sql.NullString{}, nil
	}
	if len(*value) > 1<<20 || !utf8.ValidString(*value) || strings.ContainsRune(*value, 0) {
		return sql.NullString{}, invalid("shelf description is invalid or too long")
	}
	return sql.NullString{String: *value, Valid: true}, nil
}

func shelfForViewer(ctx context.Context, queries *sqlc.Queries, viewer Viewer, id int64) (sqlc.Shelf, error) {
	row, err := queries.ShelfGet(ctx, sqlc.ShelfGetParams{ShelfID: id, UserID: viewer.UserID})
	if err != nil {
		return sqlc.Shelf{}, notFound(fmt.Errorf("get shelf: %w", err))
	}
	return row, nil
}

// checkShelfManager requires the viewer to own the collection. Collections are
// personal, so administrators have no special access to another user's shelf.
func checkShelfManager(viewer Viewer, shelf sqlc.Shelf) error {
	if shelf.Kind == "private" && shelf.OwnerID == viewer.UserID {
		return nil
	}
	return ErrForbidden
}

func visibleShelfCount(ctx context.Context, queries *sqlc.Queries, viewer Viewer, shelf sqlc.Shelf, libraryID int64) (int64, error) {
	count, err := queries.ShelfVisibleBookCount(ctx, sqlc.ShelfVisibleBookCountParams{
		ShelfID: shelf.ID, UserID: viewer.UserID, LibraryID: libraryID,
		IncludeHidden: hiddenFlag(viewer.PrivateShelfUnlocked),
	})
	if err != nil {
		return 0, fmt.Errorf("count visible shelf books: %w", err)
	}
	return count, nil
}

func shelfWithCount(ctx context.Context, queries *sqlc.Queries, viewer Viewer, row sqlc.Shelf, libraryIDs ...int64) (Shelf, error) {
	libraryID, err := shelfLibraryID(libraryIDs)
	if err != nil {
		return Shelf{}, err
	}
	count, err := visibleShelfCount(ctx, queries, viewer, row, libraryID)
	if err != nil {
		return Shelf{}, err
	}
	return shelfDTO(row, count), nil
}

// shelfPreviewCoverLimit caps the covers composed into a collection mosaic.
// Adding a tenth book never changes the cover.
const shelfPreviewCoverLimit = 9

func shelfPreviewCovers(ctx context.Context, queries *sqlc.Queries, viewer Viewer, shelf sqlc.Shelf, libraryID int64) ([]string, error) {
	rows, err := queries.ShelfPreviewCovers(ctx, sqlc.ShelfPreviewCoversParams{
		ShelfID: shelf.ID, UserID: viewer.UserID, LibraryID: libraryID,
		IncludeHidden: hiddenFlag(viewer.PrivateShelfUnlocked), Limit: shelfPreviewCoverLimit,
	})
	if err != nil {
		return nil, fmt.Errorf("list shelf preview covers: %w", err)
	}
	urls := make([]string, 0, len(rows))
	for _, row := range rows {
		// The hash versions the URL so a replaced cover can never be served from cache.
		urls = append(urls, fmt.Sprintf("/api/v1/books/%d/cover?v=%s", row.ID, row.CoverSha256.String))
	}
	return urls, nil
}

// shelfWithCovers adds the mosaic covers used by collection cards. Detail and list
// responses carry them; mutation responses stay empty because clients refetch.
func shelfWithCovers(ctx context.Context, queries *sqlc.Queries, viewer Viewer, row sqlc.Shelf, libraryIDs ...int64) (Shelf, error) {
	libraryID, err := shelfLibraryID(libraryIDs)
	if err != nil {
		return Shelf{}, err
	}
	shelf, err := shelfWithCount(ctx, queries, viewer, row, libraryIDs...)
	if err != nil {
		return Shelf{}, err
	}
	covers, err := shelfPreviewCovers(ctx, queries, viewer, row, libraryID)
	if err != nil {
		return Shelf{}, err
	}
	shelf.PreviewCoverURLs = covers
	return shelf, nil
}

func checkShelfName(ctx context.Context, queries *sqlc.Queries, row sqlc.Shelf, name string) error {
	count, err := queries.ShelfNameTaken(ctx, sqlc.ShelfNameTakenParams{
		Kind: row.Kind, OwnerID: row.OwnerID, Name: name, ExcludeID: row.ID,
	})
	if err != nil {
		return fmt.Errorf("check shelf name: %w", err)
	}
	if count != 0 {
		return conflict("shelf name is already in use")
	}
	return nil
}

// ListShelves lists only the viewer's own system and personal collections. System
// shelves sort first, then collections by case-insensitive name and ID. An optional
// positive library ID scopes counts, not which collections are returned.
func (s *Service) ListShelves(ctx context.Context, viewer Viewer, options PageOptions, libraryIDs ...int64) (Page[Shelf], error) {
	if err := checkViewer(viewer); err != nil {
		return Page[Shelf]{}, err
	}
	libraryID, err := shelfLibraryID(libraryIDs)
	if err != nil {
		return Page[Shelf]{}, err
	}
	scope := shelfLibraryScope(viewerScope(viewer), libraryID)
	limit, after, err := parsePage(options, "shelves", scope, "system,name")
	if err != nil {
		return Page[Shelf]{}, err
	}
	afterName, afterRank := "", int64(1)
	if after.ID != 0 {
		name, err := base64.RawURLEncoding.DecodeString(after.Text)
		if err != nil || len(name) == 0 || len(name) > 1024 || !utf8.Valid(name) {
			return Page[Shelf]{}, invalid("cursor is invalid")
		}
		afterName = string(name)
		if after.Null {
			afterRank = 0
		}
	}
	if _, err := s.ensureFavorites(ctx, viewer); err != nil {
		return Page[Shelf]{}, err
	}
	return readSnapshot(ctx, s.reader, func(queries *sqlc.Queries) (Page[Shelf], error) {
		if err := checkShelfLibrary(ctx, queries, viewer, libraryID); err != nil {
			return Page[Shelf]{}, err
		}
		rows, err := queries.ShelfList(ctx, sqlc.ShelfListParams{
			UserID: viewer.UserID, AfterID: after.ID,
			AfterRank: afterRank, AfterName: afterName, PageSize: int64(limit + 1),
		})
		if err != nil {
			return Page[Shelf]{}, fmt.Errorf("list shelves: %w", err)
		}
		rows, next, err := paginate(rows, limit, func(row sqlc.Shelf) cursor {
			return cursor{
				Version: 1, Kind: "shelves", Scope: scope, Sort: "system,name", ID: row.ID,
				Text: base64.RawURLEncoding.EncodeToString([]byte(row.Name)), Null: row.SystemKey.Valid,
			}
		})
		if err != nil {
			return Page[Shelf]{}, err
		}
		items := make([]Shelf, 0, len(rows))
		for _, row := range rows {
			shelf, err := shelfWithCovers(ctx, queries, viewer, row, libraryIDs...)
			if err != nil {
				return Page[Shelf]{}, err
			}
			items = append(items, shelf)
		}
		return Page[Shelf]{Items: items, NextCursor: next}, nil
	})
}

// GetShelf returns accessible shelf metadata and the viewer's visible-book count,
// optionally intersected with one accessible library.
func (s *Service) GetShelf(ctx context.Context, viewer Viewer, id int64, libraryIDs ...int64) (Shelf, error) {
	if err := checkViewer(viewer); err != nil {
		return Shelf{}, err
	}
	if id < 1 {
		return Shelf{}, invalid("shelf ID is invalid")
	}
	libraryID, err := shelfLibraryID(libraryIDs)
	if err != nil {
		return Shelf{}, err
	}
	return readSnapshot(ctx, s.reader, func(queries *sqlc.Queries) (Shelf, error) {
		if err := checkShelfLibrary(ctx, queries, viewer, libraryID); err != nil {
			return Shelf{}, err
		}
		row, err := shelfForViewer(ctx, queries, viewer, id)
		if err != nil {
			return Shelf{}, err
		}
		return shelfWithCovers(ctx, queries, viewer, row, libraryIDs...)
	})
}

// maximumBookShelves caps the shelves returned by ListBookShelves.
const maximumBookShelves = 200

// ListBookShelves returns collections that list a visible book, sorted by
// case-insensitive name and ID. The virtual Unshelved view is excluded. A missing
// or invisible book is ErrNotFound.
func (s *Service) ListBookShelves(ctx context.Context, viewer Viewer, bookID int64) ([]Shelf, error) {
	if err := checkViewer(viewer); err != nil {
		return nil, err
	}
	if bookID < 1 {
		return nil, invalid("book ID is invalid")
	}
	return readSnapshot(ctx, s.reader, func(queries *sqlc.Queries) ([]Shelf, error) {
		if _, err := viewerBook(ctx, queries, viewer, bookID); err != nil {
			return nil, err
		}
		rows, err := queries.ShelfListContainingBook(ctx, sqlc.ShelfListContainingBookParams{
			UserID: viewer.UserID, BookID: bookID, PageSize: maximumBookShelves,
		})
		if err != nil {
			return nil, fmt.Errorf("list book shelves: %w", err)
		}
		items := make([]Shelf, 0, len(rows))
		for _, row := range rows {
			shelf, err := shelfWithCovers(ctx, queries, viewer, row)
			if err != nil {
				return nil, err
			}
			items = append(items, shelf)
		}
		return items, nil
	})
}

// CreateShelf creates a personal collection owned by the viewer. Shared and
// rule-driven collections are no longer supported; membership is manual.
func (s *Service) CreateShelf(ctx context.Context, viewer Viewer, input ShelfInput) (Shelf, error) {
	if err := checkViewer(viewer); err != nil {
		return Shelf{}, err
	}
	if err := validateIcon(input.Icon); err != nil {
		return Shelf{}, err
	}
	if input.Kind != "" && input.Kind != "private" {
		return Shelf{}, invalid("collections must be private")
	}
	input.Kind = "private"
	name, err := validateName(input.Name, "shelf name")
	if err != nil {
		return Shelf{}, err
	}
	description, err := shelfDescription(input.Description)
	if err != nil {
		return Shelf{}, err
	}
	owner := viewer.UserID
	var result Shelf
	err = db.WithTx(ctx, s.writer, func(tx *sql.Tx) error {
		queries := sqlc.New(tx)
		if err := checkShelfName(ctx, queries, sqlc.Shelf{Kind: input.Kind, OwnerID: owner}, name); err != nil {
			return err
		}
		now := s.now().UnixMilli()
		row, err := queries.ShelfCreate(ctx, sqlc.ShelfCreateParams{
			Kind: input.Kind, OwnerID: owner, Name: name, Icon: input.Icon, Description: description,
			CreatedBy: sql.NullInt64{Int64: viewer.UserID, Valid: true}, CreatedAt: now, UpdatedAt: now,
		})
		if err != nil {
			return fmt.Errorf("create shelf: %w", err)
		}
		result, err = shelfWithCount(ctx, queries, viewer, row)
		return err
	})
	return result, err
}

// UpdateShelf updates the name, icon, and/or description of a shelf managed by
// the viewer. System shelves only accept description and icon changes.
func (s *Service) UpdateShelf(ctx context.Context, viewer Viewer, id int64, patch ShelfPatch) (Shelf, error) {
	if err := checkViewer(viewer); err != nil {
		return Shelf{}, err
	}
	if id < 1 || !patch.Name.Set && !patch.Icon.Set && !patch.Description.Set {
		return Shelf{}, invalid("shelf ID and at least one update are required")
	}
	if patch.Icon.Set {
		if patch.Icon.Value == nil {
			return Shelf{}, invalid("shelf icon cannot be null")
		}
		if err := validateIcon(*patch.Icon.Value); err != nil {
			return Shelf{}, err
		}
	}
	var name string
	var description sql.NullString
	var err error
	if patch.Name.Set {
		if patch.Name.Value == nil {
			return Shelf{}, invalid("shelf name cannot be null")
		}
		name, err = validateName(*patch.Name.Value, "shelf name")
		if err != nil {
			return Shelf{}, err
		}
	}
	if patch.Description.Set {
		description, err = shelfDescription(patch.Description.Value)
		if err != nil {
			return Shelf{}, err
		}
	}
	var result Shelf
	err = db.WithTx(ctx, s.writer, func(tx *sql.Tx) error {
		queries := sqlc.New(tx)
		row, err := shelfForViewer(ctx, queries, viewer, id)
		if err != nil {
			return err
		}
		if err := checkShelfManager(viewer, row); err != nil {
			return err
		}
		if row.SystemKey.Valid && patch.Name.Set {
			return checkShelfMutable(row)
		}
		if !patch.Name.Set {
			name = row.Name
		}
		icon := row.Icon
		if patch.Icon.Set {
			icon = *patch.Icon.Value
		}
		if !patch.Description.Set {
			description = row.Description
		}
		if !row.SystemKey.Valid {
			if err := checkShelfName(ctx, queries, row, name); err != nil {
				return err
			}
		}
		updated, err := queries.ShelfUpdate(ctx, sqlc.ShelfUpdateParams{
			ID: id, Name: name, Icon: icon, Description: description, UpdatedAt: s.now().UnixMilli(),
		})
		if err != nil {
			return fmt.Errorf("update shelf: %w", err)
		}
		result, err = shelfWithCount(ctx, queries, viewer, updated)
		return err
	})
	return result, err
}

// DeleteShelf deletes a custom shelf managed by the viewer; system shelves are protected.
func (s *Service) DeleteShelf(ctx context.Context, viewer Viewer, id int64) error {
	if err := checkViewer(viewer); err != nil {
		return err
	}
	if id < 1 {
		return invalid("shelf ID is invalid")
	}
	return db.WithTx(ctx, s.writer, func(tx *sql.Tx) error {
		queries := sqlc.New(tx)
		row, err := shelfForViewer(ctx, queries, viewer, id)
		if err != nil {
			return err
		}
		if err := checkShelfManager(viewer, row); err != nil {
			return err
		}
		if err := checkShelfMutable(row); err != nil {
			return err
		}
		deleted, err := queries.ShelfDelete(ctx, id)
		if err != nil {
			return fmt.Errorf("delete shelf: %w", err)
		}
		if deleted != 1 {
			return ErrNotFound
		}
		return nil
	})
}
