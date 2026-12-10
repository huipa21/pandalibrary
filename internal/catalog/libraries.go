package catalog

import (
	"context"
	"database/sql"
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
		LibraryID: id, UserID: viewer.UserID,
	})
	if err != nil {
		return sqlc.Library{}, notFound(fmt.Errorf("get library: %w", err))
	}
	return row, nil
}

// EnsurePublicLibrary restores the single public library if a database was
// rebuilt without the baseline seed. It is idempotent and runs at startup.
func (s *Service) EnsurePublicLibrary(ctx context.Context) error {
	if err := db.WithTx(ctx, s.writer, func(tx *sql.Tx) error {
		return sqlc.New(tx).CatalogEnsurePublicLibrary(ctx)
	}); err != nil {
		return fmt.Errorf("ensure public library: %w", err)
	}
	return nil
}

// EnsurePersonalLibrary returns the user's personal library, creating it when
// missing. Account creation provisions the same deterministic library inside its
// own transaction; this remains available for repair or backfill. The
// deterministic name/slug keep the globally unique libraries.name and
// libraries.slug constraints intact.
func (s *Service) EnsurePersonalLibrary(ctx context.Context, userID int64) (int64, error) {
	if userID < 1 {
		return 0, invalid("user ID is invalid")
	}
	var libraryID int64
	err := db.WithTx(ctx, s.writer, func(tx *sql.Tx) error {
		queries := sqlc.New(tx)
		found, err := queries.CatalogPersonalLibraryID(ctx, userID)
		if err == nil {
			libraryID = found
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("find personal library: %w", err)
		}
		now := s.now().UnixMilli()
		libraryID, err = queries.CatalogCreatePersonalLibrary(ctx, sqlc.CatalogCreatePersonalLibraryParams{
			Name:            fmt.Sprintf("Private Library %d", userID),
			Slug:            fmt.Sprintf("personal-%d", userID),
			PersonalOwnerID: sql.NullInt64{Int64: userID, Valid: true},
			CreatedAt:       now, UpdatedAt: now,
		})
		if err != nil {
			return fmt.Errorf("create personal library: %w", err)
		}
		return nil
	})
	return libraryID, err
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
		if row.Kind != "public" {
			return ErrNotFound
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

// ListHiddenBooks returns the viewer's own hidden books with their hide times.
func (s *Service) ListHiddenBooks(ctx context.Context, viewer Viewer, options PageOptions) (Page[HiddenBook], error) {
	if err := checkViewer(viewer); err != nil {
		return Page[HiddenBook]{}, err
	}
	if !viewer.PrivateShelfUnlocked {
		return Page[HiddenBook]{}, ErrForbidden
	}
	scope := viewerScope(viewer)
	limit, after, err := parsePage(options, "hidden_books", scope, "")
	if err != nil {
		return Page[HiddenBook]{}, err
	}
	return readSnapshot(ctx, s.reader, func(queries *sqlc.Queries) (Page[HiddenBook], error) {
		rows, err := queries.CatalogListHiddenBooks(ctx, sqlc.CatalogListHiddenBooksParams{
			UserID: viewer.UserID, AfterID: after.ID, PageSize: int64(limit + 1),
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
				BookID: row.BookID, UserID: viewer.UserID,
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
		// Hiding is a personal-shelf feature only; public library books can never
		// be hidden. The same check applies to unhide so old public hidden rows
		// cannot be reached through this endpoint.
		row, err := queries.CatalogVisibleBookForHidden(ctx, sqlc.CatalogVisibleBookForHiddenParams{
			BookID: bookID, UserID: viewer.UserID,
		})
		if err != nil {
			return notFound(fmt.Errorf("get hidden book: %w", err))
		}
		identity, err := queries.CatalogLibraryIdentity(ctx, row.LibraryID)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("read library identity: %w", err)
		}
		if identity.Kind != "personal" || !identity.PersonalOwnerID.Valid || identity.PersonalOwnerID.Int64 != viewer.UserID {
			return ErrForbidden
		}
		if hidden {
			if err := queries.CatalogHideBook(ctx, sqlc.CatalogHideBookParams{
				UserID: viewer.UserID, BookID: bookID,
				HiddenBy: sql.NullInt64{Int64: viewer.UserID, Valid: true}, CreatedAt: s.now().UnixMilli(),
			}); err != nil {
				return fmt.Errorf("hide book: %w", err)
			}
			return nil
		}
		// A locked viewer must not be able to reach a hidden book by ID, so an
		// unhide on a hidden row is reported as missing rather than disclosed.
		if !viewer.PrivateShelfUnlocked {
			isHidden, err := queries.CatalogBookHiddenByViewer(ctx, sqlc.CatalogBookHiddenByViewerParams{
				BookID: bookID, UserID: viewer.UserID,
			})
			if err != nil {
				return fmt.Errorf("check hidden book: %w", err)
			}
			if isHidden {
				return ErrNotFound
			}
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
