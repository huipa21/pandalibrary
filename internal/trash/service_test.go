package trash

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"pandalibrary/internal/catalog"
	"pandalibrary/internal/db"
	"pandalibrary/internal/db/migrations"
)

func fixture(t *testing.T) (*Service, *db.DB) {
	t.Helper()
	ctx := context.Background()
	d, err := db.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	r, err := migrations.NewRunner(d.Writer, ":memory:", migrations.Files(), migrations.Options{AutoMigrate: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Run(ctx); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO users(id,username,password_hash,role,created_at,updated_at) VALUES (1,'admin','x','admin',1,1),(2,'reader','x','user',1,1),(3,'other','x','user',1,1)`,
		`INSERT INTO libraries(id,name,slug,created_at,updated_at) VALUES (1,'Library','library',1,1)`,
		`INSERT INTO library_access(library_id,user_id,granted_at) VALUES (1,2,1)`,
		`INSERT INTO books(id,library_id,title,subtitle,sort_title,cover_sha256,created_at,updated_at,deleted_at) VALUES
			(1,1,'Deleted book','A subtitle','deleted book','cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc',1,1,123),
			(2,1,'Active book','','active book','cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc',1,1,NULL)`,
		`INSERT INTO book_files(id,book_id,sha256,format,size_bytes,original_filename,created_at) VALUES (1,1,'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa','epub',1,'book.epub',1), (2,2,'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb','pdf',2,'active.pdf',1)`,
		`INSERT INTO wordbooks(id,user_id,name,cover_color,cover_image,created_at,updated_at,deleted_at) VALUES
			(1,2,'Deleted words','navy','data:image/jpeg;base64,AAAA','x','x',123),
			(2,2,'Active words','forest','data:image/jpeg;base64,BBBB','x','x',NULL),
			(3,3,'Private words','','','x','x',123),
			(4,2,'Other trash','','','x','x',456)`,
		`INSERT INTO wordbook_entries(id,wordbook_id,kind,text,dictionary_entries,source,created_at,updated_at,deleted_at) VALUES
			(1,1,'word','kept','[]','{}','x','x',NULL),
			(2,2,'word','live word','[]','{}','x','x',NULL),
			(3,2,'phrase','deleted phrase','[]','{}','x','x',100),
			(4,1,'word','hidden by wordbook','[]','{}','x','x',101),
			(5,2,'word','deleted word','[]','{}','x','x',102)`,
		`INSERT INTO highlights(id,user_id,book_id,locator,text,style,body_md,created_at,updated_at,deleted_at,rev) VALUES
			('00000000-0000-0000-0000-000000000001',2,2,'{}','Deleted highlight','highlight','',1,2,3,1),
			('00000000-0000-0000-0000-000000000003',2,2,'{}','Deleted underline','underline','',1,2,4,1),
			('00000000-0000-0000-0000-000000000004',2,2,'{}','Deleted strikeout','strikeout','',1,2,5,1),
			('00000000-0000-0000-0000-000000000005',2,2,'{}','Deleted quote','highlight','Deleted comment',1,2,6,1)`,
		`INSERT INTO page_annotations(id,user_id,book_id,kind,locator,data,created_at,updated_at,deleted_at,rev) VALUES
			('00000000-0000-0000-0000-000000000006',2,2,'text','{}','{"text":"Deleted page note"}',1,2,7,1)`,
		`INSERT INTO trash_reviews(id,original_id,book_id,user_id,deleted_by,body,created_at,updated_at,deleted_at) VALUES (1,9,2,2,2,'Deleted review',1,2,8)`,
		`INSERT INTO bookmarks(id,user_id,book_id,locator,label,created_at,updated_at,deleted_at,rev) VALUES ('00000000-0000-0000-0000-000000000002',2,2,'{}','Deleted bookmark',1,2,3,1)`,
	} {
		if _, err := d.Writer.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	return NewService(d.Writer), d
}

func TestListOwnershipFilteringAndAtomicRestore(t *testing.T) {
	s, d := fixture(t)
	ctx := context.Background()
	reader := catalog.Viewer{UserID: 2}
	items, err := s.List(ctx, reader, nil, "")
	if err != nil || len(items) != 10 {
		t.Fatalf("list = %+v, %v", items, err)
	}
	for _, ref := range []Ref{
		{Type: "annotation", ID: "bookmark:00000000-0000-0000-0000-000000000002"},
		{Type: "bookmark", ID: "entry:3"},
		{Type: "annotation", ID: "entry:3"},
	} {
		if err := s.Apply(ctx, reader, []Ref{ref}, true); !errors.Is(err, catalog.ErrInvalid) {
			t.Fatalf("unsupported item %+v: %v", ref, err)
		}
	}
	items, err = s.List(ctx, reader, []string{"wordbook"}, "DELETED")
	if err != nil || len(items) != 1 || items[0].ID != "1" {
		t.Fatalf("filtered = %+v, %v", items, err)
	}
	if err := s.Apply(ctx, reader, []Ref{{Type: "wordbook", ID: "1"}, {Type: "wordbook", ID: "3"}}, true); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("unauthorized batch = %v", err)
	}
	var deleted int64
	if err := d.Reader.QueryRowContext(ctx, `SELECT deleted_at FROM wordbooks WHERE id=1`).Scan(&deleted); err != nil || deleted != 123 {
		t.Fatalf("batch was not rolled back: %d %v", deleted, err)
	}
	if err := s.Apply(ctx, reader, []Ref{{Type: "book", ID: "1"}}, true); !errors.Is(err, catalog.ErrForbidden) {
		t.Fatalf("non-admin book restore = %v", err)
	}
	if err := s.Apply(ctx, reader, []Ref{{Type: "wordbook", ID: "1"}}, true); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := d.Reader.QueryRowContext(ctx, `SELECT count(*) FROM wordbook_entries WHERE wordbook_id=1 AND deleted_at IS NULL`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("entries restored = %d, %v", count, err)
	}
}

func TestBookAndAnnotationRestoreAndPurge(t *testing.T) {
	s, d := fixture(t)
	ctx := context.Background()
	admin := catalog.Viewer{UserID: 1, IsAdmin: true}
	reader := catalog.Viewer{UserID: 2}
	book := Ref{Type: "book", ID: "1"}
	items, err := s.List(ctx, admin, []string{"book"}, "")
	if err != nil || len(items) != 1 || items[0].RestoreTo != "Library" {
		t.Fatalf("book restore target = %+v, %v", items, err)
	}
	if _, err := d.Writer.ExecContext(ctx, `UPDATE book_files SET deleted_at=123 WHERE book_id=1`); err != nil {
		t.Fatal(err)
	}
	if err := s.Apply(ctx, admin, []Ref{book}, true); err != nil {
		t.Fatal(err)
	}

	var count int
	if err := d.Reader.QueryRowContext(ctx, `SELECT count(*) FROM active_books b JOIN book_files f ON f.book_id=b.id WHERE b.id=1 AND f.deleted_at IS NULL`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("book files missing after restore: %d %v", count, err)
	}
	if _, err := d.Writer.ExecContext(ctx, `UPDATE books SET deleted_at=999 WHERE id=1; DELETE FROM books_fts WHERE rowid=1`); err != nil {
		t.Fatal(err)
	}
	if err := s.Apply(ctx, admin, []Ref{book}, false); err != nil {
		t.Fatal(err)
	}
	if err := d.Reader.QueryRowContext(ctx, `SELECT count(*) FROM book_files WHERE book_id=1`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("book purge did not cascade: %d %v", count, err)
	}
	ref := Ref{Type: "annotation", ID: "highlight:00000000-0000-0000-0000-000000000001"}
	if err := s.Apply(ctx, reader, []Ref{ref}, true); err != nil {
		t.Fatal(err)
	}
	if err := d.Reader.QueryRowContext(ctx, `SELECT count(*) FROM highlights_fts WHERE highlights_fts MATCH '"Deleted highlight"'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("highlight not reindexed: %d %v", count, err)
	}
	if _, err := d.Writer.ExecContext(ctx, `UPDATE highlights SET deleted_at=5 WHERE user_id=2; DELETE FROM highlights_fts`); err != nil {
		t.Fatal(err)
	}
	if err := s.Apply(ctx, reader, []Ref{ref}, false); err != nil {
		t.Fatal(err)
	}
	var text string
	var purged int
	if err := d.Reader.QueryRowContext(ctx, `SELECT text,purged FROM highlights WHERE user_id=2`).Scan(&text, &purged); err != nil || text != "" || purged != 1 {
		t.Fatalf("sync tombstone not scrubbed: %q %d %v", text, purged, err)
	}
	if err := s.Apply(ctx, reader, []Ref{ref}, true); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("purged item restored: %v", err)
	}
}

