package catalog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"pandalibrary/internal/db"
	"pandalibrary/internal/db/sqlc"
)

// Library trash lives in its own column (libraries.deleted_at) instead of a
// separate table, so every live library read filters it out while the row keeps
// its ID, its name, and every book that still points at it.

// RestoreLibraryTx clears the trash flag of one library inside the caller's
// transaction, so the trash service can restore a library in the same batch as
// the book that needs it. Trashed libraries are invisible to the live reads; a
// name or slug that another library has taken in the meantime cannot come back as
// a duplicate, and the administrator is told to purge the conflicting library
// first, because a trashed library cannot be renamed.
func RestoreLibraryTx(ctx context.Context, tx *sql.Tx, viewer Viewer, id, now int64) error {
	if err := checkAdmin(viewer); err != nil {
		return err
	}
	if id < 1 {
		return invalid("library ID is invalid")
	}
	var name, slug string
	err := tx.QueryRowContext(ctx,
		`SELECT name, slug FROM libraries WHERE id = ? AND deleted_at IS NOT NULL AND kind = 'public'`, id).Scan(&name, &slug)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("read trashed library: %w", err)
	}
	// libraries.name and libraries.slug are UNIQUE across trashed rows too, so a live
	// library cannot take this name while it waits in the trash. The check stays so a
	// future schema that limits uniqueness to live rows still rejects a duplicate
	// instead of resurrecting one. Only another trashed row can own the name today,
	// and it is out of reach of UpdateLibrary, so the remedy names the purge.
	if err := checkLibraryUnique(ctx, sqlc.New(tx), id, name, slug); err != nil {
		if errors.Is(err, ErrConflict) {
			return conflict("a library in Trash still uses this name or slug; purge it first")
		}
		return err
	}
	// The default-library setting is never rewritten here. It still stores this ID,
	// and CatalogDefaultLibrarySetting starts honouring it again as soon as the row
	// is live, so a second setting must not be created.
	result, err := tx.ExecContext(ctx,
		`UPDATE libraries SET deleted_at = NULL, updated_at = ? WHERE id = ? AND deleted_at IS NOT NULL AND kind = 'public'`, now, id)
	if err != nil {
		return fmt.Errorf("restore library: %w", err)
	}
	restored, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if restored != 1 {
		return ErrNotFound
	}
	return nil
}

// PurgeLibraryTx permanently deletes one trashed library inside the caller's
// transaction. The library must not own any book, live or trashed, which is what
// CatalogLibraryBookCount guards: books.library_id is ON DELETE RESTRICT. A
// trashed library's books are invisible (active_books excludes them), so they
// cannot be moved or deleted from the catalog while it waits in the trash; the
// only route to an empty library is restore, empty, delete again.
//
// Dependent rows go with the library: library_access and import_jobs.library_id
// are deleted by ON DELETE CASCADE, which is why the import history of a purged
// library disappears. bookheap_items rows survive: target_library_id and
// import_job_id are set to NULL by ON DELETE SET NULL, so a staged file keeps its
// row when the library it was aimed at is purged. A trashed library is already
// absent from CatalogLibraryCount, so the last-library guard only fires when no
// live library is left at all.
func PurgeLibraryTx(ctx context.Context, tx *sql.Tx, viewer Viewer, id int64) error {
	if err := checkAdmin(viewer); err != nil {
		return err
	}
	if id < 1 {
		return invalid("library ID is invalid")
	}
	var trashed int
	err := tx.QueryRowContext(ctx,
		`SELECT 1 FROM libraries WHERE id = ? AND deleted_at IS NOT NULL AND kind = 'public'`, id).Scan(&trashed)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("read trashed library: %w", err)
	}
	queries := sqlc.New(tx)
	count, err := queries.CatalogLibraryBookCount(ctx, id)
	if err != nil {
		return fmt.Errorf("count library books: %w", err)
	}
	if count > 0 {
		return conflict("restore the library first, then remove or move its books before purging it")
	}
	live, err := queries.CatalogLibraryCount(ctx)
	if err != nil {
		return fmt.Errorf("count libraries: %w", err)
	}
	if live < 1 {
		return conflict("the last library cannot be purged")
	}
	purged, err := queries.CatalogPurgeLibrary(ctx, id)
	if err != nil {
		return fmt.Errorf("purge library: %w", err)
	}
	if purged != 1 {
		return ErrNotFound
	}
	return nil
}

// RequireLiveLibraryTx reports ErrNotFound unless the library exists and is not
// trashed. The trash service uses it to validate the destination of a book that
// keeps its placement instead of restoring its own trashed library.
func RequireLiveLibraryTx(ctx context.Context, tx *sql.Tx, id int64) error {
	if id < 1 {
		return invalid("library ID is invalid")
	}
	var live int
	err := tx.QueryRowContext(ctx,
		`SELECT 1 FROM libraries WHERE id = ? AND deleted_at IS NULL`, id).Scan(&live)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("read library: %w", err)
	}
	return nil
}

// RestoreLibrary returns a trashed library and every book it holds to the
// catalog, if its name and slug are still free.
func (s *Service) RestoreLibrary(ctx context.Context, viewer Viewer, id int64) error {
	if err := checkAdmin(viewer); err != nil {
		return err
	}
	err := db.WithTx(ctx, s.writer, func(tx *sql.Tx) error {
		return RestoreLibraryTx(ctx, tx, viewer, id, s.now().UnixMilli())
	})
	if err == nil {
		s.invalidateFileCache()
	}
	return err
}

// PurgeLibrary permanently deletes a trashed library that holds no books,
// together with its access grants and its import history.
func (s *Service) PurgeLibrary(ctx context.Context, viewer Viewer, id int64) error {
	if err := checkAdmin(viewer); err != nil {
		return err
	}
	err := db.WithTx(ctx, s.writer, func(tx *sql.Tx) error {
		return PurgeLibraryTx(ctx, tx, viewer, id)
	})
	if err == nil {
		s.invalidateFileCache()
	}
	return err
}
