// Package trash provides transactional recovery and disposal of deleted items.
package trash

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"pandalibrary/internal/catalog"
	"pandalibrary/internal/db"
	"pandalibrary/internal/search"
)

type Item struct {
	ID        string `json:"id"`
	Type      string `json:"type"`
	Title     string `json:"title"`
	Subtitle  string `json:"subtitle,omitempty"`
	RestoreTo string `json:"restoreTo,omitempty"`
	DeletedAt string `json:"deletedAt"`
}

type Ref struct {
	ID string `json:"id"`
	// Type selects the record family that owns the mutation and accepts every
	// item type plus the legacy file/annotation names.
	Type string `json:"type"`
}

type Service struct{ writer *sql.DB }

func NewService(writer *sql.DB) *Service { return &Service{writer: writer} }

const visibleBook = `(b.visibility = 'public' OR b.owner_id = ? OR
	(b.visibility = 'library' AND (? = 1 OR EXISTS
	(SELECT 1 FROM library_access la WHERE la.library_id = b.library_id AND la.user_id = ?))))
	AND NOT EXISTS (SELECT 1 FROM book_hidden bh WHERE bh.book_id = b.id AND bh.user_id = ?)`

const visibleDeletedReview = `((r.user_id = ? AND r.deleted_by = r.user_id) OR
	(? = 1 AND COALESCE(r.deleted_by, 0) != r.user_id))`

// Trash item types are exclusive: each trashed record is named by exactly one
// type. Books: book | format. Wordbooks: wordbook | word | phrase | sentence |
// passage. Highlights: highlight | underline | strikeout, where a highlight that
// carries a comment body is a note instead. Notes: note (a highlight comment or a
// PDF page annotation) | review. GET /api/v1/trash accepts these names repeated
// (`?filter=book&filter=format`) and returns their union.
var itemTypes = []string{"book", "format", "wordbook", "word", "phrase", "sentence", "passage",
	"highlight", "underline", "strikeout", "note", "review"}

var entryKinds = []string{"word", "phrase", "sentence", "passage"}

// highlightStyles are the persisted highlights.style values.
var highlightStyles = []string{"highlight", "underline", "strikeout"}

// annotationFilters are the exclusive item types backed by annotation records.
var annotationFilters = append(append([]string{}, highlightStyles...), "note", "review")

var annotationTables = map[string]string{
	"highlight": "highlights", "page": "page_annotations",
}

// entryPrefix keeps wordbook entry IDs distinct from wordbook IDs in Ref.ID.
const entryPrefix = "entry:"

const (
	familyBook       = "book"
	familyFile       = "file"
	familyWordbook   = "wordbook"
	familyEntry      = "entry"
	familyAnnotation = "annotation"
)

// refFamilies maps every accepted Ref.Type to the record family that owns the
// mutation. The legacy file and annotation names stay accepted for older clients.
var refFamilies = map[string]string{
	"book": familyBook, "file": familyFile, "format": familyFile, "wordbook": familyWordbook,
	"word": familyEntry, "phrase": familyEntry, "sentence": familyEntry, "passage": familyEntry,
	"annotation": familyAnnotation, "highlight": familyAnnotation, "underline": familyAnnotation,
	"strikeout": familyAnnotation, "note": familyAnnotation, "review": familyAnnotation,
}

// expandFilters resolves the requested filters to canonical item types. An empty
// request selects everything, and the single legacy `?type=` names still expand to
// their canonical types so existing clients keep working.
func expandFilters(filters []string) (map[string]bool, error) {
	selected := make(map[string]bool, len(itemTypes))
	if len(filters) == 0 {
		for _, typ := range itemTypes {
			selected[typ] = true
		}
		return selected, nil
	}
	for _, filter := range filters {
		switch filter {
		case "file":
			selected["format"] = true
		case "annotation":
			for _, typ := range annotationFilters {
				selected[typ] = true
			}
		default:
			if !slices.Contains(itemTypes, filter) {
				return nil, fmt.Errorf("%w: invalid trash filter %q", catalog.ErrInvalid, filter)
			}
			selected[filter] = true
		}
	}
	return selected, nil
}