func TestFileRestoreAndPurge(t *testing.T) {
	s, d := fixture(t)
	ctx := context.Background()
	admin := catalog.Viewer{UserID: 1, IsAdmin: true}
	reader := catalog.Viewer{UserID: 2}
	ref := Ref{Type: "file", ID: "2"}

	if err := s.Apply(ctx, reader, []Ref{ref}, true); !errors.Is(err, catalog.ErrForbidden) {
		t.Fatalf("non-admin file restore = %v", err)
	}
	if _, err := d.Writer.ExecContext(ctx, `UPDATE book_files SET deleted_at = 123 WHERE id = 2`); err != nil {
		t.Fatal(err)
	}
	items, err := s.List(ctx, admin, []string{"file"}, "")
	if err != nil || len(items) != 1 || items[0].ID != "2" || items[0].Title != "active.pdf" || items[0].Subtitle != "PDF" || items[0].RestoreTo != "Library" {
		t.Fatalf("file trash list = %+v, %v", items, err)
	}
	if want := (Cover{Kind: "book", ID: 2, Title: "Active book", URL: "/api/v1/books/2/cover"}); items[0].Cover == nil || *items[0].Cover != want {
		t.Fatalf("file cover = %+v, want %+v", items[0].Cover, want)
	}
	if err := s.Apply(ctx, admin, []Ref{ref}, true); err != nil {
		t.Fatal(err)
	}
	var deletedAt int64
	if err := d.Reader.QueryRowContext(ctx, `SELECT COALESCE(deleted_at, 0) FROM book_files WHERE id = 2`).Scan(&deletedAt); err != nil || deletedAt != 0 {
		t.Fatalf("file restore = %d, %v", deletedAt, err)
	}
	if err := s.Apply(ctx, admin, []Ref{ref}, true); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("second file restore = %v", err)
	}
	if _, err := d.Writer.ExecContext(ctx, `UPDATE book_files SET deleted_at = 456 WHERE id = 2`); err != nil {
		t.Fatal(err)
	}
	if err := s.Apply(ctx, admin, []Ref{ref}, false); err != nil {
		t.Fatal(err)
	}
	var files, books int
	if err := d.Reader.QueryRowContext(ctx, `SELECT count(*) FROM book_files WHERE id = 2`).Scan(&files); err != nil || files != 0 {
		t.Fatalf("file purge left %d rows, %v", files, err)
	}
	if err := d.Reader.QueryRowContext(ctx, `SELECT count(*) FROM books WHERE id = 2`).Scan(&books); err != nil || books != 1 {
		t.Fatalf("file purge removed parent book: %d, %v", books, err)
	}
}

