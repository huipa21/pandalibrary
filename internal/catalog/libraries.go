package catalog

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"pandalibrary/internal/db"
	"pandalibrary/internal/db/sqlc"
)

func validateName(value, field string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > 1024 || !utf8.ValidString(value) {
		return "", invalid(field + " must be a nonempty name of at most 1024 bytes")
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return "", invalid(field + " must not contain control characters")
		}
	}
	return value, nil
}

func validateSlug(value string) (string, error) {
	if len(value) == 0 || len(value) > 128 {
		return "", invalid("slug must contain between 1 and 128 characters")
	}
	for i, r := range value {
		isLetterOrDigit := r >= 'a' && r <= 'z' || r >= '0' && r <= '9'
		if !isLetterOrDigit && (r != '-' || i == 0) {
			return "", invalid("slug must start with a lowercase letter or digit and contain only lowercase letters, digits, or hyphens")
		}
	}
	return value, nil
}

func checkLibraryUnique(ctx context.Context, queries *sqlc.Queries, id int64, name, slug string) error {
	names, err := queries.CatalogLibraryNameTaken(ctx, sqlc.CatalogLibraryNameTakenParams{
		Name: name, ExcludeID: id,
	})
	if err != nil {
		return fmt.Errorf("check library name: %w", err)
	}
	slugs, err := queries.CatalogLibrarySlugTaken(ctx, sqlc.CatalogLibrarySlugTakenParams{
		Slug: slug, ExcludeID: id,
	})
	if err != nil {
		return fmt.Errorf("check library slug: %w", err)
	}
	if names != 0 || slugs != 0 {
		// Uniqueness spans trashed rows, so the owner of the name may itself be in the
		// trash: UpdateLibrary cannot rename it there, but purging it frees the name.
		return conflict("library name or slug is already in use; a library in Trash keeps its name and slug until it is purged")
	}
	return nil
}

func libraryInTx(ctx context.Context, queries *sqlc.Queries, viewer Viewer, id int64) (sqlc.Library, error) {
	row, err := queries.CatalogGetLibrary(ctx, sqlc.CatalogGetLibraryParams{
		LibraryID: id, IsAdmin: adminFlag(viewer), UserID: viewer.UserID,
	})
	if err != nil {
		return sqlc.Library{}, notFound(fmt.Errorf("get library: %w", err))
	}
	return row, nil
}

// CreateLibrary creates a library for an administrator with an optional icon identifier.
// An omitted or empty icon uses the client's default icon.
func (s *Service) CreateLibrary(ctx context.Context, viewer Viewer, name, slug string, icons ...string) (Library, error) {
	if err := checkAdmin(viewer); err != nil {
		return Library{}, err
	}
	if len(icons) > 1 {
		return Library{}, invalid("at most one library icon is allowed")
	}
	icon := ""
	if len(icons) == 1 {
		icon = icons[0]
	}
	if err := validateIcon(icon); err != nil {
		return Library{}, err
	}
	name, err := validateName(name, "library name")
	if err != nil {
		return Library{}, err
	}
	slug, err = validateSlug(slug)
	if err != nil {
		return Library{}, err
	}
	var result Library
	err = db.WithTx(ctx, s.writer, func(tx *sql.Tx) error {
		queries := sqlc.New(tx)
		if err := checkLibraryUnique(ctx, queries, 0, name, slug); err != nil {
			return err
		}
		now := s.now().UnixMilli()
		row, err := queries.CatalogCreateLibrary(ctx, sqlc.CatalogCreateLibraryParams{
			Name: name, Slug: slug, Icon: icon, CreatedAt: now, UpdatedAt: now,
		})
		if err != nil {
			return fmt.Errorf("create library: %w", err)
		}
		result = libraryDTO(row)
		return nil
	})
	return result, err
}

