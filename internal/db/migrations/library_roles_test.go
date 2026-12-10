package migrations

import (
	"context"
	"fmt"
	"testing"
)

func TestLibraryRolesAndPersonalShelfMigration(t *testing.T) {
	ctx := context.Background()
	databases, path := openTestDB(t)
	old := newTestRunner(t, databases.Writer, path, embeddedPrefixFS(t, 40), DefaultOptions())
	if err := old.Up(ctx); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`INSERT INTO users (id, username, password_hash, role, created_at, updated_at) VALUES
			(1, 'admin', 'x', 'admin', 1, 1), (2, 'reader', 'x', 'user', 1, 1)`,
		`INSERT INTO libraries (id, name, slug, created_at, updated_at) VALUES (10, 'Main', 'main', 1, 1)`,
		`INSERT INTO books (id, library_id, title, sort_title, visibility, owner_id, created_at, updated_at) VALUES
			(101, 10, 'Public Book', 'public-book', 'public', NULL, 1, 1),
			(102, 10, 'Owned Private', 'owned-private', 'private', 2, 1, 1),
			(103, 10, 'Orphan Private', 'orphan-private', 'private', NULL, 1, 1),
			(104, 10, 'Library Book', 'library-book', 'library', NULL, 1, 1)`,
		`INSERT INTO book_hidden (user_id, book_id, hidden_by, created_at) VALUES
			(2, 101, 1, 1), (2, 102, 1, 1), (2, 104, 1, 1)`,
		`INSERT INTO library_access (library_id, user_id, granted_at) VALUES (10, 2, 1)`,
		`INSERT INTO shelves (id, kind, owner_id, name, created_at, updated_at, mode) VALUES
			(5, 'private', 2, 'Custom', 1, 1, 'manual'),
			(6, 'shared', NULL, 'Shared', 1, 1, 'manual')`,
		`INSERT INTO shelf_books (shelf_id, book_id, position, added_at) VALUES (6, 101, 0, 1)`,
		`INSERT INTO bookheap_items (rel_path, file_name, size_bytes, mtime_ns, title, source, visibility, added_by, created_at, updated_at)
			VALUES ('a.epub', 'a.epub', 1, 1, 'A', 'scan', 'public', 2, 1, 1)`,
		`INSERT INTO sessions (token_hash, user_id, created_at, expires_at, last_seen_at)
			VALUES (zeroblob(32), 1, 1, 2, 1)`,
	} {
		if _, err := databases.Writer.ExecContext(ctx, statement); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}

	// 00043 drops public membership rows; keep this test on the role migration.
	runner := newTestRunner(t, databases.Writer, path, embeddedPrefixFS(t, 42), DefaultOptions())
	if err := runner.Up(ctx); err != nil {
		t.Fatal(err)
	}

	var role string
	if err := databases.Writer.QueryRowContext(ctx,
		`SELECT role FROM library_access WHERE library_id = 10 AND user_id = 2`).Scan(&role); err != nil || role != "reader" {
		t.Fatalf("existing access role = %q, %v, want reader", role, err)
	}
	if _, err := databases.Writer.ExecContext(ctx,
		`INSERT INTO library_access (library_id, user_id, granted_at) VALUES (10, 1, 1)`); err != nil {
		t.Fatalf("insert default-role grant: %v", err)
	}
	if err := databases.Writer.QueryRowContext(ctx,
		`SELECT role FROM library_access WHERE library_id = 10 AND user_id = 1`).Scan(&role); err != nil || role != "reader" {
		t.Fatalf("default access role = %q, %v, want reader", role, err)
	}

	personalLibrary := func(userID int64) int64 {
		t.Helper()
		var id, owner int64
		var kind, name, slug, ownerRole string
		if err := databases.Writer.QueryRowContext(ctx,
			`SELECT id, kind, personal_owner_id, name, slug FROM libraries WHERE personal_owner_id = ?`, userID).
			Scan(&id, &kind, &owner, &name, &slug); err != nil {
			t.Fatalf("personal library for user %d: %v", userID, err)
		}
		wantName := fmt.Sprintf("Private Shelf %d", userID)
		wantSlug := fmt.Sprintf("personal-%d", userID)
		if kind != "personal" || owner != userID || name != wantName || slug != wantSlug {
			t.Fatalf("personal library for user %d = (%q, %d, %q, %q)", userID, kind, owner, name, slug)
		}
		if err := databases.Writer.QueryRowContext(ctx,
			`SELECT role FROM library_access WHERE library_id = ? AND user_id = ?`, id, userID).Scan(&ownerRole); err != nil || ownerRole != "owner" {
			t.Fatalf("personal library %d owner role = %q, %v", id, ownerRole, err)
		}
		return id
	}
	adminLibrary := personalLibrary(1)
	readerLibrary := personalLibrary(2)
	if adminLibrary == readerLibrary {
		t.Fatal("users share a personal library")
	}

	var libraryID int64
	var visibility string
	if err := databases.Writer.QueryRowContext(ctx,
		`SELECT library_id, visibility FROM books WHERE id = 102`).Scan(&libraryID, &visibility); err != nil {
		t.Fatalf("owned private book: %v", err)
	}
	if libraryID != readerLibrary || visibility != "private" {
		t.Fatalf("owned private book = (library %d, %q), want (%d, private)", libraryID, visibility, readerLibrary)
	}
	var count int
	if err := databases.Writer.QueryRowContext(ctx,
		`SELECT count(*) FROM book_hidden WHERE user_id = 2 AND book_id = 102`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("personal hidden row count = %d, %v, want 1", count, err)
	}
	if err := databases.Writer.QueryRowContext(ctx,
		`SELECT count(*) FROM books WHERE id = 103`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("orphan private book count = %d, %v, want 0", count, err)
	}
	if err := databases.Writer.QueryRowContext(ctx,
		`SELECT count(*) FROM book_hidden WHERE book_id IN (101, 104)`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("public-library hidden rows = %d, %v, want 0", count, err)
	}
	var bookVisibility, heapVisibility string
	if err := databases.Writer.QueryRowContext(ctx,
		`SELECT visibility FROM books WHERE id = 101`).Scan(&bookVisibility); err != nil || bookVisibility != "library" {
		t.Fatalf("public book visibility = %q, %v, want library", bookVisibility, err)
	}
	if err := databases.Writer.QueryRowContext(ctx,
		`SELECT visibility FROM bookheap_items WHERE rel_path = 'a.epub'`).Scan(&heapVisibility); err != nil || heapVisibility != "library" {
		t.Fatalf("public heap visibility = %q, %v, want library", heapVisibility, err)
	}
	if err := databases.Writer.QueryRowContext(ctx,
		`SELECT count(*) FROM shelves WHERE kind = 'shared'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("shared shelves = %d, %v, want 0", count, err)
	}
	if err := databases.Writer.QueryRowContext(ctx,
		`SELECT count(*) FROM shelves WHERE id = 5`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("private shelf count = %d, %v, want 1", count, err)
	}

	var unlocked int64
	if err := databases.Writer.QueryRowContext(ctx,
		`SELECT private_shelf_unlocked FROM sessions WHERE user_id = 1`).Scan(&unlocked); err != nil || unlocked != 0 {
		t.Fatalf("seeded session unlock = %d, %v, want 0", unlocked, err)
	}
	if err := databases.Writer.QueryRowContext(ctx,
		`SELECT count(*) FROM sqlite_master WHERE type = 'index' AND name = 'bookheap_items_added_by'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("bookheap uploader index = %d, %v, want 1", count, err)
	}

	for _, statement := range []string{
		`INSERT INTO libraries (name, slug, kind, created_at, updated_at) VALUES ('Bad Personal', 'bad-personal', 'personal', 1, 1)`,
		`INSERT INTO libraries (name, slug, kind, personal_owner_id, created_at, updated_at) VALUES ('Bad Public', 'bad-public', 'public', 1, 1, 1)`,
	} {
		if _, err := databases.Writer.ExecContext(ctx, statement); err == nil {
			t.Fatalf("personal library trigger accepted: %s", statement)
		}
	}
	if _, err := databases.Writer.ExecContext(ctx,
		`UPDATE libraries SET personal_owner_id = NULL WHERE id = ?`, readerLibrary); err == nil {
		t.Fatal("personal library trigger accepted a cleared owner")
	}

	if err := runner.DownTo(ctx, 40); err != nil {
		t.Fatal(err)
	}
	var columns int
	if err := databases.Writer.QueryRowContext(ctx,
		`SELECT count(*) FROM pragma_table_info('libraries') WHERE name IN ('kind', 'personal_owner_id')`).Scan(&columns); err != nil || columns != 0 {
		t.Fatalf("libraries columns after down = %d, %v, want 0", columns, err)
	}
	if err := databases.Writer.QueryRowContext(ctx,
		`SELECT count(*) FROM pragma_table_info('sessions') WHERE name = 'private_shelf_unlocked'`).Scan(&columns); err != nil || columns != 0 {
		t.Fatalf("sessions column after down = %d, %v, want 0", columns, err)
	}
}