// TestListCoversAndSubtitleCleanup pins the display-only cover of every item
// family together with the parent-free subtitle and restore target.
func TestListCoversAndSubtitleCleanup(t *testing.T) {
	s, d := fixture(t)
	ctx := context.Background()
	admin := catalog.Viewer{UserID: 1, IsAdmin: true}
	reader := catalog.Viewer{UserID: 2}
	if _, err := d.Writer.ExecContext(ctx, `UPDATE book_files SET deleted_at = 777 WHERE id = 2`); err != nil {
		t.Fatal(err)
	}
	byID := map[string]Item{}
	// Books and formats are the admin's catalog view; wordbooks, entries and
	// annotations belong to the reader.
	for _, view := range []struct {
		viewer  catalog.Viewer
		filters []string
	}{{admin, []string{"book", "format"}}, {reader, nil}} {
		items, err := s.List(ctx, view.viewer, view.filters, "")
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range items {
			byID[item.Type+"/"+item.ID] = item
		}
	}
	bookCover := Cover{Kind: "book", ID: 2, Title: "Active book", URL: "/api/v1/books/2/cover"}
	wordbookCover := Cover{Kind: "wordbook", ID: 2, Title: "Active words", URL: "/api/v1/wordbooks/2/cover", Color: "forest"}
	for _, tc := range []struct {
		key       string
		subtitle  string
		restoreTo string
		cover     Cover
	}{
		// A trashed book keeps its URL empty even with a stored hash: its cover
		// endpoint answers 404 once the book is soft-deleted.
		{"book/1", "A subtitle", "Library", Cover{Kind: "book", ID: 1, Title: "Deleted book"}},
		{"format/2", "PDF", "Library", bookCover},
		{"wordbook/1", "", "", Cover{Kind: "wordbook", ID: 1, Title: "Deleted words",
			URL: "/api/v1/wordbooks/1/cover", Color: "navy"}},
		{"wordbook/4", "", "", Cover{Kind: "wordbook", ID: 4, Title: "Other trash"}},
		{"word/entry:5", "", "", wordbookCover},
		{"phrase/entry:3", "", "", wordbookCover},
		{"highlight/highlight:00000000-0000-0000-0000-000000000001", "", "", bookCover},
		{"underline/highlight:00000000-0000-0000-0000-000000000003", "", "", bookCover},
		{"strikeout/highlight:00000000-0000-0000-0000-000000000004", "", "", bookCover},
		{"note/highlight:00000000-0000-0000-0000-000000000005", "", "", bookCover},
		{"note/page:00000000-0000-0000-0000-000000000006", "", "", bookCover},
		{"review/review:1", "", "", bookCover},
	} {
		item, ok := byID[tc.key]
		if !ok {
			t.Fatalf("%s missing from the listing", tc.key)
		}
		if item.Subtitle != tc.subtitle || item.RestoreTo != tc.restoreTo {
			t.Fatalf("%s subtitle/restoreTo = %q/%q, want %q/%q", tc.key, item.Subtitle, item.RestoreTo, tc.subtitle, tc.restoreTo)
		}
		if item.Cover == nil || *item.Cover != tc.cover {
			t.Fatalf("%s cover = %+v, want %+v", tc.key, item.Cover, tc.cover)
		}
	}
	// The parent title leaves the visible subtitle but stays searchable.
	for _, tc := range []struct {
		viewer  catalog.Viewer
		filters []string
		query   string
		want    []string
	}{
		{admin, []string{"book"}, "Deleted book", []string{"book/1"}},
		{admin, []string{"format"}, "Active book", []string{"format/2"}},
		{reader, []string{"word"}, "Active words", []string{"word/entry:5"}},
		{reader, []string{"phrase"}, "active WORDS", []string{"phrase/entry:3"}},
		{reader, []string{"highlight", "note", "review"}, "Active book", []string{
			"highlight/highlight:00000000-0000-0000-0000-000000000001",
			"note/highlight:00000000-0000-0000-0000-000000000005",
			"note/page:00000000-0000-0000-0000-000000000006",
			"review/review:1",
		}},
		{reader, []string{"wordbook"}, "Deleted words", []string{"wordbook/1"}},
	} {
		got, err := s.List(ctx, tc.viewer, tc.filters, tc.query)
		if err != nil {
			t.Fatalf("search %q: %v", tc.query, err)
		}
		if ids := itemIDs(got); !reflect.DeepEqual(ids, tc.want) {
			t.Fatalf("search %q = %v, want %v", tc.query, ids, tc.want)
		}
	}
	// A malformed cover hash leaves the URL empty instead of pointing at a broken
	// cover endpoint.
	if _, err := d.Writer.ExecContext(ctx, `UPDATE books SET cover_sha256 = 'zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz' WHERE id = 2`); err != nil {
		t.Fatal(err)
	}
	formats, err := s.List(ctx, admin, []string{"format"}, "")
	if err != nil || len(formats) != 1 || formats[0].Cover == nil || formats[0].Cover.URL != "" {
		t.Fatalf("invalid cover hash = %+v, %v", formats, err)
	}
	// No stored image value ever reaches the payload: a wordbook cover is a route
	// the server builds itself.
	for _, item := range byID {
		if item.Cover != nil && strings.HasPrefix(item.Cover.URL, "data:") {
			t.Fatalf("%s leaked an inline cover: %+v", item.ID, item.Cover)
		}
	}
}