// UpdateLibrary changes a library's name, slug, and/or icon.
func (s *Service) UpdateLibrary(ctx context.Context, viewer Viewer, id int64, patch LibraryPatch) (Library, error) {
	if err := checkAdmin(viewer); err != nil {
		return Library{}, err
	}
	if id < 1 || (!patch.Name.Set && !patch.Slug.Set && !patch.Icon.Set) {
		return Library{}, invalid("library ID and at least one update are required")
	}
	if patch.Name.Set && patch.Name.Value == nil || patch.Slug.Set && patch.Slug.Value == nil {
		return Library{}, invalid("library name and slug cannot be null")
	}
	if patch.Icon.Set {
		if patch.Icon.Value == nil {
			return Library{}, invalid("library icon cannot be null")
		}
		if err := validateIcon(*patch.Icon.Value); err != nil {
			return Library{}, err
		}
	}
	var result Library
	err := db.WithTx(ctx, s.writer, func(tx *sql.Tx) error {
		queries := sqlc.New(tx)
		row, err := libraryInTx(ctx, queries, viewer, id)
		if err != nil {
			return err
		}
		name, slug := row.Name, row.Slug
		icon := row.Icon
		if patch.Icon.Set {
			icon = *patch.Icon.Value
		}
		if patch.Name.Set {
			name, err = validateName(*patch.Name.Value, "library name")
			if err != nil {
				return err
			}
		}
		if patch.Slug.Set {
			slug, err = validateSlug(*patch.Slug.Value)
			if err != nil {
				return err
			}
		}
		if err := checkLibraryUnique(ctx, queries, id, name, slug); err != nil {
			return err
		}
		updated, err := queries.CatalogUpdateLibrary(ctx, sqlc.CatalogUpdateLibraryParams{
			ID: id, Name: name, Slug: slug, Icon: icon, UpdatedAt: s.now().UnixMilli(),
		})
		if err != nil {
			return fmt.Errorf("update library: %w", err)
		}
		result, err = libraryWithCount(ctx, queries, viewer, updated)
		return err
	})
	return result, err
}

// DeleteLibrary soft-deletes a library, moving all books and the default setting
// to another library first when a destination is supplied. The last live library
// can never be deleted.
//
// Deletion is restorable: the row keeps its name and slug and only gains a
// deleted_at stamp, and the books inside it are not trashed. Those books vanish
// from every listing because the active_books view filters books whose library
// is trashed, so restoring the library brings them all back untouched.
func (s *Service) DeleteLibrary(ctx context.Context, viewer Viewer, id int64, destinations ...int64) error {
	if err := checkAdmin(viewer); err != nil {
		return err
	}
	if id < 1 {
		return invalid("library ID is invalid")
	}
	if len(destinations) > 1 {
		return invalid("at most one destination library is allowed")
	}
	var destination int64
	if len(destinations) == 1 {
		destination = destinations[0]
		if destination < 1 || destination == id {
			return invalid("destination must be a different library")
		}
	}
	err := db.WithTx(ctx, s.writer, func(tx *sql.Tx) error {
		queries := sqlc.New(tx)
		if _, err := libraryInTx(ctx, queries, viewer, id); err != nil {
			return err
		}
		libraries, err := queries.CatalogLibraryCount(ctx)
		if err != nil {
			return fmt.Errorf("count libraries: %w", err)
		}
		if libraries <= 1 {
			return conflict("the last library cannot be deleted")
		}
		if destination != 0 {
			if _, err := libraryInTx(ctx, queries, viewer, destination); err != nil {
				return err
			}
		}
		count, err := queries.CatalogLibraryBookCount(ctx, id)
		if err != nil {
			return fmt.Errorf("count library books: %w", err)
		}
		if count > 0 && destination == 0 {
			return conflict("choose a destination library for all books")
		}
		setting, err := queries.CatalogDefaultLibrarySetting(ctx)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("read default library: %w", err)
		}
		if err == nil {
			var defaultID *int64
			if err := json.Unmarshal([]byte(setting), &defaultID); err != nil {
				return fmt.Errorf("decode default library setting: %w", err)
			}
			if defaultID != nil && *defaultID < 1 {
				return errors.New("default library setting is invalid")
			}
			if defaultID != nil && *defaultID == id {
				if destination == 0 {
					return conflict("default library must be reconfigured before deletion")
				}
				value, err := json.Marshal(destination)
				if err != nil {
					return fmt.Errorf("encode default library: %w", err)
				}
				if err := queries.CatalogReplaceDefaultLibrary(ctx, sqlc.CatalogReplaceDefaultLibraryParams{
					Value: string(value), UpdatedAt: s.now().UnixMilli(),
				}); err != nil {
					return fmt.Errorf("replace default library: %w", err)
				}
			}
		}
		if destination != 0 {
			if err := queries.CatalogMoveLibraryBooks(ctx, sqlc.CatalogMoveLibraryBooksParams{
				DestinationID: destination, SourceID: id, UpdatedAt: s.now().UnixMilli(),
			}); err != nil {
				return fmt.Errorf("move library books: %w", err)
			}
			if err := queries.CatalogMoveLibraryImports(ctx, sqlc.CatalogMoveLibraryImportsParams{
				DestinationID: destination, SourceID: id,
			}); err != nil {
				return fmt.Errorf("move library imports: %w", err)
			}
			if err := queries.CatalogMoveLibraryHeapTargets(ctx, sqlc.CatalogMoveLibraryHeapTargetsParams{
				DestinationID: sql.NullInt64{Int64: destination, Valid: true},
				SourceID:      sql.NullInt64{Int64: id, Valid: true},
			}); err != nil {
				return fmt.Errorf("move library upload targets: %w", err)
			}
		}
		stamp := s.now().UnixMilli()
		deleted, err := queries.CatalogDeleteLibrary(ctx, sqlc.CatalogDeleteLibraryParams{
			DeletedAt: sql.NullInt64{Int64: stamp, Valid: true},
			UpdatedAt: stamp,
			ID:        id,
		})
		if err != nil {
			return fmt.Errorf("delete library: %w", err)
		}
		if deleted != 1 {
			return ErrNotFound
		}
		return nil
	})
	if err == nil {
		s.invalidateFileCache()
	}
	return err
}

