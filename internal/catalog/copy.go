package catalog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"pandalibrary/internal/db"
	"pandalibrary/internal/db/sqlc"
	"pandalibrary/internal/search"
)

// CopyBook copies a book into the viewer's other library. A public book becomes
// a private copy on the viewer's own shelf while the public source keeps its ID,
// files, and reading data. A personal book is handed to the injected
// PublicationRequester, which owns the public copy; that copy waits for review
// unless the viewer is an administrator, and the private source is never
// modified.
func (s *Service) CopyBook(ctx context.Context, viewer Viewer, bookID int64) (CopyOutcome, error) {
	if err := checkViewer(viewer); err != nil {
		return CopyOutcome{}, err
	}
	if bookID < 1 {
		return CopyOutcome{}, invalid("book ID is invalid")
	}
	source, sourceLibrary, err := copyBookSource(ctx, s.writer, viewer, bookID)
	if err != nil {
		return CopyOutcome{}, err
	}
	if sourceLibrary.Kind == "personal" {
		return s.copyToPublicLibrary(ctx, viewer, bookID, source, sourceLibrary)
	}
	if sourceLibrary.Kind != "public" {
		return CopyOutcome{}, invalid("books can only be copied from a personal shelf or a public library")
	}
	return s.copyToPersonalShelf(ctx, viewer, bookID)
}

// copyToPublicLibrary offers a personal book to the public library. Every viewer
// may copy their own books; administrators publish immediately.
func (s *Service) copyToPublicLibrary(ctx context.Context, viewer Viewer, bookID int64, source sqlc.ActiveBook, sourceLibrary sqlc.CatalogLibraryIdentityRow) (CopyOutcome, error) {
	if !sourceLibrary.PersonalOwnerID.Valid || sourceLibrary.PersonalOwnerID.Int64 != viewer.UserID {
		return CopyOutcome{}, ErrForbidden
	}
	if !viewer.IsAdmin && (!source.AddedBy.Valid || source.AddedBy.Int64 != viewer.UserID) {
		return CopyOutcome{}, ErrForbidden
	}
	requester := s.publicationRequesterForCopy()
	if requester == nil {
		return CopyOutcome{}, errors.New("publication requester is not configured")
	}
	book, err := s.mutableBook(ctx, viewer, bookID)
	if err != nil {
		return CopyOutcome{}, err
	}
	request, err := requester.RequestPublication(ctx, viewer, bookID)
	if err != nil {
		return CopyOutcome{}, err
	}
	status := "pending_review"
	if viewer.IsAdmin {
		// Administrators publish without review, so the copy goes live now.
		status = "published"
	}
	return CopyOutcome{Status: status, Book: &book, Submission: &request}, nil
}