func TestListFormatItemShowsOriginalFilenameBasename(t *testing.T) {
	s, d := fixture(t)
	ctx := context.Background()
	admin := catalog.Viewer{UserID: 1, IsAdmin: true}
	if _, err := d.Writer.ExecContext(ctx, `UPDATE book_files SET original_filename = 'library/authors/Tie A.epub', deleted_at = 321 WHERE id = 2`); err != nil {
		t.Fatal(err)
	}

	items, err := s.List(ctx, admin, []string{"format"}, "")
	if err != nil || len(items) != 1 {
		t.Fatalf("format trash list = %+v, %v", items, err)
	}
	if items[0].ID != "2" || items[0].Type != "format" || items[0].Title != "Tie A.epub" {
		t.Fatalf("trashed file item = %+v", items[0])
	}
	legacy, err := s.List(ctx, admin, []string{"file"}, "")
	if err != nil || !reflect.DeepEqual(itemIDs(legacy), itemIDs(items)) {
		t.Fatalf("legacy file filter = %+v, %v", legacy, err)
	}
	if err := s.Apply(ctx, admin, []Ref{{Type: "format", ID: "2"}}, true); err != nil {
		t.Fatalf("format restore = %v", err)
	}
	var deletedAt int64
	if err := d.Reader.QueryRowContext(ctx, `SELECT COALESCE(deleted_at, 0) FROM book_files WHERE id = 2`).Scan(&deletedAt); err != nil || deletedAt != 0 {
		t.Fatalf("format restore = %d, %v", deletedAt, err)
	}
}

func TestMutationFailureRollsBackBatch(t *testing.T) {
	s, d := fixture(t)
	ctx := context.Background()
	if _, err := d.Writer.ExecContext(ctx, `CREATE TRIGGER reject_trash_delete BEFORE DELETE ON wordbooks WHEN OLD.id=4
		BEGIN SELECT RAISE(ABORT, 'delete failed'); END`); err != nil {
		t.Fatal(err)
	}
	err := s.Apply(ctx, catalog.Viewer{UserID: 2}, []Ref{
		{Type: "wordbook", ID: "1"}, {Type: "wordbook", ID: "4"},
	}, false)
	if err == nil {
		t.Fatal("expected delete failure")
	}
	var count int
	if err := d.Reader.QueryRowContext(ctx, `SELECT count(*) FROM wordbooks WHERE id=1 AND deleted_at IS NOT NULL`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("batch rollback = %d, %v", count, err)
	}
}

// itemIDs returns the sorted IDs of the listed items, which is enough to prove
// that every filter returns exactly its own exclusive item type.
func itemIDs(items []Item) []string {
	ids := make([]string, len(items))
	for i, item := range items {
		ids[i] = item.Type + "/" + item.ID
	}
	sort.Strings(ids)
	return ids
}

func TestListFiltersAreExclusiveTaxonomy(t *testing.T) {
	s, _ := fixture(t)
	ctx := context.Background()
	reader := catalog.Viewer{UserID: 2}
	for _, tc := range []struct {
		filters []string
		want    []string
	}{
		{[]string{"highlight"}, []string{"highlight/highlight:00000000-0000-0000-0000-000000000001"}},
		{[]string{"underline"}, []string{"underline/highlight:00000000-0000-0000-0000-000000000003"}},
		{[]string{"strikeout"}, []string{"strikeout/highlight:00000000-0000-0000-0000-000000000004"}},
		{[]string{"note"}, []string{
			"note/highlight:00000000-0000-0000-0000-000000000005",
			"note/page:00000000-0000-0000-0000-000000000006",
		}},
		{[]string{"review"}, []string{"review/review:1"}},
		{[]string{"phrase"}, []string{"phrase/entry:3"}},
		{[]string{"word"}, []string{"word/entry:5"}},
		{[]string{"wordbook"}, []string{"wordbook/1", "wordbook/4"}},
		// Repeated filters return their union, exactly once each.
		{[]string{"underline", "note"}, []string{
			"note/highlight:00000000-0000-0000-0000-000000000005",
			"note/page:00000000-0000-0000-0000-000000000006",
			"underline/highlight:00000000-0000-0000-0000-000000000003",
		}},
		// The legacy single type names still resolve to their canonical types.
		{[]string{"annotation"}, []string{
			"highlight/highlight:00000000-0000-0000-0000-000000000001",
			"note/highlight:00000000-0000-0000-0000-000000000005",
			"note/page:00000000-0000-0000-0000-000000000006",
			"review/review:1",
			"strikeout/highlight:00000000-0000-0000-0000-000000000004",
			"underline/highlight:00000000-0000-0000-0000-000000000003",
		}},
	} {
		items, err := s.List(ctx, reader, tc.filters, "")
		if err != nil {
			t.Fatalf("filters %v: %v", tc.filters, err)
		}
		if got := itemIDs(items); !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("filters %v = %v, want %v", tc.filters, got, tc.want)
		}
	}
	items, err := s.List(ctx, reader, nil, "")
	if err != nil || len(items) != 10 {
		t.Fatalf("unfiltered list = %+v, %v", items, err)
	}
	for _, filters := range [][]string{{"bogus"}, {"book", ""}} {
		if _, err := s.List(ctx, reader, filters, ""); !errors.Is(err, catalog.ErrInvalid) {
			t.Fatalf("filters %v = %v, want invalid", filters, err)
		}
	}
}

