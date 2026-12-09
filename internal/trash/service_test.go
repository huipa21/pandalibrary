package trash

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"pandalibrary/internal/blobstore"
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
	if want := (Cover{Kind: "book", ID: 2, Title: "Active book", URL: "/api/v1/books/2/cover?v=" + strings.Repeat("c", 64)}); items[0].Cover == nil || *items[0].Cover != want {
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

// TestBookTrashRoleAndPersonalScope pins the library-kind and membership split:
// public-library book/file trash belongs to administrators and to the library's
// owners and editors, while personal-library trash belongs only to its personal
// owner, including an administrator's own shelf.
func TestBookTrashRoleAndPersonalScope(t *testing.T) {
	s, d := fixture(t)
	ctx := context.Background()
	admin := catalog.Viewer{UserID: 1, IsAdmin: true}
	editor := catalog.Viewer{UserID: 2}
	owner := catalog.Viewer{UserID: 3}
	for _, statement := range []string{
		`UPDATE library_access SET role = 'editor' WHERE library_id = 1 AND user_id = 2`,
		`INSERT INTO library_access(library_id,user_id,granted_at,role) VALUES (1,3,1,'owner')`,
		`INSERT INTO users(id,username,password_hash,role,created_at,updated_at) VALUES (4,'reader4','x','user',1,1)`,
		`INSERT INTO library_access(library_id,user_id,granted_at,role) VALUES (1,4,1,'reader')`,
		`UPDATE book_files SET deleted_at = 500 WHERE id = 2`,
	} {
		if _, err := d.Writer.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	reader := catalog.Viewer{UserID: 4}
	insertPersonalTrash(t, d, 10, 2, 10)
	insertPersonalTrash(t, d, 11, 3, 11)
	insertPersonalTrash(t, d, 12, 1, 12)

	for _, tc := range []struct {
		viewer catalog.Viewer
		want   []string
	}{
		{editor, []string{"book/1", "book/10"}},
		{owner, []string{"book/1", "book/11"}},
		{reader, nil},
		{admin, []string{"book/1", "book/12"}},
	} {
		items, err := s.List(ctx, tc.viewer, []string{"book"}, "")
		if err != nil {
			t.Fatalf("list books: %v", err)
		}
		if got := itemIDs(items); !slices.Equal(got, tc.want) {
			t.Fatalf("book trash for user %d = %v, want %v", tc.viewer.UserID, got, tc.want)
		}
	}
	for _, tc := range []struct {
		viewer catalog.Viewer
		want   []string
	}{
		{editor, []string{"format/2"}},
		{reader, nil},
		{admin, []string{"format/2"}},
	} {
		items, err := s.List(ctx, tc.viewer, []string{"format"}, "")
		if err != nil {
			t.Fatalf("list files: %v", err)
		}
		if got := itemIDs(items); !slices.Equal(got, tc.want) {
			t.Fatalf("file trash for user %d = %v, want %v", tc.viewer.UserID, got, tc.want)
		}
	}

	book := Ref{Type: "book", ID: "1"}
	if err := s.Apply(ctx, reader, []Ref{book}, true); !errors.Is(err, catalog.ErrForbidden) {
		t.Fatalf("reader book restore = %v", err)
	}
	if err := s.Apply(ctx, reader, []Ref{book}, false); !errors.Is(err, catalog.ErrForbidden) {
		t.Fatalf("reader book purge = %v", err)
	}
	if err := s.Apply(ctx, editor, []Ref{book}, false); !errors.Is(err, catalog.ErrForbidden) {
		t.Fatalf("editor book purge = %v", err)
	}
	if err := s.Apply(ctx, editor, []Ref{book}, true); err != nil {
		t.Fatalf("editor book restore = %v", err)
	}
	if _, err := d.Writer.ExecContext(ctx, `UPDATE books SET deleted_at = 300 WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if err := s.Apply(ctx, owner, []Ref{book}, false); err != nil {
		t.Fatalf("owner book purge = %v", err)
	}
	if got := countRows(t, d, `SELECT count(*) FROM books WHERE id = 1`); got != 0 {
		t.Fatalf("owner purge left %d book rows", got)
	}

	file := Ref{Type: "format", ID: "2"}
	if err := s.Apply(ctx, reader, []Ref{file}, true); !errors.Is(err, catalog.ErrForbidden) {
		t.Fatalf("reader file restore = %v", err)
	}
	if err := s.Apply(ctx, editor, []Ref{file}, false); !errors.Is(err, catalog.ErrForbidden) {
		t.Fatalf("editor file purge = %v", err)
	}
	if err := s.Apply(ctx, editor, []Ref{file}, true); err != nil {
		t.Fatalf("editor file restore = %v", err)
	}
	if _, err := d.Writer.ExecContext(ctx, `UPDATE book_files SET deleted_at = 600 WHERE id = 2`); err != nil {
		t.Fatal(err)
	}
	if err := s.Apply(ctx, owner, []Ref{file}, false); err != nil {
		t.Fatalf("owner file purge = %v", err)
	}

	// An administrator restores and purges their own personal-library trash.
	if err := s.Apply(ctx, admin, []Ref{{Type: "book", ID: "12"}}, true); err != nil {
		t.Fatalf("admin personal restore = %v", err)
	}
	if _, err := d.Writer.ExecContext(ctx, `UPDATE books SET deleted_at = 300 WHERE id = 12`); err != nil {
		t.Fatal(err)
	}
	if err := s.Apply(ctx, admin, []Ref{{Type: "book", ID: "12"}}, false); err != nil {
		t.Fatalf("admin personal purge = %v", err)
	}
	if got := countRows(t, d, `SELECT count(*) FROM books WHERE id = 12`); got != 0 {
		t.Fatalf("admin personal purge left %d rows", got)
	}
	// Another user's personal book is not even visible to the administrator.
	if err := s.Apply(ctx, admin, []Ref{{Type: "book", ID: "10"}}, false); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("admin foreign personal purge = %v", err)
	}
	// A personal owner cannot reach another owner's personal book.
	if err := s.Apply(ctx, owner, []Ref{{Type: "book", ID: "10"}}, true); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("foreign personal restore = %v", err)
	}
	// The personal owner restores and purges their own trashed book.
	personal := Ref{Type: "book", ID: "10"}
	if err := s.Apply(ctx, editor, []Ref{personal}, true); err != nil {
		t.Fatalf("personal restore = %v", err)
	}
	if _, err := d.Writer.ExecContext(ctx, `UPDATE books SET deleted_at = 400 WHERE id = 10`); err != nil {
		t.Fatal(err)
	}
	if err := s.Apply(ctx, editor, []Ref{personal}, false); err != nil {
		t.Fatalf("personal purge = %v", err)
	}
	if got := countRows(t, d, `SELECT count(*) FROM books WHERE id = 10`); got != 0 {
		t.Fatalf("personal purge left %d book rows", got)
	}
}

// TestHiddenPersonalBookTrashRequiresUnlock pins that a book the viewer hid on
// their own personal shelf stays out of the trash while the shelf is locked, and
// becomes listable, restorable and purgeable once it is unlocked. Book 21 proves
// the hidden filter follows the viewer: only the viewer's own hidden row hides a
// book, and book 22, which another reader hid on their own personal shelf, never
// hides the viewer's books.
func TestHiddenPersonalBookTrashRequiresUnlock(t *testing.T) {
	s, d := fixture(t)
	ctx := context.Background()
	insertPersonalTrash(t, d, 20, 2, 20)
	insertPersonalTrash(t, d, 30, 3, 22)
	for _, statement := range []string{
		`INSERT INTO books(id,library_id,title,sort_title,owner_id,visibility,created_at,updated_at,deleted_at)
			VALUES (21,20,'Other personal book','other personal book',2,'private',1,1,100)`,
		`INSERT INTO book_hidden(user_id,book_id,hidden_by,created_at) VALUES (2,20,2,1),(3,22,3,1)`,
	} {
		if _, err := d.Writer.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	locked := catalog.Viewer{UserID: 2}
	unlocked := catalog.Viewer{UserID: 2, PrivateShelfUnlocked: true}
	listBooks := func(v catalog.Viewer) []string {
		t.Helper()
		items, err := s.List(ctx, v, []string{"book"}, "")
		if err != nil {
			t.Fatalf("list books: %v", err)
		}
		return itemIDs(items)
	}
	if got := listBooks(locked); !slices.Contains(got, "book/21") || slices.Contains(got, "book/20") || slices.Contains(got, "book/22") {
		t.Fatalf("locked list = %v", got)
	}
	hidden := Ref{Type: "book", ID: "20"}
	if err := s.Apply(ctx, locked, []Ref{hidden}, true); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("locked restore = %v", err)
	}
	if err := s.Apply(ctx, locked, []Ref{hidden}, false); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("locked purge = %v", err)
	}
	if got := listBooks(unlocked); !slices.Contains(got, "book/20") || !slices.Contains(got, "book/21") || slices.Contains(got, "book/22") {
		t.Fatalf("unlocked list = %v", got)
	}
	if err := s.Apply(ctx, unlocked, []Ref{hidden}, true); err != nil {
		t.Fatalf("unlocked restore = %v", err)
	}
	if got := countRows(t, d, `SELECT count(*) FROM books WHERE id = 20 AND deleted_at IS NULL`); got != 1 {
		t.Fatalf("unlocked restore left the book trashed: %d", got)
	}
	if _, err := d.Writer.ExecContext(ctx, `UPDATE books SET deleted_at = 300 WHERE id = 20`); err != nil {
		t.Fatal(err)
	}
	if err := s.Apply(ctx, unlocked, []Ref{hidden}, false); err != nil {
		t.Fatalf("unlocked purge = %v", err)
	}
	if got := countRows(t, d, `SELECT count(*) FROM books WHERE id = 20`); got != 0 {
		t.Fatalf("unlocked purge left %d book rows", got)
	}
}

// TestBookTrashBatchRollsBackOnForbiddenItem pins that a batch touching an
// unauthorized book leaves every earlier mutation rolled back.
func TestBookTrashBatchRollsBackOnForbiddenItem(t *testing.T) {
	s, d := fixture(t)
	ctx := context.Background()
	editor := catalog.Viewer{UserID: 2}
	if _, err := d.Writer.ExecContext(ctx, `UPDATE library_access SET role = 'editor' WHERE library_id = 1 AND user_id = 2`); err != nil {
		t.Fatal(err)
	}
	insertPersonalTrash(t, d, 11, 3, 11)
	err := s.Apply(ctx, editor, []Ref{
		{Type: "book", ID: "1"},
		{Type: "book", ID: "11"},
	}, true)
	if !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("mixed batch = %v", err)
	}
	if got := countRows(t, d, `SELECT count(*) FROM books WHERE id = 1 AND deleted_at IS NOT NULL`); got != 1 {
		t.Fatalf("batch rollback left book 1 restored: %d", got)
	}
}

// insertPersonalTrash provisions one personal library with a trashed private book.
func insertPersonalTrash(t *testing.T, d *db.DB, libraryID, ownerID, bookID int64) {
	t.Helper()
	ctx := context.Background()
	if _, err := d.Writer.ExecContext(ctx, `INSERT INTO libraries(id,name,slug,kind,personal_owner_id,created_at,updated_at)
		VALUES (?,?,?, 'personal', ?, 1, 1)`,
		libraryID, fmt.Sprintf("Personal %d", libraryID), fmt.Sprintf("personal-%d", libraryID), ownerID); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Writer.ExecContext(ctx, `INSERT INTO books(id,library_id,title,sort_title,owner_id,visibility,created_at,updated_at,deleted_at)
		VALUES (?,?,?,?,?, 'private', 1, 1, 100)`,
		bookID, libraryID, fmt.Sprintf("Personal book %d", bookID), fmt.Sprintf("personal book %d", bookID), ownerID); err != nil {
		t.Fatal(err)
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
	bookCover := Cover{Kind: "book", ID: 2, Title: "Active book", URL: "/api/v1/books/2/cover?v=" + strings.Repeat("c", 64)}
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

func TestListFoldsDuplicateAnnotationsToCanonical(t *testing.T) {
	s, d := fixture(t)
	ctx := context.Background()
	reader := catalog.Viewer{UserID: 2}
	highlight := "00000000-0000-0000-0000-000000000101"
	note := "00000000-0000-0000-0000-000000000102"
	page := "00000000-0000-0000-0000-000000000103"
	insertTrashedHighlight(t, d, highlight, 2, "shared passage", "highlight", "", "yellow", 100, 100)
	insertTrashedPageAnnotation(t, d, page, 2, "text", `{"text":"shared passage","color":"pink"}`, 150, 150)
	insertTrashedHighlight(t, d, note, 2, "shared passage", "underline", "my comment", "blue", 200, 200)
	pageCanonical := "00000000-0000-0000-0000-000000000104"
	insertTrashedHighlight(t, d, "00000000-0000-0000-0000-000000000105", 2, "beta passage", "highlight", "", "yellow", 120, 120)
	insertTrashedPageAnnotation(t, d, pageCanonical, 2, "text", `{"text":"beta passage","color":"green"}`, 300, 300)

	items, err := s.List(ctx, reader, nil, "shared passage")
	if err != nil || len(items) != 1 {
		t.Fatalf("folded duplicates = %+v, %v", items, err)
	}
	got := items[0]
	if got.ID != "highlight:"+note || got.Type != "note" || got.Title != "shared passage" ||
		got.Subtitle != "" || got.RestoreTo != "" {
		t.Fatalf("canonical note = %+v", got)
	}
	if want := (Cover{Kind: "book", ID: 2, Title: "Active book", URL: "/api/v1/books/2/cover?v=" + strings.Repeat("c", 64)}); got.Cover == nil || *got.Cover != want {
		t.Fatalf("note cover = %+v, want %+v", got.Cover, want)
	}
	items, err = s.List(ctx, reader, nil, "beta passage")
	if err != nil || len(items) != 1 || items[0].ID != "page:"+pageCanonical || items[0].Type != "note" {
		t.Fatalf("canonical page annotation = %+v, %v", items, err)
	}
}

func TestListAnnotationFilterNeverResurrectsDuplicateLoser(t *testing.T) {
	s, d := fixture(t)
	ctx := context.Background()
	reader := catalog.Viewer{UserID: 2}
	older := "00000000-0000-0000-0000-000000000201"
	newer := "00000000-0000-0000-0000-000000000202"
	insertTrashedHighlight(t, d, older, 2, "gamma words", "highlight", "", "yellow", 100, 100)
	insertTrashedHighlight(t, d, newer, 2, "gamma words", "highlight", "canonical comment", "blue", 200, 200)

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

// TestFoldPrefersLargerRawRowIDAcrossTables pins the last tie-break of the
// duplicate ranking: with equal body, deletion time and update time across both
// annotation tables only the raw row ID decides, never the prefixed item ID.
func TestFoldPrefersLargerRawRowIDAcrossTables(t *testing.T) {
	s, d := fixture(t)
	ctx := context.Background()
	reader := catalog.Viewer{UserID: 2}
	highlight := "00000000-0000-0000-0000-000000000321"
	page := "00000000-0000-0000-0000-000000000320"
	insertTrashedHighlight(t, d, highlight, 2, "raw id words", "highlight", "", "yellow", 100, 100)
	insertTrashedPageAnnotation(t, d, page, 2, "text", `{"text":"raw id words","color":"pink"}`, 100, 100)

	items, err := s.List(ctx, reader, nil, "raw id words")
	if err != nil || len(items) != 1 || items[0].ID != "highlight:"+highlight || items[0].Type != "highlight" {
		t.Fatalf("raw row ID tie break = %+v, %v", items, err)
	}
	if err := s.Apply(ctx, reader, []Ref{{Type: "annotation", ID: "page:" + page}}, true); !errors.Is(err, catalog.ErrInvalid) {
		t.Fatalf("non-canonical page row restore = %v", err)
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

func TestRestoreCanonicalPurgesDuplicateSiblings(t *testing.T) {
	s, d := fixture(t)
	ctx := context.Background()
	reader := catalog.Viewer{UserID: 2}
	older := "00000000-0000-0000-0000-000000000601"
	canonical := "00000000-0000-0000-0000-000000000602"
	page := "00000000-0000-0000-0000-000000000603"
	live := "00000000-0000-0000-0000-000000000604"
	insertTrashedHighlight(t, d, older, 2, "merge words", "highlight", "", "yellow", 100, 100)
	insertTrashedHighlight(t, d, canonical, 2, "merge words", "underline", "note body", "blue", 200, 200)
	insertTrashedPageAnnotation(t, d, page, 2, "text", `{"text":"merge words","color":"pink"}`, 150, 150)
	insertLiveHighlight(t, d, live, 2, "merge words")
	indexHighlight(t, d, older, "stale legacy body")

	if err := s.Apply(ctx, reader, []Ref{{Type: "annotation", ID: "highlight:" + canonical}}, true); err != nil {
		t.Fatal(err)
	}
	var deleted sql.NullInt64
	var text, body, locator string
	var purged int
	if err := d.Reader.QueryRowContext(ctx, `SELECT deleted_at,text,body_md,locator,purged FROM highlights WHERE id=?`,
		canonical).Scan(&deleted, &text, &body, &locator, &purged); err != nil {
		t.Fatal(err)
	}
	if deleted.Valid || purged != 0 || text != "merge words" || body != "note body" || locator != "{}" {
		t.Fatalf("restored canonical = deleted %v text %q body %q locator %q purged %d", deleted, text, body, locator, purged)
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

func TestPurgeCanonicalScrubsWholeDuplicateGroup(t *testing.T) {
	s, d := fixture(t)
	ctx := context.Background()
	reader := catalog.Viewer{UserID: 2}
	older := "00000000-0000-0000-0000-000000000701"
	canonical := "00000000-0000-0000-0000-000000000702"
	page := "00000000-0000-0000-0000-000000000703"
	live := "00000000-0000-0000-0000-000000000704"
	insertTrashedHighlight(t, d, older, 2, "purge words", "highlight", "", "yellow", 100, 100)
	insertTrashedHighlight(t, d, canonical, 2, "purge words", "highlight", "purge comment", "blue", 300, 300)
	insertTrashedPageAnnotation(t, d, page, 2, "text", `{"text":"purge words","color":"pink"}`, 200, 200)
	insertLiveHighlight(t, d, live, 2, "purge words")
	indexHighlight(t, d, older, "legacy older body")
	indexHighlight(t, d, canonical, "legacy canonical body")

	if err := s.Apply(ctx, reader, []Ref{{Type: "annotation", ID: "highlight:" + canonical}}, false); err != nil {
		t.Fatal(err)
	}
	rows, err := d.Reader.QueryContext(ctx, `SELECT text,body_md,purged FROM highlights WHERE id IN (?,?,?) ORDER BY id`, older, canonical, live)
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
	if err := s.Apply(ctx, reader, []Ref{{Type: "annotation", ID: "highlight:" + canonical}}, true); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("purged canonical restored = %v", err)
	}
}

func TestRestoreNonCanonicalDuplicateIsRejected(t *testing.T) {
	s, d := fixture(t)
	ctx := context.Background()
	reader := catalog.Viewer{UserID: 2}
	older := "00000000-0000-0000-0000-000000000801"
	canonical := "00000000-0000-0000-0000-000000000802"
	insertTrashedHighlight(t, d, older, 2, "hidden words", "highlight", "", "yellow", 100, 100)
	insertTrashedHighlight(t, d, canonical, 2, "hidden words", "highlight", "", "yellow", 200, 200)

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
	if err := s.Apply(ctx, reader, []Ref{{Type: "annotation", ID: "highlight:" + canonical}}, true); err != nil {
		t.Fatal(err)
	}
}

// TestFoldFoldsPunctuationVariantOfCommentedNote is the reported regression: a
// trashed note and a plain highlight of the same passage that differs only by a
// trailing mark must show as one note row that carries its comment body.
func TestFoldFoldsPunctuationVariantOfCommentedNote(t *testing.T) {
	s, d := fixture(t)
	ctx := context.Background()
	reader := catalog.Viewer{UserID: 2}
	note := "00000000-0000-0000-0000-000000000911"
	plain := "00000000-0000-0000-0000-000000000912"
	insertTrashedHighlight(t, d, note, 2, "Don’t read this book", "highlight", "Too late for warnings.", "blue", 100, 100)
	insertTrashedHighlight(t, d, plain, 2, "Don’t read this book!", "highlight", "", "yellow", 200, 200)

	items, err := s.List(ctx, reader, nil, "read this book")
	if err != nil || len(items) != 1 {
		t.Fatalf("folded note = %+v, %v", items, err)
	}
	if got := items[0]; got.ID != "highlight:"+note || got.Type != "note" ||
		got.Title != "Don’t read this book" || got.Body != "Too late for warnings." {
		t.Fatalf("canonical note = %+v", got)
	}
}

// TestListAnnotationSearchRunsOnFoldedCanonicalRow is the reported dead end: the
// query selects only the plain punctuation variant, while the mutation path picks
// the comment-carrying sibling. The listing must offer the row a restore or a
// delete then accepts. A query that folds to nothing cannot match a folded text,
// so it falls back to the literal search: it reaches the unfoldable
// punctuation-only row and still never a duplicate-group loser.
func TestListAnnotationSearchRunsOnFoldedCanonicalRow(t *testing.T) {
	s, d := fixture(t)
	ctx := context.Background()
	reader := catalog.Viewer{UserID: 2}
	note := "00000000-0000-0000-0000-000000000961"
	plain := "00000000-0000-0000-0000-000000000962"
	marks := "00000000-0000-0000-0000-000000000965"
	insertTrashedHighlight(t, d, note, 2, "Don't read this book", "highlight", "keep me", "blue", 100, 100)
	insertTrashedHighlight(t, d, plain, 2, "Don't read this book!", "underline", "", "yellow", 200, 200)
	insertTrashedHighlight(t, d, marks, 2, "!!!", "highlight", "", "green", 300, 300)

	// Both queries fold to nothing, so the literal fallback alone decides. The
	// punctuation-only row is unfoldable and therefore listed on its own, while the
	// plain sibling stays hidden behind its canonical survivor even though its text
	// literally contains the mark.
	for _, query := range []string{"!!!", "!"} {
		items, err := s.List(ctx, reader, nil, query)
		if err != nil || !reflect.DeepEqual(itemIDs(items), []string{"highlight/highlight:" + marks}) {
			t.Fatalf("query folding to nothing %q = %v, %v", query, itemIDs(items), err)
		}
	}
	items, err := s.List(ctx, reader, nil, "read this book!")
	if err != nil || len(items) != 1 {
		t.Fatalf("folded search = %+v, %v", items, err)
	}
	got := items[0]
	if got.ID != "highlight:"+note || got.Type != "note" || got.Title != "Don't read this book" || got.Body != "keep me" {
		t.Fatalf("folded search row = %+v", got)
	}
	err = s.Apply(ctx, reader, []Ref{{Type: got.Type, ID: got.ID}}, true)
	if errors.Is(err, catalog.ErrInvalid) {
		t.Fatalf("listed row rejected on restore: %v", err)
	}
	if err != nil {
		t.Fatalf("listed row restore = %v", err)
	}

	purged := "00000000-0000-0000-0000-000000000963"
	purgePlain := "00000000-0000-0000-0000-000000000964"
	insertTrashedHighlight(t, d, purged, 2, "Leave this shelf", "highlight", "drop me", "blue", 100, 100)
	insertTrashedHighlight(t, d, purgePlain, 2, "Leave this shelf!!", "underline", "", "yellow", 200, 200)
	items, err = s.List(ctx, reader, nil, "shelf!!")
	if err != nil || len(items) != 1 || items[0].ID != "highlight:"+purged || items[0].Body != "drop me" {
		t.Fatalf("folded search for delete = %+v, %v", items, err)
	}
	err = s.Apply(ctx, reader, []Ref{{Type: items[0].Type, ID: items[0].ID}}, false)
	if errors.Is(err, catalog.ErrInvalid) {
		t.Fatalf("listed row rejected on delete: %v", err)
	}
	if err != nil {
		t.Fatalf("listed row purge = %v", err)
	}
}

// TestFoldNormalizesWhitespaceButNotCaseOrDictionaryText pins what the fold key
// normalizes: whitespace runs and edge punctuation fold, including a Unicode
// ellipsis and a long ASCII mark run, while case and dictionary definitions stay
// apart, and a text that folds to nothing keeps its own row.
func TestFoldNormalizesWhitespaceButNotCaseOrDictionaryText(t *testing.T) {
	s, d := fixture(t)
	ctx := context.Background()
	reader := catalog.Viewer{UserID: 2}
	addLiveBook(t, d, 3, "Second book")
	spaced := "00000000-0000-0000-0000-000000000921"
	renormalized := "00000000-0000-0000-0000-000000000922"
	insertTrashedHighlight(t, d, spaced, 3, "line one\nline two", "highlight", "", "yellow", 100, 100)
	insertTrashedHighlight(t, d, renormalized, 3, "  line   one line two  ", "highlight", "", "yellow", 200, 200)
	for _, id := range []string{"00000000-0000-0000-0000-000000000923", "00000000-0000-0000-0000-000000000924"} {
		text := "Case Words"
		if strings.HasSuffix(id, "924") {
			text = "case words"
		}
		insertTrashedHighlight(t, d, id, 3, text, "highlight", "", "yellow", 300, 300)
	}
	for _, id := range []string{"00000000-0000-0000-0000-000000000925", "00000000-0000-0000-0000-000000000926"} {
		text := "gorge"
		if strings.HasSuffix(id, "926") {
			text = "gorge\ng2:d3\nn. 咽喉"
		}
		insertTrashedHighlight(t, d, id, 3, text, "highlight", "", "yellow", 400, 400)
	}
	for _, id := range []string{"00000000-0000-0000-0000-000000000927", "00000000-0000-0000-0000-000000000928",
		"00000000-0000-0000-0000-000000000929"} {
		text := map[string]string{
			"00000000-0000-0000-0000-000000000927": "...",
			"00000000-0000-0000-0000-000000000928": "!!!",
			"00000000-0000-0000-0000-000000000929": " (" + ") ",
		}[id]
		insertTrashedHighlight(t, d, id, 3, text, "highlight", "", "yellow", 500, 500)
	}

	for id, text := range map[string]string{
		"00000000-0000-0000-0000-00000000092a": "line",
		"00000000-0000-0000-0000-00000000092b": "line…",
		"00000000-0000-0000-0000-00000000092c": "line!!!...",
	} {
		insertTrashedHighlight(t, d, id, 3, text, "highlight", "", "yellow", 600, 600)
	}

	items, err := s.List(ctx, reader, nil, "Second book")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"highlight/highlight:" + renormalized,
		"highlight/highlight:00000000-0000-0000-0000-000000000923",
		"highlight/highlight:00000000-0000-0000-0000-000000000924",
		"highlight/highlight:00000000-0000-0000-0000-000000000925",
		"highlight/highlight:00000000-0000-0000-0000-000000000926",
		"highlight/highlight:00000000-0000-0000-0000-000000000927",
		"highlight/highlight:00000000-0000-0000-0000-000000000928",
		"highlight/highlight:00000000-0000-0000-0000-000000000929",
		"highlight/highlight:00000000-0000-0000-0000-00000000092c",
	}
	if got := itemIDs(items); !reflect.DeepEqual(got, want) {
		t.Fatalf("folded items = %v, want %v", got, want)
	}
	for _, item := range items {
		if item.ID == "highlight:"+renormalized && item.Title != "  line   one line two  " {
			t.Fatalf("canonical title = %q", item.Title)
		}
	}
}

// TestRestoreCanonicalNotePurgesNormalizedSiblings restores the comment-carrying
// row even though a plain punctuation variant was deleted later, and that restore
// retires the whole normalized group across both annotation tables.
func TestRestoreCanonicalNotePurgesNormalizedSiblings(t *testing.T) {
	s, d := fixture(t)
	ctx := context.Background()
	reader := catalog.Viewer{UserID: 2}
	note := "00000000-0000-0000-0000-000000000931"
	newer := "00000000-0000-0000-0000-000000000932"
	page := "00000000-0000-0000-0000-000000000933"
	live := "00000000-0000-0000-0000-000000000934"
	insertTrashedHighlight(t, d, note, 2, "Don’t read this book", "highlight", "Too late for warnings.", "blue", 100, 100)
	insertTrashedHighlight(t, d, newer, 2, "Don’t read this book!", "underline", "", "yellow", 200, 200)
	insertTrashedPageAnnotation(t, d, page, 2, "text", `{"text":"Don’t read this book?","color":"pink"}`, 150, 150)
	insertLiveHighlight(t, d, live, 2, "Don’t read this book")
	indexHighlight(t, d, newer, "stale plain body")

	if err := s.Apply(ctx, reader, []Ref{{Type: "annotation", ID: "highlight:" + note}}, true); err != nil {
		t.Fatal(err)
	}
	var deleted sql.NullInt64
	var text, body string
	var purged int
	if err := d.Reader.QueryRowContext(ctx, `SELECT deleted_at,text,body_md,purged FROM highlights WHERE id=?`,
		note).Scan(&deleted, &text, &body, &purged); err != nil {
		t.Fatal(err)
	}
	if deleted.Valid || purged != 0 || text != "Don’t read this book" || body != "Too late for warnings." {
		t.Fatalf("restored note = deleted %v text %q body %q purged %d", deleted, text, body, purged)
	}
	if err := d.Reader.QueryRowContext(ctx, `SELECT text,body_md,purged FROM highlights WHERE id=?`,
		newer).Scan(&text, &body, &purged); err != nil {
		t.Fatal(err)
	}
	if purged != 1 || text != "" || body != "" {
		t.Fatalf("purged sibling = text %q body %q purged %d", text, body, purged)
	}
	var data string
	if err := d.Reader.QueryRowContext(ctx, `SELECT data,purged FROM page_annotations WHERE id=?`, page).Scan(&data, &purged); err != nil {
		t.Fatal(err)
	}
	if purged != 1 || data != "{}" {
		t.Fatalf("purged page annotation = %q, purged %d", data, purged)
	}
	if err := d.Reader.QueryRowContext(ctx, `SELECT deleted_at,text,purged FROM highlights WHERE id=?`, live).
		Scan(&deleted, &text, &purged); err != nil {
		t.Fatal(err)
	}
	if deleted.Valid || text != "Don’t read this book" || purged != 0 {
		t.Fatalf("live duplicate damaged = deleted %v text %q purged %d", deleted, text, purged)
	}
	if got := highlightCount(t, d, "stale plain body"); got != 0 {
		t.Fatalf("purged sibling kept its search row: %d", got)
	}
	// The restore inserts one search row for the restored note, and no purged
	// sibling keeps its own.
	if got := highlightCount(t, d, "Too late for warnings."); got != 1 {
		t.Fatalf("restored note search rows = %d", got)
	}
	items, err := s.List(ctx, reader, nil, "read this book")
	if err != nil || len(items) != 0 {
		t.Fatalf("restored group still in trash = %+v, %v", items, err)
	}
}

// TestRestoreNonCanonicalPlainSiblingIsRejected pins the other half of the
// body-first rule: the comment-carrying row is reachable, the plain sibling only
// through it.
func TestRestoreNonCanonicalPlainSiblingIsRejected(t *testing.T) {
	s, d := fixture(t)
	ctx := context.Background()
	reader := catalog.Viewer{UserID: 2}
	note := "00000000-0000-0000-0000-000000000941"
	plain := "00000000-0000-0000-0000-000000000942"
	insertTrashedHighlight(t, d, note, 2, "hidden note", "highlight", "kept comment", "blue", 100, 100)
	insertTrashedHighlight(t, d, plain, 2, "hidden note!", "highlight", "", "yellow", 200, 200)

	for _, restore := range []bool{true, false} {
		err := s.Apply(ctx, reader, []Ref{{Type: "annotation", ID: "highlight:" + plain}}, restore)
		if !errors.Is(err, catalog.ErrInvalid) {
			t.Fatalf("plain sibling restore=%v = %v", restore, err)
		}
	}
	var deleted sql.NullInt64
	var purged int
	if err := d.Reader.QueryRowContext(ctx, `SELECT deleted_at,purged FROM highlights WHERE id=?`, plain).Scan(&deleted, &purged); err != nil {
		t.Fatal(err)
	}
	if !deleted.Valid || purged != 0 {
		t.Fatalf("rejected sibling mutated = deleted %v purged %d", deleted, purged)
	}
	if err := s.Apply(ctx, reader, []Ref{{Type: "annotation", ID: "highlight:" + note}}, true); err != nil {
		t.Fatal(err)
	}
}

// TestPurgeCanonicalNoteScrubsNormalizedGroup purges one normalized group whole:
// every tombstoned variant across both tables is scrubbed, its highlight search
// rows disappear, and live rows stay untouched.
func TestPurgeCanonicalNoteScrubsNormalizedGroup(t *testing.T) {
	s, d := fixture(t)
	ctx := context.Background()
	reader := catalog.Viewer{UserID: 2}
	note := "00000000-0000-0000-0000-000000000951"
	plain := "00000000-0000-0000-0000-000000000952"
	spaced := "00000000-0000-0000-0000-000000000953"
	page := "00000000-0000-0000-0000-000000000954"
	live := "00000000-0000-0000-0000-000000000955"
	other := "00000000-0000-0000-0000-000000000956"
	insertTrashedHighlight(t, d, note, 2, "Don’t read this book", "highlight", "Too late for warnings.", "blue", 100, 100)
	insertTrashedHighlight(t, d, plain, 2, "Don’t read this book!", "highlight", "", "yellow", 200, 200)
	insertTrashedHighlight(t, d, spaced, 2, "  Don’t read this   book  ", "underline", "", "yellow", 250, 250)
	insertTrashedPageAnnotation(t, d, page, 2, "text", `{"text":"Don’t read this book?","color":"pink"}`, 150, 150)
	insertLiveHighlight(t, d, live, 2, "Don’t read this book")
	insertTrashedHighlight(t, d, other, 2, "unrelated words", "highlight", "", "yellow", 300, 300)
	indexHighlight(t, d, plain, "plain sibling body")
	indexHighlight(t, d, spaced, "spaced sibling body")
	indexHighlight(t, d, other, "unrelated body")

	if err := s.Apply(ctx, reader, []Ref{{Type: "annotation", ID: "highlight:" + note}}, false); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{note, plain, spaced} {
		var text, body string
		var purged int
		if err := d.Reader.QueryRowContext(ctx, `SELECT text,body_md,purged FROM highlights WHERE id=?`, id).
			Scan(&text, &body, &purged); err != nil {
			t.Fatal(err)
		}
		if purged != 1 || text != "" || body != "" {
			t.Fatalf("purged highlight %s = text %q body %q purged %d", id, text, body, purged)
		}
	}
	var data string
	var purged int
	if err := d.Reader.QueryRowContext(ctx, `SELECT data,purged FROM page_annotations WHERE id=?`, page).Scan(&data, &purged); err != nil {
		t.Fatal(err)
	}
	if purged != 1 || data != "{}" {
		t.Fatalf("purged page annotation = %q, purged %d", data, purged)
	}
	var deleted sql.NullInt64
	var text string
	if err := d.Reader.QueryRowContext(ctx, `SELECT deleted_at,text,purged FROM highlights WHERE id=?`, live).
		Scan(&deleted, &text, &purged); err != nil {
		t.Fatal(err)
	}
	if deleted.Valid || text != "Don’t read this book" || purged != 0 {
		t.Fatalf("live row damaged = deleted %v text %q purged %d", deleted, text, purged)
	}
	if err := d.Reader.QueryRowContext(ctx, `SELECT purged FROM highlights WHERE id=?`, other).Scan(&purged); err != nil || purged != 0 {
		t.Fatalf("unrelated row purged = %d, %v", purged, err)
	}
	for _, phrase := range []string{"plain sibling body", "spaced sibling body"} {
		if got := highlightCount(t, d, phrase); got != 0 {
			t.Fatalf("purged group kept the search row %q: %d", phrase, got)
		}
	}
	if got := highlightCount(t, d, "unrelated body"); got != 1 {
		t.Fatalf("unrelated search row = %d", got)
	}
}

// trashLibrary seeds one more library with one book, then trashes both, so
// restore, purge and the book restore prompt have a real library payload. The
// book's own trash stamp is optional: a book of a trashed library is not trashed
// by the library, because the view already hides it.
func trashLibrary(t *testing.T, d *db.DB, id int64, name string, bookID int64, bookDeletedAt any) {
	t.Helper()
	ctx := context.Background()
	if _, err := d.Writer.ExecContext(ctx,
		`INSERT INTO libraries(id,name,slug,created_at,updated_at,deleted_at) VALUES (?,?,?,1,1,500)`,
		id, name, strings.ToLower(name)); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Writer.ExecContext(ctx,
		`INSERT INTO books(id,library_id,title,sort_title,created_at,updated_at,deleted_at) VALUES (?,?,?,?,1,1,?)`,
		bookID, id, name+" book", name+" book", bookDeletedAt); err != nil {
		t.Fatal(err)
	}
}

func countRows(t *testing.T, d *db.DB, statement string, args ...any) int {
	t.Helper()
	var count int
	if err := d.Reader.QueryRowContext(context.Background(), statement, args...).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

// TestLibraryTrashListAndRestore pins the library item shape, the admin gate and
// the restore that brings the library's books back through the view.
func TestLibraryTrashListAndRestore(t *testing.T) {
	s, d := fixture(t)
	ctx := context.Background()
	admin := catalog.Viewer{UserID: 1, IsAdmin: true}
	reader := catalog.Viewer{UserID: 2}
	trashLibrary(t, d, 2, "Branch", 3, nil)
	if got := countRows(t, d, `SELECT count(*) FROM active_books WHERE id = 3`); got != 0 {
		t.Fatalf("book of a trashed library is still active: %d", got)
	}
	if items, err := s.List(ctx, reader, []string{"library"}, ""); err != nil || len(items) != 0 {
		t.Fatalf("reader library trash = %+v, %v", items, err)
	}
	items, err := s.List(ctx, admin, []string{"library"}, "")
	if err != nil || len(items) != 1 {
		t.Fatalf("library trash = %+v, %v", items, err)
	}
	want := Item{ID: "2", Type: "library", Title: "Branch", Subtitle: "branch", DeletedAt: deletedStamp(500)}
	if items[0] != want {
		t.Fatalf("library item = %+v, want %+v", items[0], want)
	}
	ref := Ref{Type: "library", ID: "2"}
	if err := s.Apply(ctx, reader, []Ref{ref}, true); !errors.Is(err, catalog.ErrForbidden) {
		t.Fatalf("non-admin library restore = %v", err)
	}
	if err := s.Apply(ctx, reader, []Ref{ref}, false); !errors.Is(err, catalog.ErrForbidden) {
		t.Fatalf("non-admin library purge = %v", err)
	}
	if err := s.Apply(ctx, admin, []Ref{ref}, true); err != nil {
		t.Fatal(err)
	}
	if got := countRows(t, d, `SELECT count(*) FROM active_books WHERE id = 3`); got != 1 {
		t.Fatalf("book of the restored library is hidden: %d", got)
	}
	if err := s.Apply(ctx, admin, []Ref{ref}, true); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("second library restore = %v", err)
	}
	// A live library is not a trash ref: its row is not trashed, so both
	// mutations report it missing instead of touching it.
	if err := s.Apply(ctx, admin, []Ref{{Type: "library", ID: "1"}}, true); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("live library restore = %v", err)
	}
	if err := s.Apply(ctx, admin, []Ref{{Type: "library", ID: "1"}}, false); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("live library purge = %v", err)
	}
}

// TestLibraryPurgeGuardsAndImportCascade pins the purge guards and the accepted
// cascade: the library's access grants and import history disappear with it.
func TestLibraryPurgeGuardsAndImportCascade(t *testing.T) {
	s, d := fixture(t)
	ctx := context.Background()
	admin := catalog.Viewer{UserID: 1, IsAdmin: true}
	trashLibrary(t, d, 2, "Branch", 3, nil)
	for _, statement := range []string{
		`INSERT INTO library_access(library_id,user_id,granted_at) VALUES (2,2,1)`,
		`INSERT INTO import_jobs(id,source,library_id,user_id,original_name,status,created_at) VALUES (1,'upload',2,1,'branch.epub','imported',1)`,
	} {
		if _, err := d.Writer.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	ref := Ref{Type: "library", ID: "2"}
	// The books are invisible while the library is trashed, so the only route that
	// empties it is restore, empty, delete again; the detail has to say so.
	if err := s.Apply(ctx, admin, []Ref{ref}, false); !errors.Is(err, catalog.ErrConflict) ||
		!strings.Contains(err.Error(), "restore the library first") {
		t.Fatalf("purge with books = %v", err)
	}
	if _, err := d.Writer.ExecContext(ctx, `UPDATE books SET library_id = 1 WHERE id = 3`); err != nil {
		t.Fatal(err)
	}
	if err := s.Apply(ctx, admin, []Ref{ref}, false); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`SELECT count(*) FROM libraries WHERE id = 2`,
		`SELECT count(*) FROM library_access WHERE library_id = 2`,
		`SELECT count(*) FROM import_jobs WHERE id = 1`,
	} {
		if got := countRows(t, d, statement); got != 0 {
			t.Fatalf("%s left %d rows", statement, got)
		}
	}
	if got := countRows(t, d, `SELECT count(*) FROM active_books WHERE id = 3`); got != 1 {
		t.Fatalf("moved book lost by the purge: %d", got)
	}
}

// TestBookRestoreRequiresLibraryChoice pins the restore-time contract: the batch
// aborts with the typed error while the choice is missing, and the restore action
// brings the whole library back.
func TestBookRestoreRequiresLibraryChoice(t *testing.T) {
	s, d := fixture(t)
	ctx := context.Background()
	admin := catalog.Viewer{UserID: 1, IsAdmin: true}
	trashLibrary(t, d, 2, "Branch", 3, 600)
	book := Ref{Type: "book", ID: "3"}
	err := s.Apply(ctx, admin, []Ref{book}, true)
	var required *LibraryChoiceRequiredError
	if !errors.As(err, &required) {
		t.Fatalf("restore without choice = %v", err)
	}
	if !slices.Equal(required.Items, []Ref{book}) {
		t.Fatalf("choice items = %+v", required.Items)
	}
	if got := countRows(t, d, `SELECT count(*) FROM books WHERE id = 3 AND deleted_at IS NOT NULL`); got != 1 {
		t.Fatal("the rejected batch restored the book")
	}
	if got := countRows(t, d, `SELECT count(*) FROM libraries WHERE id = 2 AND deleted_at IS NOT NULL`); got != 1 {
		t.Fatal("the rejected batch restored the library")
	}
	if err := s.Apply(ctx, admin, []Ref{book}, true, LibraryChoice{Action: LibraryActionRestore}); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`SELECT count(*) FROM libraries WHERE id = 2 AND deleted_at IS NOT NULL`,
		`SELECT count(*) FROM books WHERE id = 3 AND deleted_at IS NOT NULL`,
	} {
		if got := countRows(t, d, statement); got != 0 {
			t.Fatalf("%s = %d after the choice restore", statement, got)
		}
	}
	if got := countRows(t, d, `SELECT count(*) FROM active_books WHERE id = 3 AND library_id = 2`); got != 1 {
		t.Fatalf("restored book is hidden: %d", got)
	}
	for _, tc := range []struct {
		name    string
		refs    []Ref
		restore bool
		choice  LibraryChoice
	}{
		{"unknown action", []Ref{book}, true, LibraryChoice{Action: "move"}},
		{"restore with destination", []Ref{book}, true, LibraryChoice{Action: LibraryActionRestore, LibraryID: 1}},
		{"keep without destination", []Ref{book}, true, LibraryChoice{Action: LibraryActionKeep}},
		{"choice on purge", []Ref{book}, false, LibraryChoice{Action: LibraryActionRestore}},
	} {
		if err := s.Apply(ctx, admin, tc.refs, tc.restore, tc.choice); !errors.Is(err, catalog.ErrInvalid) {
			t.Fatalf("%s = %v", tc.name, err)
		}
	}
}

// TestBookRestoreKeepMovesToDestination pins the keep action: the book is moved
// out of the trashed library into a live destination and only then restored.
func TestBookRestoreKeepMovesToDestination(t *testing.T) {
	s, d := fixture(t)
	ctx := context.Background()
	admin := catalog.Viewer{UserID: 1, IsAdmin: true}
	trashLibrary(t, d, 2, "Branch", 3, 600)
	if _, err := d.Writer.ExecContext(ctx, `INSERT INTO libraries(id,name,slug,created_at,updated_at) VALUES (3,'Annex','annex',1,1)`); err != nil {
		t.Fatal(err)
	}
	book := Ref{Type: "book", ID: "3"}
	keep := func(destination int64) error {
		return s.Apply(ctx, admin, []Ref{book}, true, LibraryChoice{Action: LibraryActionKeep, LibraryID: destination})
	}
	if err := keep(2); !errors.Is(err, catalog.ErrInvalid) {
		t.Fatalf("keep into the trashed source = %v", err)
	}
	if err := keep(99); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("keep into a missing library = %v", err)
	}
	if err := keep(3); err != nil {
		t.Fatal(err)
	}
	var libraryID int64
	var deleted sql.NullInt64
	if err := d.Reader.QueryRowContext(ctx, `SELECT library_id, deleted_at FROM books WHERE id = 3`).Scan(&libraryID, &deleted); err != nil {
		t.Fatal(err)
	}
	if libraryID != 3 || deleted.Valid {
		t.Fatalf("kept book = library %d deleted %v", libraryID, deleted)
	}
	if got := countRows(t, d, `SELECT count(*) FROM libraries WHERE id = 2 AND deleted_at IS NOT NULL`); got != 1 {
		t.Fatal("the keep action restored the source library")
	}
	if got := countRows(t, d, `SELECT count(*) FROM active_books WHERE id = 3 AND library_id = 3`); got != 1 {
		t.Fatal("the kept book is not visible in its destination")
	}
}

// TestPendingLibraryChoicesBatch pins the single-query decision set: the books of
// a trashed library are named in request order, duplicates included, while a book
// whose library is live is left alone and an invalid book ID is still rejected.
func TestPendingLibraryChoicesBatch(t *testing.T) {
	s, d := fixture(t)
	ctx := context.Background()
	admin := catalog.Viewer{UserID: 1, IsAdmin: true}
	trashLibrary(t, d, 2, "Branch", 3, 600)
	liveLibBook := Ref{Type: "book", ID: "1"}
	trashedLibBook := Ref{Type: "book", ID: "3"}
	wordbook := Ref{Type: "wordbook", ID: "1"}
	err := s.Apply(ctx, admin, []Ref{liveLibBook, wordbook, trashedLibBook, trashedLibBook}, true)
	var required *LibraryChoiceRequiredError
	if !errors.As(err, &required) {
		t.Fatalf("mixed restore = %v", err)
	}
	if want := []Ref{trashedLibBook, trashedLibBook}; !slices.Equal(required.Items, want) {
		t.Fatalf("pending = %+v, want %+v", required.Items, want)
	}
	if err := s.Apply(ctx, admin, []Ref{liveLibBook}, true); err != nil {
		t.Fatalf("book of a live library is asked for a choice: %v", err)
	}
	if err := s.Apply(ctx, admin, []Ref{{Type: "book", ID: "03"}}, true); !errors.Is(err, catalog.ErrInvalid) {
		t.Fatalf("malformed book ID = %v", err)
	}
}

// TestLibraryPurgeClearsBookheapReferences pins the documented dependent rows:
// the purged library's import job goes with it by cascade, and every staged
// bookheap item survives because its import_job_id and target_library_id are set
// to NULL by ON DELETE SET NULL.
func TestLibraryPurgeClearsBookheapReferences(t *testing.T) {
	s, d := fixture(t)
	ctx := context.Background()
	admin := catalog.Viewer{UserID: 1, IsAdmin: true}
	trashLibrary(t, d, 2, "Branch", 3, nil)
	for _, statement := range []string{
		`UPDATE books SET library_id = 1 WHERE id = 3`,
		`INSERT INTO import_jobs(id,source,library_id,user_id,original_name,status,created_at) VALUES (1,'upload',2,1,'branch.epub','imported',1)`,
		`INSERT INTO bookheap_items(id,rel_path,file_name,size_bytes,mtime_ns,title,source,status,
			target_library_id,import_job_id,created_at,updated_at) VALUES
			(1,'staged/branch.epub','branch.epub',1,1,'Branch','upload','ready',2,1,1,1),
			(2,'staged/main.epub','main.epub',1,1,'Main','upload','ready',1,NULL,1,1)`,
	} {
		if _, err := d.Writer.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Apply(ctx, admin, []Ref{{Type: "library", ID: "2"}}, false); err != nil {
		t.Fatal(err)
	}
	if got := countRows(t, d, `SELECT count(*) FROM import_jobs WHERE id = 1`); got != 0 {
		t.Fatalf("import job of the purged library left %d rows", got)
	}
	if got := countRows(t, d, `SELECT count(*) FROM bookheap_items`); got != 2 {
		t.Fatalf("purge removed %d bookheap items", 2-got)
	}
	for _, tc := range []struct {
		id      int64
		target  sql.NullInt64
		job     sql.NullInt64
		comment string
	}{
		{1, sql.NullInt64{}, sql.NullInt64{}, "item aimed at the purged library"},
		{2, sql.NullInt64{Int64: 1, Valid: true}, sql.NullInt64{}, "item aimed at a live library"},
	} {
		var target, job sql.NullInt64
		if err := d.Reader.QueryRowContext(ctx,
			`SELECT target_library_id, import_job_id FROM bookheap_items WHERE id = ?`, tc.id).Scan(&target, &job); err != nil {
			t.Fatal(err)
		}
		if target != tc.target || job != tc.job {
			t.Fatalf("%s = target %v job %v, want %v %v", tc.comment, target, job, tc.target, tc.job)
		}
	}
}

// TestLibraryNameConflictNamesTrashOwner pins the create-path advice: a library in
// the trash keeps its name, so the conflict detail must not imply a live library
// owns it and must name the purge as the remedy.
func TestLibraryNameConflictNamesTrashOwner(t *testing.T) {
	_, d := fixture(t)
	ctx := context.Background()
	admin := catalog.Viewer{UserID: 1, IsAdmin: true}
	trashLibrary(t, d, 2, "Branch", 3, nil)
	store, err := blobstore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	libraries, err := catalog.NewService(d.Writer, d.Reader, store)
	if err != nil {
		t.Fatal(err)
	}
	_, err = libraries.CreateLibrary(ctx, admin, "Branch", "branch-copy")
	if !errors.Is(err, catalog.ErrConflict) {
		t.Fatalf("create over a trashed name = %v", err)
	}
	if !strings.Contains(err.Error(), "Trash") || !strings.Contains(err.Error(), "purged") {
		t.Fatalf("conflict detail = %q", err)
	}
}