func admin(v catalog.Viewer) int {
	if v.IsAdmin {
		return 1
	}
	return 0
}

func (s *Service) List(ctx context.Context, v catalog.Viewer, filters []string, query string) ([]Item, error) {
	if v.UserID <= 0 {
		return nil, fmt.Errorf("%w: invalid trash filter", catalog.ErrInvalid)
	}
	selected, err := expandFilters(filters)
	if err != nil {
		return nil, err
	}
	items := []Item{}
	appendRows := func(rows *sql.Rows, typ, prefix string) error {
		defer rows.Close()
		for rows.Next() {
			var id, title, subtitle, restoreTo string
			var deleted int64
			if err := rows.Scan(&id, &title, &subtitle, &restoreTo, &deleted); err != nil {
				return err
			}
			if query != "" && !strings.Contains(strings.ToLower(title+" "+subtitle), strings.ToLower(query)) {
				continue
			}
			if typ == "format" {
				title = fileBaseName(title)
			}
			items = append(items, Item{ID: prefix + id, Type: typ, Title: title, Subtitle: subtitle, RestoreTo: restoreTo,
				DeletedAt: time.UnixMilli(deleted).UTC().Format("2006-01-02T15:04:05.000Z")})
		}
		return rows.Err()
	}
	run := func(typ, prefix, statement string, args ...any) error {
		if !selected[typ] {
			return nil
		}
		rows, err := s.writer.QueryContext(ctx, statement, args...)
		if err != nil {
			return err
		}
		return appendRows(rows, typ, prefix)
	}
	if v.IsAdmin {
		if err := run("book", "", `SELECT CAST(b.id AS TEXT), b.title, COALESCE(b.subtitle,''), COALESCE(l.name,''), b.deleted_at
			FROM books b LEFT JOIN libraries l ON l.id = b.library_id
			WHERE b.deleted_at IS NOT NULL AND `+visibleBook,
			v.UserID, admin(v), v.UserID, v.UserID); err != nil {
			return nil, err
		}
		if err := run("format", "", `SELECT CAST(f.id AS TEXT),
			COALESCE(NULLIF(f.original_filename, ''), b.title || '.' || f.format),
			b.title || ' · ' || upper(f.format),
			COALESCE(b.title || ' · ' || l.name, b.title),
			f.deleted_at
			FROM book_files f JOIN active_books b ON b.id = f.book_id
			LEFT JOIN libraries l ON l.id = b.library_id
			WHERE f.deleted_at IS NOT NULL AND `+visibleBook,
			v.UserID, admin(v), v.UserID, v.UserID); err != nil {
			return nil, err
		}
	}
	if err := run("wordbook", "", `SELECT CAST(id AS TEXT), name, '', '', deleted_at FROM wordbooks WHERE user_id = ? AND deleted_at IS NOT NULL`, v.UserID); err != nil {
		return nil, err
	}
	// An entry is listed only while its wordbook is live, mirroring files of a live book.
	for _, kind := range entryKinds {
		if err := run(kind, "entry:", `SELECT CAST(e.id AS TEXT), e.text, w.name, w.name, e.deleted_at
			FROM wordbook_entries e JOIN wordbooks w ON w.id = e.wordbook_id
			WHERE w.user_id = ? AND w.deleted_at IS NULL AND e.deleted_at IS NOT NULL AND e.kind = ?`, v.UserID, kind); err != nil {
			return nil, err
		}
	}
	for _, style := range highlightStyles {
		if err := run(style, "highlight:", `SELECT a.id, a.text, b.title, COALESCE(b.title || ' · ' || l.name, b.title), a.deleted_at
			FROM highlights a JOIN active_books b ON b.id = a.book_id LEFT JOIN libraries l ON l.id = b.library_id
			WHERE a.user_id = ? AND a.deleted_at IS NOT NULL AND a.purged = 0 AND a.body_md = '' AND a.style = ? AND `+visibleBook,
			v.UserID, style, v.UserID, admin(v), v.UserID, v.UserID); err != nil {
			return nil, err
		}
	}
	if err := run("note", "highlight:", `SELECT a.id, a.text, b.title, COALESCE(b.title || ' · ' || l.name, b.title), a.deleted_at
		FROM highlights a JOIN active_books b ON b.id = a.book_id LEFT JOIN libraries l ON l.id = b.library_id
		WHERE a.user_id = ? AND a.deleted_at IS NOT NULL AND a.purged = 0 AND a.body_md <> '' AND `+visibleBook,
		v.UserID, v.UserID, admin(v), v.UserID, v.UserID); err != nil {
		return nil, err
	}
	if err := run("note", "page:", `SELECT a.id, COALESCE(json_extract(a.data, '$.text'), a.kind), b.title,
		COALESCE(b.title || ' · ' || l.name, b.title), a.deleted_at FROM page_annotations a
		JOIN active_books b ON b.id = a.book_id LEFT JOIN libraries l ON l.id = b.library_id
		WHERE a.user_id = ? AND a.deleted_at IS NOT NULL AND a.purged = 0 AND `+visibleBook,
		v.UserID, v.UserID, admin(v), v.UserID, v.UserID); err != nil {
		return nil, err
	}
	if err := run("review", "review:", `SELECT CAST(r.id AS TEXT), r.body, b.title, COALESCE(b.title || ' · ' || l.name, b.title), r.deleted_at
		FROM trash_reviews r JOIN active_books b ON b.id = r.book_id LEFT JOIN libraries l ON l.id = b.library_id
		WHERE `+visibleDeletedReview+` AND `+visibleBook,
		v.UserID, admin(v), v.UserID, admin(v), v.UserID, v.UserID); err != nil {
		return nil, err
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].DeletedAt == items[j].DeletedAt {
			if items[i].Type == items[j].Type {
				return items[i].ID < items[j].ID
			}
			return items[i].Type < items[j].Type
		}
		return items[i].DeletedAt > items[j].DeletedAt
	})
	return items, nil
}

