package catalog

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"pandalibrary/internal/db"
	"pandalibrary/internal/db/sqlc"
)

const (
	defaultArchivedPageLimit = 50
	maxArchivedPageLimit     = 200
)

// ArchivedBook is the metadata-only catalog row of an archived book.
type ArchivedBook struct {
	ID          int64     `json:"id"`
	Title       string    `json:"title"`
	LibraryID   int64     `json:"library_id"`
	LibraryName string    `json:"library_name"`
	Authors     []string  `json:"authors"`
	ArchivedAt  time.Time `json:"archived_at"`
}

// ArchivedBooks is the admin archive listing envelope.
type ArchivedBooks struct {
	Items      []ArchivedBook `json:"items"`
	Total      int64          `json:"total"`
	NextCursor string         `json:"next_cursor"`
}

// ArchiveBook hides a book from the catalog without touching its content. Only
// administrators may archive, and the book must be a live, unarchived row.
func (s *Service) ArchiveBook(ctx context.Context, viewer Viewer, id int64) error {
	if err := checkAdmin(viewer); err != nil {
		return err
	}
	if id < 1 {
		return invalid("book ID is invalid")
	}
	now := s.now().UnixMilli()
	err := db.WithTx(ctx, s.writer, func(tx *sql.Tx) error {
		rows, err := sqlc.New(tx).AdminArchiveBook(ctx, sqlc.AdminArchiveBookParams{
			ArchivedAt: sql.NullInt64{Int64: now, Valid: true},
			UpdatedAt:  now,
			BookID:     id,
		})
		if err != nil {
			return fmt.Errorf("archive book: %w", err)
		}
		if rows == 0 {
			return ErrNotFound
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.invalidateFileCache()
	return nil
}

// UnarchiveBook returns an archived book to the catalog.
func (s *Service) UnarchiveBook(ctx context.Context, viewer Viewer, id int64) error {
	if err := checkAdmin(viewer); err != nil {
		return err
	}
	if id < 1 {
		return invalid("book ID is invalid")
	}
	now := s.now().UnixMilli()
	err := db.WithTx(ctx, s.writer, func(tx *sql.Tx) error {
		rows, err := sqlc.New(tx).AdminUnarchiveBook(ctx, sqlc.AdminUnarchiveBookParams{
			UpdatedAt: now,
			BookID:    id,
		})
		if err != nil {
			return fmt.Errorf("unarchive book: %w", err)
		}
		if rows == 0 {
			return ErrNotFound
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.invalidateFileCache()
	return nil
}

// ListArchivedBooks returns a page of archived books for the admin archive
// view. The cursor is "<archived_at_unix_millis>_<id>"; Total counts every
// archived book, not just the page.
func (s *Service) ListArchivedBooks(ctx context.Context, viewer Viewer, cursor string, limit int) (ArchivedBooks, error) {
	if err := checkAdmin(viewer); err != nil {
		return ArchivedBooks{}, err
	}
	if limit <= 0 {
		limit = defaultArchivedPageLimit
	}
	if limit > maxArchivedPageLimit {
		limit = maxArchivedPageLimit
	}
	afterArchivedAt, afterID, err := parseArchivedBooksCursor(cursor)
	if err != nil {
		return ArchivedBooks{}, err
	}
	return readSnapshot(ctx, s.reader, func(queries *sqlc.Queries) (ArchivedBooks, error) {
		rows, err := queries.AdminArchivedBooks(ctx, sqlc.AdminArchivedBooksParams{
			AfterArchivedAt: afterArchivedAt, AfterID: afterID, PageLimit: int64(limit),
		})
		if err != nil {
			return ArchivedBooks{}, fmt.Errorf("list archived books: %w", err)
		}
		total, err := queries.AdminCountArchivedBooks(ctx)
		if err != nil {
			return ArchivedBooks{}, fmt.Errorf("count archived books: %w", err)
		}
		items := make([]ArchivedBook, 0, len(rows))
		for _, row := range rows {
			authors := []string{}
			if err := json.Unmarshal([]byte(row.AuthorsJson), &authors); err != nil {
				return ArchivedBooks{}, fmt.Errorf("decode archived book authors: %w", err)
			}
			if authors == nil {
				authors = []string{}
			}
			archivedAt := time.Time{}
			if row.ArchivedAt.Valid {
				archivedAt = utcMillis(row.ArchivedAt.Int64)
			}
			items = append(items, ArchivedBook{
				ID: row.ID, Title: row.Title, LibraryID: row.LibraryID,
				LibraryName: row.LibraryName, Authors: authors, ArchivedAt: archivedAt,
			})
		}
		next := ""
		if len(rows) == limit {
			if last := rows[len(rows)-1]; last.ArchivedAt.Valid {
				next = fmt.Sprintf("%d_%d", last.ArchivedAt.Int64, last.ID)
			}
		}
		return ArchivedBooks{Items: items, Total: total, NextCursor: next}, nil
	})
}

// parseArchivedBooksCursor decodes "<archived_at_unix_millis>_<id>" into the
// keyset position. An empty cursor starts at the first page.
func parseArchivedBooksCursor(raw string) (int64, int64, error) {
	if raw == "" {
		return 0, 0, nil
	}
	at, id, ok := strings.Cut(raw, "_")
	if !ok {
		return 0, 0, invalid("archive cursor is invalid")
	}
	archivedAt, err := strconv.ParseInt(at, 10, 64)
	if err != nil || archivedAt < 1 {
		return 0, 0, invalid("archive cursor is invalid")
	}
	bookID, err := strconv.ParseInt(id, 10, 64)
	if err != nil || bookID < 1 {
		return 0, 0, invalid("archive cursor is invalid")
	}
	return archivedAt, bookID, nil
}