func TestWordbookEntryRestoreAndPurge(t *testing.T) {
	s, d := fixture(t)
	ctx := context.Background()
	reader := catalog.Viewer{UserID: 2}
	ref := Ref{Type: "phrase", ID: "entry:3"}

	if err := s.Apply(ctx, catalog.Viewer{UserID: 3}, []Ref{ref}, true); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("foreign entry restore = %v", err)
	}
	// Entry 4 belongs to a wordbook that is itself trashed, so it is out of reach.
	if err := s.Apply(ctx, reader, []Ref{{Type: "word", ID: "entry:4"}}, true); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("entry under trashed wordbook = %v", err)
	}
	if err := s.Apply(ctx, reader, []Ref{ref}, true); err != nil {
		t.Fatal(err)
	}
	var deleted int64
	if err := d.Reader.QueryRowContext(ctx, `SELECT COALESCE(deleted_at, 0) FROM wordbook_entries WHERE id = 3`).Scan(&deleted); err != nil || deleted != 0 {
		t.Fatalf("entry restore = %d, %v", deleted, err)
	}
	if err := s.Apply(ctx, reader, []Ref{ref}, true); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("second entry restore = %v", err)
	}
	if _, err := d.Writer.ExecContext(ctx, `UPDATE wordbook_entries SET deleted_at = 999 WHERE id = 3`); err != nil {
		t.Fatal(err)
	}
	if err := s.Apply(ctx, reader, []Ref{ref}, false); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := d.Reader.QueryRowContext(ctx, `SELECT count(*) FROM wordbook_entries WHERE id = 3`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("entry purge left %d rows, %v", count, err)
	}
}

// addLiveBook seeds one more visible book so folding can be scoped by book.
func addLiveBook(t *testing.T, d *db.DB, id int64, title string) {
	t.Helper()
	if _, err := d.Writer.ExecContext(context.Background(), `INSERT INTO books(
		id,library_id,title,sort_title,created_at,updated_at,deleted_at) VALUES (?,1,?,?,1,1,NULL)`, id, title, title); err != nil {
		t.Fatal(err)
	}
}

func insertTrashedHighlight(t *testing.T, d *db.DB, id string, bookID int64, text, style, body, color string, deleted, updated int64) {
	t.Helper()
	if _, err := d.Writer.ExecContext(context.Background(), `INSERT INTO highlights(
		id,user_id,book_id,locator,position,text,color,style,body_md,created_at,updated_at,deleted_at,rev)
		VALUES (?,2,?,'{}',0.4,?,?,?,?,1,?,?,1)`, id, bookID, text, color, style, body, updated, deleted); err != nil {
		t.Fatal(err)
	}
}

func insertLiveHighlight(t *testing.T, d *db.DB, id string, bookID int64, text string) {
	t.Helper()
	if _, err := d.Writer.ExecContext(context.Background(), `INSERT INTO highlights(
		id,user_id,book_id,locator,position,text,color,style,body_md,created_at,updated_at,rev)
		VALUES (?,2,?,'{}',0.4,?,'yellow','highlight','',1,1,1)`, id, bookID, text); err != nil {
		t.Fatal(err)
	}
}

func insertTrashedPageAnnotation(t *testing.T, d *db.DB, id string, bookID int64, kind, data string, deleted, updated int64) {
	t.Helper()
	if _, err := d.Writer.ExecContext(context.Background(), `INSERT INTO page_annotations(
		id,user_id,book_id,kind,locator,position,data,created_at,updated_at,deleted_at,rev)
		VALUES (?,2,?,?,'{}',0.4,?,1,?,?,1)`, id, bookID, kind, data, updated, deleted); err != nil {
		t.Fatal(err)
	}
}

func indexHighlight(t *testing.T, d *db.DB, id, body string) {
	t.Helper()
	if _, err := d.Writer.ExecContext(context.Background(), `INSERT INTO highlights_fts(rowid,text,body,user_id,book_id)
		SELECT seq,text,?,user_id,book_id FROM highlights WHERE id = ?`, body, id); err != nil {
		t.Fatal(err)
	}
}

