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
	"unicode"

	"pandalibrary/internal/blobstore"
	"pandalibrary/internal/catalog"
	"pandalibrary/internal/db"
	"pandalibrary/internal/search"
)

type Item struct {
	ID    string `json:"id"`
	Type  string `json:"type"`
	Title string `json:"title"`
	// Body is the markdown comment body of a note. Only highlights.body_md
	// supplies it; every other item type leaves it empty.
	Body      string `json:"body,omitempty"`
	Subtitle  string `json:"subtitle,omitempty"`
	RestoreTo string `json:"restoreTo,omitempty"`
	DeletedAt string `json:"deletedAt"`
	Cover     *Cover `json:"cover,omitempty"`
}

// Cover is the display-only cover of a trash item: the book it belongs to, or
// the wordbook that owns an entry.
type Cover struct {
	Kind  string `json:"kind"`
	ID    int64  `json:"id"`
	Title string `json:"title"`
	// URL is the cover endpoint the server itself builds for a live book or a
	// stored wordbook image. It stays empty where no endpoint can serve the cover.
	URL   string `json:"url,omitempty"`
	Color string `json:"color,omitempty"`
}

// coverColumns are the trailing columns every trash SELECT appends so one scan
// shape serves every item family. hasImage is a non-empty marker that a wordbook
// stores a cover image; the image bytes never enter the trash payload.
type coverColumns struct {
	kind, title, hasImage, color, hash string
	id                                 int64
}

func (c coverColumns) cover() *Cover {
	return coverFor(c.kind, c.id, c.title, c.hasImage, c.color, c.hash)
}

// coverTitle is the searchable title of an item's cover, empty when it has none.
func coverTitle(item Item) string {
	if item.Cover == nil {
		return ""
	}
	return item.Cover.Title
}