// ListAccess returns a library's administrator-visible access grants.
func (s *Service) ListAccess(ctx context.Context, viewer Viewer, libraryID int64, options PageOptions) (Page[AccessEntry], error) {
	if err := checkAdmin(viewer); err != nil {
		return Page[AccessEntry]{}, err
	}
	if libraryID < 1 {
		return Page[AccessEntry]{}, invalid("library ID is invalid")
	}
	scope := fmt.Sprintf("%s:%d", viewerScope(viewer), libraryID)
	limit, after, err := parsePage(options, "library_access", scope, "")
	if err != nil {
		return Page[AccessEntry]{}, err
	}
	return readSnapshot(ctx, s.reader, func(queries *sqlc.Queries) (Page[AccessEntry], error) {
		if _, err := libraryInTx(ctx, queries, viewer, libraryID); err != nil {
			return Page[AccessEntry]{}, err
		}
		rows, err := queries.CatalogListLibraryAccess(ctx, sqlc.CatalogListLibraryAccessParams{
			LibraryID: libraryID, AfterID: after.ID, PageSize: int64(limit + 1),
		})
		if err != nil {
			return Page[AccessEntry]{}, fmt.Errorf("list library access: %w", err)
		}
		rows, next, err := paginate(rows, limit, func(row sqlc.CatalogListLibraryAccessRow) cursor {
			return cursor{Version: 1, Kind: "library_access", Scope: scope, ID: row.UserID}
		})
		if err != nil {
			return Page[AccessEntry]{}, err
		}
		items := make([]AccessEntry, 0, len(rows))
		for _, row := range rows {
			items = append(items, AccessEntry{UserID: row.UserID, GrantedAt: utcMillis(row.GrantedAt)})
		}
		return Page[AccessEntry]{Items: items, NextCursor: next}, nil
	})
}

// SetAccess grants or revokes a regular user's library access.
func (s *Service) SetAccess(ctx context.Context, viewer Viewer, libraryID, userID int64, grant bool) error {
	if err := checkAdmin(viewer); err != nil {
		return err
	}
	if libraryID < 1 || userID < 1 {
		return invalid("library and user IDs must be positive")
	}
	err := db.WithTx(ctx, s.writer, func(tx *sql.Tx) error {
		queries := sqlc.New(tx)
		if _, err := libraryInTx(ctx, queries, viewer, libraryID); err != nil {
			return err
		}
		role, err := queries.CatalogUserRole(ctx, userID)
		if err != nil {
			return notFound(fmt.Errorf("get grant user: %w", err))
		}
		if grant {
			if role != "user" {
				return invalid("administrators already have access to every library")
			}
			if err := queries.CatalogGrantLibraryAccess(ctx, sqlc.CatalogGrantLibraryAccessParams{
				LibraryID: libraryID, UserID: userID, GrantedAt: s.now().UnixMilli(),
			}); err != nil {
				return fmt.Errorf("grant library access: %w", err)
			}
		} else if err := queries.CatalogRevokeLibraryAccess(ctx, sqlc.CatalogRevokeLibraryAccessParams{
			LibraryID: libraryID, UserID: userID,
		}); err != nil {
			return fmt.Errorf("revoke library access: %w", err)
		}
		return nil
	})
	if err == nil {
		s.invalidateFileCache()
	}
	return err
}

