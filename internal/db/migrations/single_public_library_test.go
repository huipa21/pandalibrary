package migrations

import (
	"context"
	"testing"
)

func TestSinglePublicLibraryMerge(t *testing.T) {
	ctx := context.Background()
	databases, path := openTestDB(t)
	prior := newTestRunner(t, databases.Writer, path, embeddedPrefixFS(t, 42), DefaultOptions())
	if err := prior.Up(ctx); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`INSERT INTO users (id, username, password_hash, role, created_at, updated_at) VALUES
			(1, 'admin', 'x', 'admin', 1, 1), (2, 'reader', 'x', 'user', 1, 1)`,
		`INSERT INTO libraries (id, name, slug, kind, personal_owner_id, created_at, updated_at, deleted_at) VALUES
			(10, 'Old Main', 'old-main', 'public', NULL, 1, 1, NULL),
			(11, 'New Main', 'new-main', 'public', NULL, 2, 2, NULL),
			(12, 'Archived', 'archived', 'public', NULL, 3, 3, 9),
			(30, 'Private Shelf 2', 'personal-2', 'personal', 2, 4, 4, NULL)`,
		`INSERT INTO books (id, library_id, title, sort_title, created_at, updated_at) VALUES
			(1, 10, 'Old book', 'old book', 1, 1),
			(2, 11, 'New book', 'new book', 1, 1),
			(3, 12, 'Archived book', 'archived book', 1, 1),
			(4, 30, 'Private book', 'private book', 1, 1)`,
		`INSERT INTO import_jobs (id, source, library_id, original_name, status, created_at) VALUES
			(1, 'upload', 10, 'a.epub', 'failed', 1),
			(2, 'upload', 11, 'b.epub', 'failed', 1)`,
		`INSERT INTO bookheap_items (rel_path, file_name, size_bytes, mtime_ns, title, source, visibility, target_library_id, created_at, updated_at)
			VALUES ('a.epub', 'a.epub', 1, 1, 'A', 'scan', 'library', 10, 1, 1)`,
		`INSERT INTO library_access (library_id, user_id, granted_at, role) VALUES (10, 2, 1, 'reader'), (30, 2, 1, 'owner')`,
		`INSERT INTO server_settings (key, value, updated_at) VALUES ('default_library_id', '11', 1)`,
	} {
		if _, err := databases.Writer.ExecContext(ctx, statement); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	runner := newTestRunner(t, databases.Writer, path, embedded, DefaultOptions())
	if err := runner.Up(ctx); err != nil {
		t.Fatal(err)
	}

	var publicCount int
	if err := databases.Reader.QueryRowContext(ctx,
		`SELECT count(*) FROM libraries WHERE kind = 'public' AND deleted_at IS NULL`).Scan(&publicCount); err != nil || publicCount != 1 {
		t.Fatalf("public libraries = %d, %v", publicCount, err)
	}
	var survivor int64
	if err := databases.Reader.QueryRowContext(ctx,
		`SELECT id FROM libraries WHERE kind = 'public'`).Scan(&survivor); err != nil || survivor != 11 {
		t.Fatalf("survivor = %d, %v; want the configured default 11", survivor, err)
	}
	for bookID, want := range map[int64]int64{1: 11, 2: 11, 3: 11, 4: 30} {
		var libraryID int64
		if err := databases.Reader.QueryRowContext(ctx, `SELECT library_id FROM books WHERE id = ?`, bookID).Scan(&libraryID); err != nil || libraryID != want {
			t.Fatalf("book %d library = %d, %v; want %d", bookID, libraryID, err, want)
		}
	}
	var jobs int
	if err := databases.Reader.QueryRowContext(ctx,
		`SELECT count(*) FROM import_jobs WHERE library_id = 11`).Scan(&jobs); err != nil || jobs != 2 {
		t.Fatalf("merged import jobs = %d, %v", jobs, err)
	}
	// The legacy heap workflow is gone: its staged rows are purged on upgrade.
	var heapRows int
	if err := databases.Reader.QueryRowContext(ctx, `SELECT count(*) FROM bookheap_items`).Scan(&heapRows); err != nil || heapRows != 0 {
		t.Fatalf("legacy heap rows = %d, %v", heapRows, err)
	}
	var publicAccess int
	if err := databases.Reader.QueryRowContext(ctx,
		`SELECT count(*) FROM library_access WHERE library_id IN (SELECT id FROM libraries WHERE kind = 'public')`).Scan(&publicAccess); err != nil || publicAccess != 0 {
		t.Fatalf("public access rows = %d, %v", publicAccess, err)
	}
	var personalRole string
	if err := databases.Reader.QueryRowContext(ctx,
		`SELECT role FROM library_access WHERE library_id = 30 AND user_id = 2`).Scan(&personalRole); err != nil || personalRole != "owner" {
		t.Fatalf("personal role = %q, %v", personalRole, err)
	}
	var setting string
	if err := databases.Reader.QueryRowContext(ctx,
		`SELECT value FROM server_settings WHERE key = 'default_library_id'`).Scan(&setting); err != nil || setting != "11" {
		t.Fatalf("default setting = %q, %v", setting, err)
	}
	// The invariant is enforced by the schema from now on.
	if _, err := databases.Writer.ExecContext(ctx,
		`INSERT INTO libraries (name, slug, kind, created_at, updated_at) VALUES ('Second', 'second', 'public', 9, 9)`); err == nil {
		t.Fatal("a second public library was accepted")
	}
	if _, err := databases.Writer.ExecContext(ctx, `UPDATE libraries SET deleted_at = 9 WHERE id = 11`); err == nil {
		t.Fatal("the public library was trashed")
	}
	if _, err := databases.Writer.ExecContext(ctx, `DELETE FROM libraries WHERE id = 11`); err == nil {
		t.Fatal("the public library was deleted")
	}
}

func TestSinglePublicLibraryRestoresTrashedSurvivor(t *testing.T) {
	ctx := context.Background()
	databases, path := openTestDB(t)
	prior := newTestRunner(t, databases.Writer, path, embeddedPrefixFS(t, 42), DefaultOptions())
	if err := prior.Up(ctx); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`INSERT INTO libraries (id, name, slug, kind, created_at, updated_at, deleted_at) VALUES
			(20, 'Archived', 'archived', 'public', 1, 1, 5)`,
		`INSERT INTO books (id, library_id, title, sort_title, created_at, updated_at) VALUES (1, 20, 'Book', 'book', 1, 1)`,
	} {
		if _, err := databases.Writer.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := newTestRunner(t, databases.Writer, path, embedded, DefaultOptions()).Up(ctx); err != nil {
		t.Fatal(err)
	}
	var deleted any
	if err := databases.Reader.QueryRowContext(ctx, `SELECT deleted_at FROM libraries WHERE id = 20`).Scan(&deleted); err != nil || deleted != nil {
		t.Fatalf("survivor deleted_at = %v, %v", deleted, err)
	}
	var visible int
	if err := databases.Reader.QueryRowContext(ctx, `SELECT count(*) FROM active_books`).Scan(&visible); err != nil || visible != 1 {
		t.Fatalf("visible books = %d, %v", visible, err)
	}
}