func highlightCount(t *testing.T, d *db.DB, phrase string) int {
	t.Helper()
	var count int
	if err := d.Reader.QueryRowContext(context.Background(),
		`SELECT count(*) FROM highlights_fts WHERE highlights_fts MATCH ?`, `"`+phrase+`"`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func TestListFoldsDuplicateAnnotationsToNewest(t *testing.T) {
	s, d := fixture(t)
	ctx := context.Background()
	reader := catalog.Viewer{UserID: 2}
	highlight := "00000000-0000-0000-0000-000000000101"
	note := "00000000-0000-0000-0000-000000000102"
	page := "00000000-0000-0000-0000-000000000103"
	insertTrashedHighlight(t, d, highlight, 2, "shared passage", "highlight", "", "yellow", 100, 100)
	insertTrashedPageAnnotation(t, d, page, 2, "text", `{"text":"shared passage","color":"pink"}`, 150, 150)
	insertTrashedHighlight(t, d, note, 2, "shared passage", "underline", "my comment", "blue", 200, 200)
	pageNewest := "00000000-0000-0000-0000-000000000104"
	insertTrashedHighlight(t, d, "00000000-0000-0000-0000-000000000105", 2, "beta passage", "highlight", "", "yellow", 120, 120)
	insertTrashedPageAnnotation(t, d, pageNewest, 2, "text", `{"text":"beta passage","color":"green"}`, 300, 300)

	items, err := s.List(ctx, reader, nil, "shared passage")
	if err != nil || len(items) != 1 {
		t.Fatalf("folded duplicates = %+v, %v", items, err)
	}
	got := items[0]
	if got.ID != "highlight:"+note || got.Type != "note" || got.Title != "shared passage" ||
		got.Subtitle != "" || got.RestoreTo != "" {
		t.Fatalf("newest note = %+v", got)
	}
	if want := (Cover{Kind: "book", ID: 2, Title: "Active book", URL: "/api/v1/books/2/cover"}); got.Cover == nil || *got.Cover != want {
		t.Fatalf("note cover = %+v, want %+v", got.Cover, want)
	}
	items, err = s.List(ctx, reader, nil, "beta passage")
	if err != nil || len(items) != 1 || items[0].ID != "page:"+pageNewest || items[0].Type != "note" {
		t.Fatalf("newest page annotation = %+v, %v", items, err)
	}
}

func TestListAnnotationFilterNeverResurrectsDuplicateLoser(t *testing.T) {
	s, d := fixture(t)
	ctx := context.Background()
	reader := catalog.Viewer{UserID: 2}
	older := "00000000-0000-0000-0000-000000000201"
	newer := "00000000-0000-0000-0000-000000000202"
	insertTrashedHighlight(t, d, older, 2, "gamma words", "highlight", "", "yellow", 100, 100)
	insertTrashedHighlight(t, d, newer, 2, "gamma words", "highlight", "newest comment", "blue", 200, 200)

	all, err := s.List(ctx, reader, nil, "gamma words")
	if err != nil || len(all) != 1 || all[0].ID != "highlight:"+newer || all[0].Type != "note" {
		t.Fatalf("unfiltered fold = %+v, %v", all, err)
	}
	filtered, err := s.List(ctx, reader, []string{"highlight"}, "gamma words")
	if err != nil || len(filtered) != 0 {
		t.Fatalf("highlight filter resurrected a hidden duplicate = %+v, %v", filtered, err)
	}
	notes, err := s.List(ctx, reader, []string{"underline", "note"}, "gamma words")
	if err != nil || !reflect.DeepEqual(itemIDs(notes), []string{"note/highlight:" + newer}) {
		t.Fatalf("note filter = %+v, %v", notes, err)
	}
	unfiltered, err := s.List(ctx, reader, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range itemIDs(all) {
		if !slices.Contains(itemIDs(unfiltered), item) {
			t.Fatalf("filtered item %q is absent from the unfiltered list", item)
		}
	}
}

func TestFoldTieBreaksDeterministically(t *testing.T) {
	s, d := fixture(t)
	ctx := context.Background()
	reader := catalog.Viewer{UserID: 2}
	insertTrashedHighlight(t, d, "00000000-0000-0000-0000-00000000031a", 2, "tie words", "highlight", "", "yellow", 200, 20)
	insertTrashedHighlight(t, d, "00000000-0000-0000-0000-00000000031b", 2, "tie words", "highlight", "", "yellow", 200, 10)
	insertTrashedHighlight(t, d, "00000000-0000-0000-0000-00000000031c", 2, "tie words", "highlight", "", "yellow", 200, 20)

	for range 3 {
		items, err := s.List(ctx, reader, nil, "tie words")
		if err != nil || len(items) != 1 || items[0].ID != "highlight:00000000-0000-0000-0000-00000000031c" {
			t.Fatalf("tie break = %+v, %v", items, err)
		}
	}
}

func TestFoldScopesDuplicatesToBookAndText(t *testing.T) {
	s, d := fixture(t)
	ctx := context.Background()
	reader := catalog.Viewer{UserID: 2}
	addLiveBook(t, d, 3, "Second book")
	insertTrashedHighlight(t, d, "00000000-0000-0000-0000-000000000401", 2, "scope words", "highlight", "", "yellow", 100, 100)
	insertTrashedHighlight(t, d, "00000000-0000-0000-0000-000000000402", 3, "scope words", "highlight", "", "yellow", 200, 200)
	insertTrashedHighlight(t, d, "00000000-0000-0000-0000-000000000403", 2, "other words", "highlight", "", "yellow", 300, 300)

	items, err := s.List(ctx, reader, nil, "scope words")
	if err != nil || len(items) != 2 {
		t.Fatalf("cross-book duplicates = %+v, %v", items, err)
	}
	if !reflect.DeepEqual(itemIDs(items), []string{
		"highlight/highlight:00000000-0000-0000-0000-000000000401",
		"highlight/highlight:00000000-0000-0000-0000-000000000402",
	}) {
		t.Fatalf("cross-book items = %v", itemIDs(items))
	}
	items, err = s.List(ctx, reader, nil, "other words")
	if err != nil || !reflect.DeepEqual(itemIDs(items), []string{"highlight/highlight:00000000-0000-0000-0000-000000000403"}) {
		t.Fatalf("different text same book = %+v, %v", items, err)
	}
}

func TestUnfoldablePageAnnotationsStayPerRow(t *testing.T) {
	s, d := fixture(t)
	ctx := context.Background()
	reader := catalog.Viewer{UserID: 2}
	addLiveBook(t, d, 3, "Second book")
	insertTrashedPageAnnotation(t, d, "00000000-0000-0000-0000-000000000501", 3, "text", `{"text":"","color":"red"}`, 100, 100)
	insertTrashedPageAnnotation(t, d, "00000000-0000-0000-0000-000000000502", 3, "text", `{"text":"","color":"blue"}`, 200, 200)
	insertTrashedPageAnnotation(t, d, "00000000-0000-0000-0000-000000000503", 3, "ink", `{"color":"black"}`, 300, 300)
	insertTrashedPageAnnotation(t, d, "00000000-0000-0000-0000-000000000504", 3, "ink", `{"color":"black"}`, 400, 400)
	insertTrashedPageAnnotation(t, d, "00000000-0000-0000-0000-000000000505", 3, "image", `{"asset":"a"}`, 500, 500)
	insertTrashedPageAnnotation(t, d, "00000000-0000-0000-0000-000000000506", 3, "image", `{"asset":"a"}`, 600, 600)

	items, err := s.List(ctx, reader, []string{"note"}, "Second Book")
	if err != nil || len(items) != 6 {
		t.Fatalf("unfoldable annotations = %+v, %v", items, err)
	}
	seen := map[string]bool{}
	for _, item := range items {
		if seen[item.ID] || item.Type != "note" {
			t.Fatalf("unexpected item = %+v", item)
		}
		seen[item.ID] = true
	}
}

func TestFoldLeavesWordbooksAndReviewsSeparate(t *testing.T) {
	s, d := fixture(t)
	ctx := context.Background()
	reader := catalog.Viewer{UserID: 2}
	if _, err := d.Writer.ExecContext(ctx, `INSERT INTO wordbook_entries(
		id,wordbook_id,kind,text,dictionary_entries,source,created_at,updated_at,deleted_at) VALUES
		(6,2,'word','dup word','[]','{}','x','x',110),(7,2,'word','dup word','[]','{}','x','x',120),
		(8,2,'phrase','dup phrase','[]','{}','x','x',130),(9,2,'phrase','dup phrase','[]','{}','x','x',140)`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Writer.ExecContext(ctx, `INSERT INTO trash_reviews(
		id,original_id,book_id,user_id,deleted_by,body,created_at,updated_at,deleted_at) VALUES
		(2,10,2,2,2,'same review body',1,2,110),(3,11,2,2,2,'same review body',1,2,120)`); err != nil {
		t.Fatal(err)
	}
	items, err := s.List(ctx, reader, []string{"word"}, "dup word")
	if err != nil || len(items) != 2 {
		t.Fatalf("wordbook entries = %+v, %v", items, err)
	}
	items, err = s.List(ctx, reader, []string{"phrase"}, "dup phrase")
	if err != nil || len(items) != 2 {
		t.Fatalf("phrase entries = %+v, %v", items, err)
	}
	items, err = s.List(ctx, reader, []string{"review"}, "same review body")
	if err != nil || len(items) != 2 {
		t.Fatalf("reviews = %+v, %v", items, err)
	}
}

func TestRestoreNewestPurgesDuplicateSiblings(t *testing.T) {
	s, d := fixture(t)
	ctx := context.Background()
	reader := catalog.Viewer{UserID: 2}
	older := "00000000-0000-0000-0000-000000000601"
	newest := "00000000-0000-0000-0000-000000000602"
	page := "00000000-0000-0000-0000-000000000603"
	live := "00000000-0000-0000-0000-000000000604"
	insertTrashedHighlight(t, d, older, 2, "merge words", "highlight", "", "yellow", 100, 100)
	insertTrashedHighlight(t, d, newest, 2, "merge words", "underline", "note body", "blue", 200, 200)
	insertTrashedPageAnnotation(t, d, page, 2, "text", `{"text":"merge words","color":"pink"}`, 150, 150)
	insertLiveHighlight(t, d, live, 2, "merge words")
	indexHighlight(t, d, older, "stale legacy body")

	if err := s.Apply(ctx, reader, []Ref{{Type: "annotation", ID: "highlight:" + newest}}, true); err != nil {
		t.Fatal(err)
	}
	var deleted sql.NullInt64
	var text, body, locator string
	var purged int
	if err := d.Reader.QueryRowContext(ctx, `SELECT deleted_at,text,body_md,locator,purged FROM highlights WHERE id=?`,
		newest).Scan(&deleted, &text, &body, &locator, &purged); err != nil {
		t.Fatal(err)
	}
	if deleted.Valid || purged != 0 || text != "merge words" || body != "note body" || locator != "{}" {
		t.Fatalf("restored newest = deleted %v text %q body %q locator %q purged %d", deleted, text, body, locator, purged)
	}
	if err := d.Reader.QueryRowContext(ctx, `SELECT text,body_md,locator,chapter,purged FROM highlights WHERE id=?`,
		older).Scan(&text, &body, &locator, new(sql.NullString), &purged); err != nil {
		t.Fatal(err)
	}
	if purged != 1 || text != "" || body != "" || locator != "{}" {
		t.Fatalf("scrubbed sibling = text %q body %q locator %q purged %d", text, body, locator, purged)
	}
	var data string
	if err := d.Reader.QueryRowContext(ctx, `SELECT data,purged FROM page_annotations WHERE id=?`, page).Scan(&data, &purged); err != nil {
		t.Fatal(err)
	}
	if purged != 1 || data != "{}" {
		t.Fatalf("scrubbed page annotation = %q, purged %d", data, purged)
	}
	if err := d.Reader.QueryRowContext(ctx, `SELECT deleted_at,text,purged FROM highlights WHERE id=?`, live).
		Scan(&deleted, &text, &purged); err != nil {
		t.Fatal(err)
	}
	if deleted.Valid || text != "merge words" || purged != 0 {
		t.Fatalf("live duplicate damaged = deleted %v text %q purged %d", deleted, text, purged)
	}
	items, err := s.List(ctx, reader, nil, "merge words")
	if err != nil || len(items) != 0 {
		t.Fatalf("restored group still in trash = %+v, %v", items, err)
	}
	if got := highlightCount(t, d, "stale legacy body"); got != 0 {
		t.Fatalf("purged sibling kept its search row: %d", got)
	}
	if got := highlightCount(t, d, "merge words"); got != 1 {
		t.Fatalf("restored highlight search rows = %d", got)
	}
}

func TestPurgeNewestScrubsWholeDuplicateGroup(t *testing.T) {
	s, d := fixture(t)
	ctx := context.Background()
	reader := catalog.Viewer{UserID: 2}
	older := "00000000-0000-0000-0000-000000000701"
	newest := "00000000-0000-0000-0000-000000000702"
	page := "00000000-0000-0000-0000-000000000703"
	live := "00000000-0000-0000-0000-000000000704"
	insertTrashedHighlight(t, d, older, 2, "purge words", "highlight", "", "yellow", 100, 100)
	insertTrashedHighlight(t, d, newest, 2, "purge words", "highlight", "purge comment", "blue", 300, 300)
	insertTrashedPageAnnotation(t, d, page, 2, "text", `{"text":"purge words","color":"pink"}`, 200, 200)
	insertLiveHighlight(t, d, live, 2, "purge words")
	indexHighlight(t, d, older, "legacy older body")
	indexHighlight(t, d, newest, "legacy newest body")

	if err := s.Apply(ctx, reader, []Ref{{Type: "annotation", ID: "highlight:" + newest}}, false); err != nil {
		t.Fatal(err)
	}
	rows, err := d.Reader.QueryContext(ctx, `SELECT text,body_md,purged FROM highlights WHERE id IN (?,?,?) ORDER BY id`, older, newest, live)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var states []string
	for rows.Next() {
		var text, body string
		var purged int
		if err := rows.Scan(&text, &body, &purged); err != nil {
			t.Fatal(err)
		}
		states = append(states, text+"|"+body+"|"+strconv.Itoa(purged))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	want := []string{"||1", "||1", "purge words||0"}
	if !reflect.DeepEqual(states, want) {
		t.Fatalf("highlight states = %v, want %v", states, want)
	}
	var data string
	var purged int
	if err := d.Reader.QueryRowContext(ctx, `SELECT data,purged FROM page_annotations WHERE id=?`, page).Scan(&data, &purged); err != nil {
		t.Fatal(err)
	}
	if purged != 1 || data != "{}" {
		t.Fatalf("purged page annotation = %q, purged %d", data, purged)
	}
	if got := highlightCount(t, d, "legacy"); got != 0 {
		t.Fatalf("purged group kept search rows: %d", got)
	}
	if err := s.Apply(ctx, reader, []Ref{{Type: "annotation", ID: "highlight:" + newest}}, true); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("purged canonical restored = %v", err)
	}
}

func TestRestoreOlderDuplicateIsRejected(t *testing.T) {
	s, d := fixture(t)
	ctx := context.Background()
	reader := catalog.Viewer{UserID: 2}
	older := "00000000-0000-0000-0000-000000000801"
	newest := "00000000-0000-0000-0000-000000000802"
	insertTrashedHighlight(t, d, older, 2, "hidden words", "highlight", "", "yellow", 100, 100)
	insertTrashedHighlight(t, d, newest, 2, "hidden words", "highlight", "", "yellow", 200, 200)

	for _, restore := range []bool{true, false} {
		err := s.Apply(ctx, reader, []Ref{{Type: "annotation", ID: "highlight:" + older}}, restore)
		if !errors.Is(err, catalog.ErrInvalid) {
			t.Fatalf("older duplicate restore=%v = %v", restore, err)
		}
	}
	var deleted sql.NullInt64
	var purged int
	if err := d.Reader.QueryRowContext(ctx, `SELECT deleted_at,purged FROM highlights WHERE id=?`, older).Scan(&deleted, &purged); err != nil {
		t.Fatal(err)
	}
	if !deleted.Valid || purged != 0 {
		t.Fatalf("rejected duplicate mutated = deleted %v purged %d", deleted, purged)
	}
	if err := s.Apply(ctx, reader, []Ref{{Type: "annotation", ID: "highlight:" + newest}}, true); err != nil {
		t.Fatal(err)
	}
}
