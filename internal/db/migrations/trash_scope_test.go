package migrations

import (
	"context"
	"strings"
	"testing"
)

func TestTrashScopeUpgradePreservesLiveData(t *testing.T) {
	ctx := context.Background()
	d, path := openTestDB(t)
	prior := newTestRunner(t, d.Writer, path, embeddedPrefixFS(t, 19), DefaultOptions())
	if err := prior.Up(ctx); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO users(id,username,password_hash,created_at,updated_at) VALUES (1,'reader','x',1,1)`,
		`INSERT INTO libraries(id,name,slug,created_at,updated_at) VALUES (1,'Main','main',1,1)`,
		`INSERT INTO books(id,library_id,title,sort_title,created_at,updated_at) VALUES (1,1,'Book','book',1,1)`,
		`INSERT INTO wordbooks(id,user_id,name,created_at,updated_at) VALUES (1,1,'Words','x','x')`,
		`INSERT INTO wordbook_entries(id,wordbook_id,kind,text,dictionary_entries,source,created_at,updated_at,deleted_at)
			VALUES (1,1,'word','live','[]','{}','x','x',NULL), (2,1,'word','deleted','[]','{}','x','x',1)`,
		`INSERT INTO bookmarks(id,user_id,book_id,locator,created_at,updated_at,deleted_at,rev,purged)
			VALUES ('00000000-0000-0000-0000-000000000001',1,1,'{}',1,1,1,1,0),
			('00000000-0000-0000-0000-000000000002',1,1,'{}',1,1,1,1,1)`,
	} {
		if _, err := d.Writer.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	runner := newTestRunner(t, d.Writer, path, embedded, DefaultOptions())
	if err := runner.Up(ctx); err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string]int{
		`SELECT count(*) FROM wordbook_entries WHERE text='live'`:                        1,
		`SELECT count(*) FROM wordbook_entries WHERE text='deleted'`:                     0,
		`SELECT count(*) FROM bookmarks WHERE id='00000000-0000-0000-0000-000000000001'`: 1,
		`SELECT count(*) FROM bookmarks WHERE id='00000000-0000-0000-0000-000000000002'`: 0,
	} {
		var got int
		if err := d.Reader.QueryRowContext(ctx, query).Scan(&got); err != nil || got != want {
			t.Fatalf("%s = %d, want %d: %v", query, got, want, err)
		}
	}
}

// TestLibraryTrashScopeHidesAndRestoresBooks pins the second condition the library
// trash migration added to active_books: a live book disappears with its trashed
// library and returns when the library is restored, while a book trashed on its own
// stays hidden whatever its library does.
func TestLibraryTrashScopeHidesAndRestoresBooks(t *testing.T) {
	ctx := context.Background()
	d, path := openTestDB(t)
	prior := newTestRunner(t, d.Writer, path, embeddedPrefixFS(t, 37), DefaultOptions())
	if err := prior.Up(ctx); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO users(id,username,password_hash,created_at,updated_at) VALUES (1,'reader','x',1,1)`,
		`INSERT INTO libraries(id,name,slug,created_at,updated_at) VALUES (1,'Main','main',1,1),(2,'Archive','archive',1,1)`,
		`INSERT INTO books(id,library_id,title,sort_title,created_at,updated_at,deleted_at) VALUES
			(1,1,'Live','live',1,1,NULL),
			(2,2,'Shelved','shelved',1,1,NULL),
			(3,2,'Shelved trashed','shelved-trashed',1,1,1),
			(4,1,'Live trashed','live-trashed',1,1,1)`,
	} {
		if _, err := d.Writer.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	// 00043 collapses public libraries, so pin the view contract at 42.
	if err := newTestRunner(t, d.Writer, path, embeddedPrefixFS(t, 42), DefaultOptions()).Up(ctx); err != nil {
		t.Fatal(err)
	}
	visible := func() string {
		t.Helper()
		rows, err := d.Reader.QueryContext(ctx, `SELECT CAST(id AS TEXT) FROM active_books ORDER BY id`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		ids := []string{}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				t.Fatal(err)
			}
			ids = append(ids, id)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return strings.Join(ids, ",")
	}
	for _, step := range []struct{ situation, statement, want string }{
		{"freshly upgraded", "", "1,2"},
		{"archive library trashed", `UPDATE libraries SET deleted_at = 1 WHERE id = 2`, "1"},
		{"archive library restored", `UPDATE libraries SET deleted_at = NULL WHERE id = 2`, "1,2"},
	} {
		if step.statement != "" {
			if _, err := d.Writer.ExecContext(ctx, step.statement); err != nil {
				t.Fatal(err)
			}
		}
		if got := visible(); got != step.want {
			t.Fatalf("%s: active_books = [%s], want [%s]", step.situation, got, step.want)
		}
	}
}

// TestWordbookEntryTrashColumnUpgrade keeps the entry trash column additive: an
// entry written before the migration survives and becomes live again.
func TestWordbookEntryTrashColumnUpgrade(t *testing.T) {
	ctx := context.Background()
	d, path := openTestDB(t)
	prior := newTestRunner(t, d.Writer, path, embeddedPrefixFS(t, 36), DefaultOptions())
	if err := prior.Up(ctx); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO users(id,username,password_hash,created_at,updated_at) VALUES (1,'reader','x',1,1)`,
		`INSERT INTO wordbooks(id,user_id,name,created_at,updated_at) VALUES (1,1,'Words','x','x')`,
		`INSERT INTO wordbook_entries(id,wordbook_id,kind,text,dictionary_entries,source,created_at,updated_at)
			VALUES (1,1,'word','live','[]','{}','x','x')`,
	} {
		if _, err := d.Writer.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	var columns int
	if err := d.Reader.QueryRowContext(ctx, `SELECT count(*) FROM pragma_table_info('wordbook_entries') WHERE name = 'deleted_at'`).Scan(&columns); err != nil || columns != 0 {
		t.Fatalf("pre-upgrade deleted_at columns = %d, %v", columns, err)
	}
	// 00043 collapses public libraries, so pin the view contract at 42.
	if err := newTestRunner(t, d.Writer, path, embeddedPrefixFS(t, 42), DefaultOptions()).Up(ctx); err != nil {
		t.Fatal(err)
	}
	var deleted *int64
	if err := d.Reader.QueryRowContext(ctx, `SELECT deleted_at FROM wordbook_entries WHERE id = 1`).Scan(&deleted); err != nil || deleted != nil {
		t.Fatalf("upgraded entry deleted_at = %v, %v", deleted, err)
	}
}