// coverFor assembles the cover of one trash row from a shape the server builds
// itself, so no stored string ever reaches Cover.URL. A soft-deleted book has no
// reachable cover endpoint because GET /api/v1/books/{id}/cover answers 404 for
// it, so those rows are selected with an empty hash and keep the URL empty for
// the client's generated cloth cover. A trashed wordbook keeps its cover
// endpoint because that route never filters deleted_at.
func coverFor(kind string, id int64, title, hasImage, color, hash string) *Cover {
	if kind == "" {
		return nil
	}
	url := ""
	switch {
	case kind == "wordbook" && hasImage != "":
		url = fmt.Sprintf("/api/v1/wordbooks/%d/cover", id)
	case kind == "book" && blobstore.ValidHash(hash):
		url = fmt.Sprintf("/api/v1/books/%d/cover", id)
	}
	return &Cover{Kind: kind, ID: id, Title: title, URL: url, Color: color}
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

// annotationItemTypes are the annotation filters backed by highlights or
// page_annotations rows; the remaining filter is the review bridge table.
var annotationItemTypes = append(append([]string{}, highlightStyles...), "note")

var annotationTables = map[string]string{
	"highlight": "highlights", "page": "page_annotations",
}

// annotationScrub clears the content of a purged annotation while keeping the
// tombstone row that stops offline devices from resurrecting it.
var annotationScrub = map[string]string{
	"highlights":       `text='', body_md='', chapter=NULL, locator='{}'`,
	"page_annotations": `data='{}', locator='{}', asset_sha256=NULL`,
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

// List returns the viewer's trashed items in deletion order. Annotations that
// repeat the same normalized text in one book are folded to one canonical row,
// and both the annotation filter and the search query narrow that folded set
// instead of re-admitting an older duplicate, exactly like the mutation path.
// Annotation search compares folded text, so listing and mutation always agree.
func (s *Service) List(ctx context.Context, v catalog.Viewer, filters []string, query string) ([]Item, error) {
	if v.UserID <= 0 {
		return nil, fmt.Errorf("%w: invalid trash filter", catalog.ErrInvalid)
	}
	selected, err := expandFilters(filters)
	if err != nil {
		return nil, err
	}
	items := []Item{}
	// parent is the title of the joined book or wordbook, which stays searchable
	// even where the listing no longer displays it.
	matches := func(title, subtitle, parent string) bool {
		return query == "" || strings.Contains(strings.ToLower(title+" "+subtitle+" "+parent), strings.ToLower(query))
	}
	needle := strings.ToLower(foldText(query))
	// matchFolded searches the folded annotation set with the same normalization as
	// the duplicate fold, so punctuation in the query cannot drop a survivor whose
	// stored text differs from it. An empty query matches everything. A query that
	// folds to nothing cannot match a folded text, so it falls back to the literal
	// search and reaches the unfoldable rows that carry that text; those rows were
	// never part of a duplicate group, so no duplicate-group loser comes back.
	matchFolded := func(title, subtitle, parent string) bool {
		if query == "" {
			return true
		}
		if needle == "" {
			return matches(title, subtitle, parent)
		}
		return strings.Contains(strings.ToLower(foldText(title+" "+subtitle+" "+parent)), needle)
	}
	appendRows := func(rows *sql.Rows, typ, prefix string) error {
		defer rows.Close()
		for rows.Next() {
			var id, title, subtitle, restoreTo string
			var deleted int64
			var cover coverColumns
			if err := rows.Scan(&id, &title, &subtitle, &restoreTo, &deleted, &cover.kind, &cover.id,
				&cover.title, &cover.hasImage, &cover.color, &cover.hash); err != nil {
				return err
			}
			if !matches(title, subtitle, cover.title) {
				continue
			}
			if typ == "format" {
				title = fileBaseName(title)
			}
			items = append(items, Item{ID: prefix + id, Type: typ, Title: title, Subtitle: subtitle, RestoreTo: restoreTo,
				DeletedAt: deletedStamp(deleted), Cover: cover.cover()})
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
		if err := run("book", "", `SELECT CAST(b.id AS TEXT), b.title, COALESCE(b.subtitle,''), COALESCE(l.name,''), b.deleted_at,
			'book', b.id, b.title, '', '', ''
			FROM books b LEFT JOIN libraries l ON l.id = b.library_id
			WHERE b.deleted_at IS NOT NULL AND `+visibleBook,
			v.UserID, admin(v), v.UserID, v.UserID); err != nil {
			return nil, err
		}
		if err := run("format", "", `SELECT CAST(f.id AS TEXT),
			COALESCE(NULLIF(f.original_filename, ''), b.title || '.' || f.format),
			upper(f.format),
			COALESCE(l.name, ''),
			f.deleted_at,
			'book', b.id, b.title, '', '', COALESCE(b.cover_sha256, '')
			FROM book_files f JOIN active_books b ON b.id = f.book_id
			LEFT JOIN libraries l ON l.id = b.library_id
			WHERE f.deleted_at IS NOT NULL AND `+visibleBook,
			v.UserID, admin(v), v.UserID, v.UserID); err != nil {
			return nil, err
		}
	}
	if err := run("wordbook", "", `SELECT CAST(id AS TEXT), name, '', '', deleted_at,
		'wordbook', id, name, CASE WHEN COALESCE(cover_image, '') = '' THEN '' ELSE '1' END,
		COALESCE(cover_color, ''), ''
		FROM wordbooks WHERE user_id = ? AND deleted_at IS NOT NULL`, v.UserID); err != nil {
		return nil, err
	}
	// An entry is listed only while its wordbook is live, mirroring files of a live book.
	for _, kind := range entryKinds {
		if err := run(kind, "entry:", `SELECT CAST(e.id AS TEXT), e.text, '', '', e.deleted_at,
			'wordbook', w.id, w.name, CASE WHEN COALESCE(w.cover_image, '') = '' THEN '' ELSE '1' END,
			COALESCE(w.cover_color, ''), ''
			FROM wordbook_entries e JOIN wordbooks w ON w.id = e.wordbook_id
			WHERE w.user_id = ? AND w.deleted_at IS NULL AND e.deleted_at IS NOT NULL AND e.kind = ?`, v.UserID, kind); err != nil {
			return nil, err
		}
	}
	// Annotation candidates are collected regardless of the requested annotation
	// filter and the query, so duplicate folding always sees the whole group, and
	// the search runs on the folded survivor only. Otherwise a query that selects
	// one textual variant would list a row the mutation path rejects.
	if wantsAnnotationRows(selected) {
		rows, err := s.annotationRows(ctx, v)
		if err != nil {
			return nil, err
		}
		for _, item := range foldAnnotations(rows, selected) {
			if matchFolded(item.Title, item.Subtitle, coverTitle(item)) {
				items = append(items, item)
			}
		}
	}
	if err := run("review", "review:", `SELECT CAST(r.id AS TEXT), r.body, '', '', r.deleted_at,
		'book', b.id, b.title, '', '', COALESCE(b.cover_sha256, '')
		FROM trash_reviews r JOIN active_books b ON b.id = r.book_id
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

func deletedStamp(millis int64) string {
	return time.UnixMilli(millis).UTC().Format("2006-01-02T15:04:05.000Z")
}

func annotationItemID(table, id string) string {
	if table == "highlights" {
		return "highlight:" + id
	}
	return "page:" + id
}

// foldText normalizes annotation text for duplicate grouping: inner whitespace
// runs collapse to a single space, and leading and trailing whitespace and
// punctuation are trimmed. Case and inner punctuation are preserved, so
// "Hello, world" and "Hello world" stay separate groups. A text that folds to
// nothing is unfoldable and keeps its own row.
func foldText(text string) string {
	return strings.TrimFunc(strings.Join(strings.Fields(text), " "), func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsPunct(r)
	})
}

// foldKey identifies the duplicate group of one annotation: its book plus its
// folded text.
func foldKey(bookID int64, text string) string {
	return strconv.FormatInt(bookID, 10) + "\x00" + foldText(text)
}

// annotationRow is one trashed annotation candidate before duplicate folding.
// Duplicate folding and the mutation path need only identity and ranking fields,
// while the listing fills the display fields of item as well.
type annotationRow struct {
	item     Item
	table    string
	id       string
	bookID   int64
	text     string
	body     string
	foldable bool
	deleted  int64
	updated  int64
}

// wantsAnnotationRows reports whether a requested type is backed by highlights or
// page_annotations. Folding runs whenever one is, so the survivor set never
// depends on which types were requested.
func wantsAnnotationRows(selected map[string]bool) bool {
	for _, typ := range annotationItemTypes {
		if selected[typ] {
			return true
		}
	}
	return false
}

// annotationRows collects every trashed annotation of the viewer in the visible
// books, whatever the requested filter or query, so folding always sees the whole
// group.
func (s *Service) annotationRows(ctx context.Context, v catalog.Viewer) ([]annotationRow, error) {
	rows := []annotationRow{}
	highlights, err := s.writer.QueryContext(ctx, `SELECT a.id, a.book_id, a.text, a.style, a.body_md, COALESCE(a.color, ''),
		a.deleted_at, a.updated_at, '', '',
		'book', b.id, b.title, '', '', COALESCE(b.cover_sha256, '')
		FROM highlights a JOIN active_books b ON b.id = a.book_id
		WHERE a.user_id = ? AND a.deleted_at IS NOT NULL AND a.purged = 0 AND `+visibleBook,
		v.UserID, v.UserID, admin(v), v.UserID, v.UserID)
	if err != nil {
		return nil, err
	}
	for highlights.Next() {
		var id, text, style, body, color, subtitle, restoreTo string
		var bookID, deleted, updated int64
		var cover coverColumns
		if err := highlights.Scan(&id, &bookID, &text, &style, &body, &color, &deleted, &updated, &subtitle, &restoreTo,
			&cover.kind, &cover.id, &cover.title, &cover.hasImage, &cover.color, &cover.hash); err != nil {
			highlights.Close()
			return nil, err
		}
		typ := style
		if body != "" {
			typ = "note"
		} else if !slices.Contains(highlightStyles, style) {
			continue
		}
		rows = append(rows, annotationRow{
			item: Item{ID: annotationItemID("highlights", id), Type: typ, Title: text, Body: body, Subtitle: subtitle,
				RestoreTo: restoreTo, DeletedAt: deletedStamp(deleted), Cover: cover.cover()},
			table: "highlights", id: id, bookID: bookID, text: text, body: body,
			foldable: foldText(text) != "", deleted: deleted, updated: updated,
		})
	}
	if err := highlights.Err(); err != nil {
		highlights.Close()
		return nil, err
	}
	highlights.Close()

	annotations, err := s.writer.QueryContext(ctx, `SELECT a.id, a.book_id, a.kind,
		COALESCE(json_extract(a.data, '$.text'), ''), COALESCE(json_extract(a.data, '$.text'), a.kind),
		COALESCE(json_extract(a.data, '$.color'), ''), a.deleted_at, a.updated_at, '', '',
		'book', b.id, b.title, '', '', COALESCE(b.cover_sha256, '') FROM page_annotations a
		JOIN active_books b ON b.id = a.book_id
		WHERE a.user_id = ? AND a.deleted_at IS NOT NULL AND a.purged = 0 AND `+visibleBook,
		v.UserID, v.UserID, admin(v), v.UserID, v.UserID)
	if err != nil {
		return nil, err
	}
	for annotations.Next() {
		var id, kind, text, title, color, subtitle, restoreTo string
		var bookID, deleted, updated int64
		var cover coverColumns
		if err := annotations.Scan(&id, &bookID, &kind, &text, &title, &color, &deleted, &updated, &subtitle, &restoreTo,
			&cover.kind, &cover.id, &cover.title, &cover.hasImage, &cover.color, &cover.hash); err != nil {
			annotations.Close()
			return nil, err
		}
		rows = append(rows, annotationRow{
			item: Item{ID: annotationItemID("page_annotations", id), Type: "note", Title: title, Subtitle: subtitle,
				RestoreTo: restoreTo, DeletedAt: deletedStamp(deleted), Cover: cover.cover()},
			table: "page_annotations", id: id, bookID: bookID, text: text,
			foldable: kind == "text" && foldText(text) != "", deleted: deleted, updated: updated,
		})
	}
	if err := annotations.Err(); err != nil {
		annotations.Close()
		return nil, err
	}
	annotations.Close()
	return rows, nil
}

// foldAnnotations collapses annotations that repeat the same normalized text in
// one book into one canonical row, which supplies every visible field. Without
// text there is no duplicate group, so empty, ink and image annotations keep
// their own row. Folding ignores the requested filter and the search query, so
// both can only narrow the folded result.
func foldAnnotations(rows []annotationRow, selected map[string]bool) []Item {
	items := make([]Item, 0, len(rows))
	canonical := make(map[string]annotationRow, len(rows))
	for _, row := range rows {
		if !row.foldable {
			if selected[row.item.Type] {
				items = append(items, row.item)
			}
			continue
		}
		key := foldKey(row.bookID, row.text)
		current, seen := canonical[key]
		if !seen || preferredDuplicate(row, current) {
			canonical[key] = row
		}
	}
	for _, row := range canonical {
		if selected[row.item.Type] {
			items = append(items, row.item)
		}
	}
	return items
}

// preferredDuplicate reports whether candidate a is the canonical duplicate of
// its group. A row carrying a comment body wins first, because it is the only one
// that can show the note it belongs to; the greatest deletion time, the later
// update and then the larger row ID break the remaining ties, with the table name
// as the last resort.
func preferredDuplicate(a, b annotationRow) bool {
	if carried, current := a.body != "", b.body != ""; carried != current {
		return carried
	}
	if a.deleted != b.deleted {
		return a.deleted > b.deleted
	}
	if a.updated != b.updated {
		return a.updated > b.updated
	}
	if a.id != b.id {
		return a.id > b.id
	}
	return a.table > b.table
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
		return applyAnnotation(ctx, tx, v, annotationTables[parts[0]], parts[1], restore)
	default:
		return fmt.Errorf("%w: invalid item type", catalog.ErrInvalid)
	}
}

// annotationTarget is one tombstoned annotation row addressed by a Ref.
type annotationTarget struct {
	table    string
	id       string
	bookID   int64
	text     string
	body     string
	foldable bool
	deleted  int64
	updated  int64
}

func loadAnnotation(ctx context.Context, tx *sql.Tx, v catalog.Viewer, table, id string) (annotationTarget, error) {
	target := annotationTarget{table: table, id: id}
	var statement string
	if table == "highlights" {
		statement = `SELECT a.book_id, a.text, a.body_md, a.deleted_at, a.updated_at FROM highlights a
			JOIN active_books b ON b.id = a.book_id
			WHERE a.id = ? AND a.user_id = ? AND a.deleted_at IS NOT NULL AND a.purged = 0 AND ` + visibleBook
	} else {
		statement = `SELECT a.book_id,
			CASE WHEN a.kind = 'text' THEN COALESCE(json_extract(a.data, '$.text'), '') ELSE '' END,
			'', a.deleted_at, a.updated_at FROM page_annotations a
			JOIN active_books b ON b.id = a.book_id
			WHERE a.id = ? AND a.user_id = ? AND a.deleted_at IS NOT NULL AND a.purged = 0 AND ` + visibleBook
	}
	err := tx.QueryRowContext(ctx, statement, id, v.UserID, v.UserID, admin(v), v.UserID, v.UserID).
		Scan(&target.bookID, &target.text, &target.body, &target.deleted, &target.updated)
	if errors.Is(err, sql.ErrNoRows) {
		return annotationTarget{}, catalog.ErrNotFound
	}
	if err != nil {
		return annotationTarget{}, err
	}
	target.foldable = foldText(target.text) != ""
	return target, nil
}

// applyAnnotation restores or purges one annotation together with every
// tombstoned duplicate of its normalized text. Only the canonical row of a
// duplicate group may be addressed; the other rows are reachable through it
// alone. The book's tombstones are loaded once so one ref scans them once.
func applyAnnotation(ctx context.Context, tx *sql.Tx, v catalog.Viewer, table, id string, restore bool) error {
	target, err := loadAnnotation(ctx, tx, v, table, id)
	if err != nil {
		return err
	}
	var tombstones []annotationRow
	if target.foldable {
		tombstones, err = annotationTombstones(ctx, tx, v, target.bookID)
		if err != nil {
			return err
		}
		canonical := canonicalAnnotation(tombstones, target)
		if canonical.table != target.table || canonical.id != target.id {
			return fmt.Errorf("%w: only the canonical duplicate of row %s can be restored or purged", catalog.ErrInvalid, target.id)
		}
	}
	if restore {
		rev, err := db.NextRev(ctx, tx)
		if err != nil {
			return err
		}
		stamp := max(time.Now().UTC().UnixMilli(), target.updated+1)
		if err := changed(tx.ExecContext(ctx, `UPDATE `+table+` SET deleted_at = NULL, updated_at = ?, rev = ?
			WHERE id = ? AND user_id = ? AND deleted_at IS NOT NULL AND purged = 0`, stamp, rev, id, v.UserID)); err != nil {
			return err
		}
		if target.foldable {
			if _, err := purgeAnnotationDuplicates(ctx, tx, v, target, tombstones, id); err != nil {
				return err
			}
		}
		if table != "highlights" {
			return nil
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO highlights_fts(rowid,text,body,user_id,book_id)
			SELECT seq,text,body_md,user_id,book_id FROM highlights WHERE id = ?`, id)
		return err
	}
	// Keep a content-free sync tombstone so offline devices cannot resurrect the item.
	if !target.foldable {
		return changed(tx.ExecContext(ctx, `UPDATE `+table+` SET purged=1, `+annotationScrub[table]+`
			WHERE id=? AND user_id=? AND deleted_at IS NOT NULL AND purged=0`, id, v.UserID))
	}
	purged, err := purgeAnnotationDuplicates(ctx, tx, v, target, tombstones, "")
	if err != nil {
		return err
	}
	if purged == 0 {
		return catalog.ErrNotFound
	}
	return nil
}

// annotationTombstones loads every tombstoned annotation of one book from both
// annotation tables inside the caller's transaction, so listing and mutation
// decide duplicate groups on the same folded text. The rows carry identity and
// ranking fields only: the listing fills the display fields of its own rows. All
// rows are read and closed before the caller writes.
func annotationTombstones(ctx context.Context, tx *sql.Tx, v catalog.Viewer, bookID int64) ([]annotationRow, error) {
	sources := []struct{ table, statement string }{
		{"highlights", `SELECT id, text, body_md, deleted_at, updated_at FROM highlights
			WHERE user_id = ? AND book_id = ? AND deleted_at IS NOT NULL AND purged = 0`},
		{"page_annotations", `SELECT id,
			CASE WHEN kind = 'text' THEN COALESCE(json_extract(data, '$.text'), '') ELSE '' END,
			'', deleted_at, updated_at FROM page_annotations
			WHERE user_id = ? AND book_id = ? AND deleted_at IS NOT NULL AND purged = 0`},
	}
	tombstones := []annotationRow{}
	for _, source := range sources {
		rows, err := tx.QueryContext(ctx, source.statement, v.UserID, bookID)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			row := annotationRow{table: source.table, bookID: bookID}
			if err := rows.Scan(&row.id, &row.text, &row.body, &row.deleted, &row.updated); err != nil {
				rows.Close()
				return nil, err
			}
			row.item = Item{ID: annotationItemID(source.table, row.id)}
			row.foldable = foldText(row.text) != ""
			tombstones = append(tombstones, row)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
	}
	return tombstones, nil
}

// canonicalAnnotation returns the canonical row of the target's duplicate group
// within tombstones, using the same folded key and ranking as the listing.
func canonicalAnnotation(tombstones []annotationRow, target annotationTarget) annotationTarget {
	key := foldKey(target.bookID, target.text)
	canonical := annotationRow{
		item: Item{ID: annotationItemID(target.table, target.id)}, table: target.table, id: target.id,
		bookID: target.bookID, text: target.text, body: target.body,
		foldable: target.foldable, deleted: target.deleted, updated: target.updated,
	}
	for _, row := range tombstones {
		if row.foldable && foldKey(row.bookID, row.text) == key && preferredDuplicate(row, canonical) {
			canonical = row
		}
	}
	return annotationTarget{table: canonical.table, id: canonical.id, bookID: canonical.bookID, text: canonical.text,
		body: canonical.body, foldable: canonical.foldable, deleted: canonical.deleted, updated: canonical.updated}
}

// purgeAnnotationDuplicates hard-purges every tombstoned row of the target's
// normalized duplicate group except keepID in the target's own table, which the
// caller just restored. The caller supplies the tombstones it already loaded, so
// one ref scans them once. Matching highlights lose their search rows first
// because the scrub clears the text that identifies the group. Live rows and
// already purged tombstones never match. It returns the rows affected in the
// target's own table.
func purgeAnnotationDuplicates(ctx context.Context, tx *sql.Tx, v catalog.Viewer, target annotationTarget, tombstones []annotationRow, keepID string) (int64, error) {
	key := foldKey(target.bookID, target.text)
	var affected int64
	for _, row := range tombstones {
		if !row.foldable || foldKey(row.bookID, row.text) != key {
			continue
		}
		if row.table == target.table && row.id == keepID {
			continue
		}
		if row.table == "highlights" {
			if _, err := tx.ExecContext(ctx, `DELETE FROM highlights_fts WHERE rowid IN (
				SELECT seq FROM highlights WHERE id = ?)`, row.id); err != nil {
				return 0, err
			}
		}
		result, err := tx.ExecContext(ctx, `UPDATE `+row.table+` SET purged=1, `+annotationScrub[row.table]+`
			WHERE id = ? AND user_id = ? AND deleted_at IS NOT NULL AND purged = 0`, row.id, v.UserID)
		if err != nil {
			return 0, err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return 0, err
		}
		if row.table == target.table {
			affected += n
		}
	}
	return affected, nil
}