// Apply changes all requested items atomically; unavailable items abort the batch.
func (s *Service) Apply(ctx context.Context, v catalog.Viewer, refs []Ref, restore bool) error {
	if v.UserID <= 0 || len(refs) == 0 || len(refs) > 500 {
		return fmt.Errorf("%w: supply between 1 and 500 items", catalog.ErrInvalid)
	}
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, ref := range refs {
		if err := applyOne(ctx, tx, v, ref, restore); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func positiveID(id string) (int64, error) {
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil || n <= 0 || strconv.FormatInt(n, 10) != id {
		return 0, fmt.Errorf("%w: invalid item ID", catalog.ErrInvalid)
	}
	return n, nil
}

func fileBaseName(name string) string {
	name = strings.ReplaceAll(strings.TrimSpace(name), `\`, "/")
	if slash := strings.LastIndex(name, "/"); slash >= 0 {
		name = name[slash+1:]
	}
	return name
}

func changed(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return catalog.ErrNotFound
	}
	return nil
}

// applyEntry restores or purges one soft-deleted wordbook entry. The Ref type
// names the entry kind for display only; the ID decides which row is touched.
func applyEntry(ctx context.Context, tx *sql.Tx, v catalog.Viewer, ref Ref, restore bool) error {
	rawID, ok := strings.CutPrefix(ref.ID, entryPrefix)
	if !ok {
		return fmt.Errorf("%w: invalid wordbook entry ID", catalog.ErrInvalid)
	}
	id, err := positiveID(rawID)
	if err != nil {
		return err
	}
	var wordbookID int64
	err = tx.QueryRowContext(ctx, `SELECT e.wordbook_id FROM wordbook_entries e JOIN wordbooks w ON w.id = e.wordbook_id
		WHERE e.id = ? AND w.user_id = ? AND w.deleted_at IS NULL AND e.deleted_at IS NOT NULL`, id, v.UserID).Scan(&wordbookID)
	if errors.Is(err, sql.ErrNoRows) {
		return catalog.ErrNotFound
	}
	if err != nil {
		return err
	}
	if restore {
		if err := changed(tx.ExecContext(ctx, `UPDATE wordbook_entries SET deleted_at = NULL WHERE id = ? AND deleted_at IS NOT NULL`, id)); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE wordbooks SET updated_at = ? WHERE id = ?`, time.Now().UTC().Format(time.RFC3339Nano), wordbookID)
		return err
	}
	return changed(tx.ExecContext(ctx, `DELETE FROM wordbook_entries WHERE id = ? AND deleted_at IS NOT NULL`, id))
}

func applyOne(ctx context.Context, tx *sql.Tx, v catalog.Viewer, ref Ref, restore bool) error {
	switch refFamilies[ref.Type] {
	case familyBook:
		if !v.IsAdmin {
			return catalog.ErrForbidden
		}
		id, err := positiveID(ref.ID)
		if err != nil {
			return err
		}
		var exists int
		err = tx.QueryRowContext(ctx, `SELECT 1 FROM books b WHERE b.id=? AND b.deleted_at IS NOT NULL AND `+visibleBook,
			id, v.UserID, admin(v), v.UserID, v.UserID).Scan(&exists)
		if errors.Is(err, sql.ErrNoRows) {
			return catalog.ErrNotFound
		}
		if err != nil {
			return err
		}
		if restore {
			if err := changed(tx.ExecContext(ctx, `UPDATE books SET deleted_at = NULL WHERE id = ? AND deleted_at IS NOT NULL`, id)); err != nil {
				return err
			}
			// A book is not restorable without its files. This also repairs books
			// whose files were trashed individually before the parent was removed.
			if _, err := tx.ExecContext(ctx, `UPDATE book_files SET deleted_at = NULL WHERE book_id = ? AND deleted_at IS NOT NULL`, id); err != nil {
				return err
			}
			if err := search.IndexBook(ctx, tx, id); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO highlights_fts(rowid,text,body,user_id,book_id)
				SELECT seq,text,body_md,user_id,book_id FROM highlights WHERE book_id = ? AND deleted_at IS NULL`, id); err != nil {
				return err
			}
			return nil
		}
		rows, err := tx.QueryContext(ctx, `SELECT author_id FROM book_authors WHERE book_id = ?`, id)
		if err != nil {
			return err
		}
		var authors []int64
		for rows.Next() {
			var author int64
			if err := rows.Scan(&author); err != nil {
				rows.Close()
				return err
			}
			authors = append(authors, author)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM dictionary_words WHERE book_id = ?`, id); err != nil {
			return fmt.Errorf("clear word lookup history: %w", err)
		}
		if err := changed(tx.ExecContext(ctx, `DELETE FROM books WHERE id = ? AND deleted_at IS NOT NULL`, id)); err != nil {
			return err
		}
		for _, author := range authors {
			if _, err := tx.ExecContext(ctx, `DELETE FROM authors WHERE id = ? AND NOT EXISTS (SELECT 1 FROM book_authors WHERE author_id = ?)`, author, author); err != nil {
				return err
			}
		}
		return nil
	case familyFile:
		if !v.IsAdmin {
			return catalog.ErrForbidden
		}
		id, err := positiveID(ref.ID)
		if err != nil {
			return err
		}
		var bookID int64
		err = tx.QueryRowContext(ctx, `SELECT f.book_id FROM book_files f
			JOIN active_books b ON b.id = f.book_id
			WHERE f.id = ? AND f.deleted_at IS NOT NULL AND `+visibleBook,
			id, v.UserID, admin(v), v.UserID, v.UserID).Scan(&bookID)
		if errors.Is(err, sql.ErrNoRows) {
			return catalog.ErrNotFound
		}
		if err != nil {
			return err
		}
		if restore {
			if err := changed(tx.ExecContext(ctx, `UPDATE book_files SET deleted_at = NULL WHERE id = ? AND deleted_at IS NOT NULL`, id)); err != nil {
				return err
			}
		} else if err := changed(tx.ExecContext(ctx, `DELETE FROM book_files WHERE id = ? AND deleted_at IS NOT NULL`, id)); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE books SET updated_at = ? WHERE id = ?`, time.Now().UTC().UnixMilli(), bookID)
		return err
	case familyWordbook:
		id, err := positiveID(ref.ID)
		if err != nil {
			return err
		}
		if restore {
			return changed(tx.ExecContext(ctx, `UPDATE wordbooks SET deleted_at = NULL WHERE id = ? AND user_id = ? AND deleted_at IS NOT NULL`, id, v.UserID))
		}
		return changed(tx.ExecContext(ctx, `DELETE FROM wordbooks WHERE id = ? AND user_id = ? AND deleted_at IS NOT NULL`, id, v.UserID))
	case familyEntry:
		return applyEntry(ctx, tx, v, ref, restore)
	case familyAnnotation:
		parts := strings.SplitN(ref.ID, ":", 2)
		if len(parts) != 2 || parts[1] == "" {
			return fmt.Errorf("%w: invalid annotation ID", catalog.ErrInvalid)
		}
		if parts[0] == "review" {
			return applyReview(ctx, tx, v, parts[1], restore)
		}
		if annotationTables[parts[0]] == "" {
			return fmt.Errorf("%w: invalid annotation ID", catalog.ErrInvalid)
		}
		table := annotationTables[parts[0]]
		var updated int64
		err := tx.QueryRowContext(ctx, `SELECT a.updated_at FROM `+table+` a JOIN active_books b ON b.id = a.book_id
			WHERE a.id = ? AND a.user_id = ? AND a.deleted_at IS NOT NULL AND a.purged = 0 AND `+visibleBook,
			parts[1], v.UserID, v.UserID, admin(v), v.UserID, v.UserID).Scan(&updated)
		if errors.Is(err, sql.ErrNoRows) {
			return catalog.ErrNotFound
		}

		if err != nil {
			return err
		}
		if restore {
			rev, err := db.NextRev(ctx, tx)
			if err != nil {
				return err
			}
			stamp := max(time.Now().UTC().UnixMilli(), updated+1)
			if err := changed(tx.ExecContext(ctx, `UPDATE `+table+` SET deleted_at = NULL, updated_at = ?, rev = ? WHERE id = ? AND user_id = ? AND deleted_at IS NOT NULL AND purged = 0`, stamp, rev, parts[1], v.UserID)); err != nil {
				return err
			}
			if table != "highlights" {
				return nil
			}
			_, err = tx.ExecContext(ctx, `INSERT INTO highlights_fts(rowid,text,body,user_id,book_id)
				SELECT seq,text,body_md,user_id,book_id FROM highlights WHERE id = ?`, parts[1])
			return err
		}
		// Keep a content-free sync tombstone so offline devices cannot resurrect the item.
		scrub := map[string]string{
			"highlights":       `text='', body_md='', chapter=NULL, locator='{}'`,
			"page_annotations": `data='{}', locator='{}', asset_sha256=NULL`,
		}[table]
		if err := changed(tx.ExecContext(ctx, `UPDATE `+table+` SET purged=1, `+scrub+` WHERE id=? AND user_id=? AND deleted_at IS NOT NULL AND purged=0`, parts[1], v.UserID)); err != nil {
			return err
		}
		return nil
	default:
		return fmt.Errorf("%w: invalid item type", catalog.ErrInvalid)
	}
}