// ListHiddenBooks returns the viewer's own hidden books with their hide times.
func (s *Service) ListHiddenBooks(ctx context.Context, viewer Viewer, options PageOptions) (Page[HiddenBook], error) {
	if err := checkViewer(viewer); err != nil {
		return Page[HiddenBook]{}, err
	}
	scope := viewerScope(viewer)
	limit, after, err := parsePage(options, "hidden_books", scope, "")
	if err != nil {
		return Page[HiddenBook]{}, err
	}
	return readSnapshot(ctx, s.reader, func(queries *sqlc.Queries) (Page[HiddenBook], error) {
		rows, err := queries.CatalogListHiddenBooks(ctx, sqlc.CatalogListHiddenBooksParams{
			UserID: viewer.UserID, IsAdmin: adminFlag(viewer), AfterID: after.ID, PageSize: int64(limit + 1),
		})
		if err != nil {
			return Page[HiddenBook]{}, fmt.Errorf("list hidden books: %w", err)
		}
		rows, next, err := paginate(rows, limit, func(row sqlc.CatalogListHiddenBooksRow) cursor {
			return cursor{Version: 1, Kind: "hidden_books", Scope: scope, ID: row.BookID}
		})
		if err != nil {
			return Page[HiddenBook]{}, err
		}
		items := make([]HiddenBook, 0, len(rows))
		for _, row := range rows {
			bookRow, err := queries.CatalogVisibleBookForHidden(ctx, sqlc.CatalogVisibleBookForHiddenParams{
				BookID: row.BookID, UserID: viewer.UserID, IsAdmin: adminFlag(viewer),
			})
			if err != nil {
				return Page[HiddenBook]{}, notFound(fmt.Errorf("get hidden book: %w", err))
			}
			book, err := hydrateBook(ctx, queries, viewer, bookRow, true)
			if err != nil {
				return Page[HiddenBook]{}, err
			}
			items = append(items, HiddenBook{Book: book, HiddenAt: utcMillis(row.HiddenAt)})
		}
		return Page[HiddenBook]{Items: items, NextCursor: next}, nil
	})
}

// SetHidden hides or unhides a book for the viewer's own account. Hiding requires
// visibility so an invisible book is not disclosed; unhiding is idempotent.
func (s *Service) SetHidden(ctx context.Context, viewer Viewer, bookID int64, hidden bool) error {
	if err := checkViewer(viewer); err != nil {
		return err
	}
	if bookID < 1 {
		return invalid("book ID is invalid")
	}
	err := db.WithTx(ctx, s.writer, func(tx *sql.Tx) error {
		queries := sqlc.New(tx)
		if hidden {
			if _, err := queries.CatalogVisibleBookForHidden(ctx, sqlc.CatalogVisibleBookForHiddenParams{
				BookID: bookID, UserID: viewer.UserID, IsAdmin: adminFlag(viewer),
			}); err != nil {
				return notFound(fmt.Errorf("get hidden book: %w", err))
			}
			if err := queries.CatalogHideBook(ctx, sqlc.CatalogHideBookParams{
				UserID: viewer.UserID, BookID: bookID,
				HiddenBy: sql.NullInt64{Int64: viewer.UserID, Valid: true}, CreatedAt: s.now().UnixMilli(),
			}); err != nil {
				return fmt.Errorf("hide book: %w", err)
			}
			return nil
		}
		count, err := queries.CatalogBookRowExists(ctx, bookID)
		if err != nil {
			return fmt.Errorf("check unhidden book: %w", err)
		}
		if count == 0 {
			return ErrNotFound
		}
		if err := queries.CatalogUnhideBook(ctx, sqlc.CatalogUnhideBookParams{
			UserID: viewer.UserID, BookID: bookID,
		}); err != nil {
			return fmt.Errorf("unhide book: %w", err)
		}
		return nil
	})
	if err == nil {
		s.invalidateFileCache()
	}
	return err
}