// copyToPersonalShelf clones a public book into the viewer's personal library.
// The clone reuses the content-addressed blobs and is idempotent: when the shelf
// already holds a book with the same file, the existing book is reported instead
// of creating a second copy.
func (s *Service) copyToPersonalShelf(ctx context.Context, viewer Viewer, bookID int64) (CopyOutcome, error) {
	destinationLibraryID, err := s.EnsurePersonalLibrary(ctx, viewer.UserID)
	if err != nil {
		return CopyOutcome{}, err
	}
	var newBookID, existingBookID int64
	err = db.WithTx(ctx, s.writer, func(tx *sql.Tx) error {
		queries := sqlc.New(tx)
		row, identity, err := copyBookSourceInTx(ctx, queries, viewer, bookID)
		if err != nil {
			return err
		}
		if identity.Kind != "public" {
			return invalid("book is no longer in a public library")
		}
		target, err := libraryIdentityInTx(ctx, queries, destinationLibraryID)
		if err != nil {
			return err
		}
		if target.Kind != "personal" || !target.PersonalOwnerID.Valid || target.PersonalOwnerID.Int64 != viewer.UserID {
			return invalid("public books can only be copied to your own personal shelf")
		}
		if row.LibraryID == destinationLibraryID {
			return invalid("book is already in the destination library")
		}
		existingBookID, err = queries.CatalogBookIDWithFileInLibrary(ctx, sqlc.CatalogBookIDWithFileInLibraryParams{
			BookID: bookID, LibraryID: destinationLibraryID,
		})
		switch {
		case err == nil:
			return nil
		case !errors.Is(err, sql.ErrNoRows):
			return fmt.Errorf("check destination files: %w", err)
		}
		existingBookID = 0
		if s.quota == nil {
			return errors.New("private shelf quota is not configured")
		}
		var files, bytes int64
		if err := tx.QueryRowContext(ctx, `SELECT count(*), coalesce(sum(size_bytes), 0) FROM book_files
			WHERE book_id = ? AND deleted_at IS NULL AND blob_purged_at IS NULL`, bookID).
			Scan(&files, &bytes); err != nil {
			return fmt.Errorf("measure copied book: %w", err)
		}
		if err := s.quota.CheckPersonal(ctx, tx, viewer.UserID, destinationLibraryID, 1, files, bytes); err != nil {
			return err
		}
		now := s.now().UnixMilli()
		owner := sql.NullInt64{Int64: viewer.UserID, Valid: true}
		newBookID, err = queries.CatalogCopyBook(ctx, sqlc.CatalogCopyBookParams{
			LibraryID: destinationLibraryID, AddedBy: owner, CreatedAt: now, UpdatedAt: now,
			OwnerID: owner, BookID: bookID, SourceLibraryID: row.LibraryID,
		})
		if err != nil {
			return fmt.Errorf("copy book: %w", err)
		}
		if err := queries.CatalogCopyBookAuthors(ctx, sqlc.CatalogCopyBookAuthorsParams{
			NewBookID: newBookID, SourceBookID: bookID,
		}); err != nil {
			return fmt.Errorf("copy book authors: %w", err)
		}
		if err := queries.CatalogCopyBookTags(ctx, sqlc.CatalogCopyBookTagsParams{
			NewBookID: newBookID, SourceBookID: bookID,
		}); err != nil {
			return fmt.Errorf("copy book tags: %w", err)
		}
		if err := queries.CatalogCopyBookIdentifiers(ctx, sqlc.CatalogCopyBookIdentifiersParams{
			NewBookID: newBookID, SourceBookID: bookID,
		}); err != nil {
			return fmt.Errorf("copy book identifiers: %w", err)
		}
		if err := queries.CatalogCopyBookTerms(ctx, sqlc.CatalogCopyBookTermsParams{
			NewBookID: newBookID, SourceBookID: bookID,
		}); err != nil {
			return fmt.Errorf("copy book terms: %w", err)
		}
		if err := queries.CatalogCopyBookRatings(ctx, sqlc.CatalogCopyBookRatingsParams{
			NewBookID: newBookID, SourceBookID: bookID,
		}); err != nil {
			return fmt.Errorf("copy book ratings: %w", err)
		}
		if err := queries.CatalogCopyBookFieldSources(ctx, sqlc.CatalogCopyBookFieldSourcesParams{
			NewBookID: newBookID, SourceBookID: bookID,
		}); err != nil {
			return fmt.Errorf("copy book field sources: %w", err)
		}
		if err := queries.CatalogCopyBookFiles(ctx, sqlc.CatalogCopyBookFilesParams{
			NewBookID: newBookID, SourceBookID: bookID, CreatedAt: now,
		}); err != nil {
			return fmt.Errorf("copy book files: %w", err)
		}
		if err := search.IndexBook(ctx, tx, newBookID); err != nil {
			return fmt.Errorf("index copied book: %w", err)
		}
		return nil
	})
	if err != nil {
		return CopyOutcome{}, err
	}
	if existingBookID > 0 {
		return CopyOutcome{Status: "exists", BookID: existingBookID}, nil
	}
	s.invalidateFileCache()
	copied, err := s.GetBook(ctx, viewer, newBookID)
	if err != nil {
		return CopyOutcome{}, err
	}
	return CopyOutcome{Status: "copied", Book: &copied}, nil
}

func copyBookSource(ctx context.Context, database *sql.DB, viewer Viewer, bookID int64) (sqlc.ActiveBook, sqlc.CatalogLibraryIdentityRow, error) {
	type sourceData struct {
		row      sqlc.ActiveBook
		identity sqlc.CatalogLibraryIdentityRow
	}
	result, err := readSnapshot(ctx, database, func(queries *sqlc.Queries) (sourceData, error) {
		row, identity, err := copyBookSourceInTx(ctx, queries, viewer, bookID)
		return sourceData{row: row, identity: identity}, err
	})
	return result.row, result.identity, err
}

func copyBookSourceInTx(ctx context.Context, queries *sqlc.Queries, viewer Viewer, bookID int64) (sqlc.ActiveBook, sqlc.CatalogLibraryIdentityRow, error) {
	row, err := viewerBook(ctx, queries, viewer, bookID)
	if err != nil {
		return sqlc.ActiveBook{}, sqlc.CatalogLibraryIdentityRow{}, notFound(fmt.Errorf("get book for copy: %w", err))
	}
	identity, err := libraryIdentityInTx(ctx, queries, row.LibraryID)
	if err != nil {
		return sqlc.ActiveBook{}, sqlc.CatalogLibraryIdentityRow{}, err
	}
	return row, identity, nil
}

func libraryIdentityInTx(ctx context.Context, queries *sqlc.Queries, libraryID int64) (sqlc.CatalogLibraryIdentityRow, error) {
	identity, err := queries.CatalogLibraryIdentity(ctx, libraryID)
	if errors.Is(err, sql.ErrNoRows) {
		return sqlc.CatalogLibraryIdentityRow{}, ErrNotFound
	}
	if err != nil {
		return sqlc.CatalogLibraryIdentityRow{}, fmt.Errorf("read library identity: %w", err)
	}
	return identity, nil
}
