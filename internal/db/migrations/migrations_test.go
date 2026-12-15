package migrations

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"

	"pandalibrary/internal/db"
)

func TestMigrationsSum(t *testing.T) {
	_, currentFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve test file path")
	}
	files := os.DirFS(filepath.Dir(currentFile))
	if err := verifySum(files); err != nil {
		t.Fatal(err)
	}
	if err := validateMigrationVersions(files, GoMigrations); err != nil {
		t.Fatal(err)
	}
}

func TestMigrationSumAndVersionValidation(t *testing.T) {
	initial, err := fs.ReadFile(embedded, "00001_init.sql")
	if err != nil {
		t.Fatal(err)
	}
	changed := append(append([]byte(nil), initial...), []byte("\n-- modified\n")...)
	badSum := fmt.Sprintf("%x  00001_init.sql\n", sha256.Sum256(initial))
	if err := verifySum(fstest.MapFS{
		"00001_init.sql": {Data: changed},
		"migrations.sum": {Data: []byte(badSum)},
	}); err == nil {
		t.Fatal("verifySum() accepted a modified migration")
	}
	gappedFiles := fstest.MapFS{
		"00001_one.sql":   {Data: []byte("-- +goose Up\nSELECT 1;\n-- +goose Down\nSELECT 1;\n")},
		"00003_three.sql": {Data: []byte("-- +goose Up\nSELECT 1;\n-- +goose Down\nSELECT 1;\n")},
	}
	if err := validateMigrationVersions(gappedFiles, nil); err == nil {
		t.Fatal("validateMigrationVersions() accepted a version gap")
	}
}

func TestMigrationCreationAndSumGeneration(t *testing.T) {
	dir := t.TempDir()
	initial := []byte("-- +goose Up\nSELECT 1;\n-- +goose Down\nSELECT 1;\n")
	if err := os.WriteFile(filepath.Join(dir, "00001_initial.sql"), initial, 0o644); err != nil {
		t.Fatal(err)
	}
	path, err := CreateSQLMigration(dir, "add_example")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(path) != "00002_add_example.sql" {
		t.Fatalf("created migration = %q, want 00002_add_example.sql", filepath.Base(path))
	}
	if err := GenerateSum(dir); err != nil {
		t.Fatal(err)
	}
	if err := verifySum(os.DirFS(dir)); err != nil {
		t.Fatal(err)
	}
	if err := validateMigrationVersions(os.DirFS(dir), nil); err != nil {
		t.Fatal(err)
	}
}

// TestCreateSQLMigrationRejectsUnsafeNames pins the name whitelist that keeps a
// developer-supplied CLI name from escaping the migrations directory. The guard
// runs before any filesystem access, so the empty directory must stay empty.
func TestCreateSQLMigrationRejectsUnsafeNames(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{
		"", ".", "..", "../escape", "../../escape", "a/b", `a\b`, "/absolute",
		"Mixed_Case", "trailing_", "_leading", "double__underscore", "has space",
		"dot.name", "add_example.sql", "-dash",
	} {
		if _, err := CreateSQLMigration(dir, name); err == nil {
			t.Fatalf("CreateSQLMigration(%q) accepted an unsafe name", name)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("rejected names left files behind: %v", entries)
	}
	// The parent is this test's own TempDir root; nothing may be written above dir.
	parentEntries, err := os.ReadDir(filepath.Dir(dir))
	if err != nil {
		t.Fatal(err)
	}
	if len(parentEntries) != 1 || parentEntries[0].Name() != filepath.Base(dir) {
		t.Fatalf("migration escaped %q: %v", dir, parentEntries)
	}
}

func TestUpFromEmpty(t *testing.T) {
	ctx := context.Background()
	databases, databasePath := openTestDB(t)
	runner := newTestRunner(t, databases.Writer, databasePath, embedded, DefaultOptions())
	if err := runner.Run(ctx); err != nil {
		t.Fatal(err)
	}
	current, latest, err := runner.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if current != embeddedLatest || latest != embeddedLatest {
		t.Fatalf("versions = (%d, %d), want (%d, %d)", current, latest, embeddedLatest, embeddedLatest)
	}
	var value int64
	if err := databases.Writer.QueryRowContext(ctx, "SELECT value FROM sync_counter WHERE id = 1").Scan(&value); err != nil {
		t.Fatal(err)
	}
	if value != 0 {
		t.Fatalf("initial sync revision = %d, want 0", value)
	}
}

func TestUpDownUp(t *testing.T) {
	ctx := context.Background()
	databases, databasePath := openTestDB(t)
	runner := newTestRunner(t, databases.Writer, databasePath, embedded, DefaultOptions())
	if err := runner.Up(ctx); err != nil {
		t.Fatal(err)
	}
	if err := runner.DownTo(ctx, 0); err != nil {
		t.Fatal(err)
	}
	current, _, err := runner.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if current != 0 {
		t.Fatalf("version after DownTo(0) = %d, want 0", current)
	}
	if err := runner.Up(ctx); err != nil {
		t.Fatal(err)
	}
	current, _, err = runner.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if current != embeddedLatest {
		t.Fatalf("version after re-up = %d, want %d", current, embeddedLatest)
	}
}

func TestUpgradeCreatesBackup(t *testing.T) {
	ctx := context.Background()
	databases, databasePath := openTestDB(t)
	initialRunner := newTestRunner(t, databases.Writer, databasePath, embedded, DefaultOptions())
	if err := initialRunner.Up(ctx); err != nil {
		t.Fatal(err)
	}
	fakeFiles := migrationFS(t, "CREATE TABLE fake_migration (id INTEGER PRIMARY KEY);", "DROP TABLE fake_migration;")
	options := DefaultOptions()
	runner := newTestRunner(t, databases.Writer, databasePath, fakeFiles, options)
	if err := runner.Run(ctx); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := databases.Writer.QueryRowContext(ctx,
		"SELECT count(*) FROM sqlite_master WHERE type='table' AND name='fake_migration'",
	).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatal("fake migration was not applied")
	}
	backups, err := filepath.Glob(filepath.Join(filepath.Dir(databasePath), "backups", fmt.Sprintf("pre-migrate-v%d-v%d-*.db", embeddedLatest, embeddedLatest+1)))
	if err != nil {
		t.Fatal(err)
	}
	if len(backups) != 1 {
		t.Fatalf("backup files = %v, want one pre-migration backup", backups)
	}
	backupDB, err := sql.Open("sqlite", backups[0])
	if err != nil {
		t.Fatal(err)
	}
	defer backupDB.Close()
	var backupVersion int64
	if err := backupDB.QueryRowContext(ctx,
		"SELECT max(version_id) FROM goose_db_version WHERE is_applied = 1",
	).Scan(&backupVersion); err != nil {
		t.Fatal(err)
	}
	if backupVersion != embeddedLatest {
		t.Fatalf("backup version = %d, want pre-upgrade version %d", backupVersion, embeddedLatest)
	}
}

func TestUpgradeFailureReportsBackupPath(t *testing.T) {
	ctx := context.Background()
	databases, databasePath := openTestDB(t)
	initialRunner := newTestRunner(t, databases.Writer, databasePath, embedded, DefaultOptions())
	if err := initialRunner.Up(ctx); err != nil {
		t.Fatal(err)
	}
	options := DefaultOptions()
	options.BackupDir = filepath.Join(t.TempDir(), "backups")
	runner := newTestRunner(t, databases.Writer, databasePath,
		migrationFS(t, "INSERT INTO missing_table (id) VALUES (1);", "SELECT 1;"),
		options)
	err := runner.Up(ctx)
	if err == nil || !strings.Contains(err.Error(), options.BackupDir) {
		t.Fatalf("Up() error = %v, want backup path %q", err, options.BackupDir)
	}
}

func TestRefuseNewerDB(t *testing.T) {
	ctx := context.Background()
	databases, databasePath := openTestDB(t)
	runner := newTestRunner(t, databases.Writer, databasePath, embedded, DefaultOptions())
	if err := runner.Up(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := databases.Writer.ExecContext(ctx,
		"INSERT INTO goose_db_version (version_id, is_applied, tstamp) VALUES (99, 1, CURRENT_TIMESTAMP)",
	); err != nil {
		t.Fatal(err)
	}
	err := runner.Run(ctx)
	if err == nil || !strings.Contains(err.Error(), "newer than this binary") {
		t.Fatalf("Run() error = %v, want newer-database error", err)
	}
}

func TestAutoMigrationDisabled(t *testing.T) {
	ctx := context.Background()
	databases, databasePath := openTestDB(t)
	initialRunner := newTestRunner(t, databases.Writer, databasePath, embedded, DefaultOptions())
	if err := initialRunner.Up(ctx); err != nil {
		t.Fatal(err)
	}
	options := DefaultOptions()
	options.AutoMigrate = false
	runner := newTestRunner(t, databases.Writer, databasePath,
		migrationFS(t, "CREATE TABLE fake_migration (id INTEGER PRIMARY KEY);", "DROP TABLE fake_migration;"),
		options)
	err := runner.Run(ctx)
	if err == nil || !strings.Contains(err.Error(), "run 'pandalibrary migrate up'") {
		t.Fatalf("Run() error = %v, want manual-up instruction", err)
	}
	current, _, err := runner.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if current != embeddedLatest {
		t.Fatalf("database version = %d, want %d when auto-migrate is disabled", current, embeddedLatest)
	}
}

func TestBackupDisabled(t *testing.T) {
	ctx := context.Background()
	databases, databasePath := openTestDB(t)
	initialRunner := newTestRunner(t, databases.Writer, databasePath, embedded, DefaultOptions())
	if err := initialRunner.Up(ctx); err != nil {
		t.Fatal(err)
	}
	options := DefaultOptions()
	options.Backup = false
	runner := newTestRunner(t, databases.Writer, databasePath,
		migrationFS(t, "CREATE TABLE fake_migration (id INTEGER PRIMARY KEY);", "DROP TABLE fake_migration;"),
		options)
	if err := runner.Up(ctx); err != nil {
		t.Fatal(err)
	}
	backups, err := filepath.Glob(filepath.Join(filepath.Dir(databasePath), "backups", "*.db"))
	if err != nil {
		t.Fatal(err)
	}
	if len(backups) != 0 {
		t.Fatalf("backup files = %v, want none", backups)
	}
}

func TestMigrationActionRetainsFlagOnFailure(t *testing.T) {
	ctx := context.Background()
	databases, databasePath := openTestDB(t)
	runner := newTestRunner(t, databases.Writer, databasePath, embedded, DefaultOptions())
	if err := runner.Up(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := databases.Writer.ExecContext(ctx,
		"INSERT INTO server_settings (key, value, updated_at) VALUES ('migrate.pending.test', 'true', 1)",
	); err != nil {
		t.Fatal(err)
	}
	options := DefaultOptions()
	options.Actions = []PostMigrationAction{{
		Key: "migrate.pending.test",
		Run: func(context.Context, *sql.Tx) error { return fmt.Errorf("simulated failure") },
	}}
	runner = newTestRunner(t, databases.Writer, databasePath, embedded, options)
	if err := runner.Run(ctx); err == nil {
		t.Fatal("Run() unexpectedly succeeded")
	}
	var count int
	if err := databases.Writer.QueryRowContext(ctx,
		"SELECT count(*) FROM server_settings WHERE key = 'migrate.pending.test'",
	).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("pending flag count = %d, want 1", count)
	}
}

func TestMigrationActionClearsFlagAfterSuccess(t *testing.T) {
	ctx := context.Background()
	databases, databasePath := openTestDB(t)
	runner := newTestRunner(t, databases.Writer, databasePath, embedded, DefaultOptions())
	if err := runner.Up(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := databases.Writer.ExecContext(ctx,
		"INSERT INTO server_settings (key, value, updated_at) VALUES ('migrate.pending.test', 'true', 1)",
	); err != nil {
		t.Fatal(err)
	}
	options := DefaultOptions()
	var actionRan bool
	options.Actions = []PostMigrationAction{{
		Key: "migrate.pending.test",
		Run: func(context.Context, *sql.Tx) error {
			actionRan = true
			return nil
		},
	}}
	runner = newTestRunner(t, databases.Writer, databasePath, embedded, options)
	if err := runner.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if !actionRan {
		t.Fatal("registered post-migration action did not run")
	}
	var count int
	if err := databases.Writer.QueryRowContext(ctx,
		"SELECT count(*) FROM server_settings WHERE key = 'migrate.pending.test'",
	).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("pending flag count = %d, want 0 after successful action", count)
	}
}

func TestDefaultOptionsReadMigrationEnvironment(t *testing.T) {
	t.Setenv("PANDA_AUTO_MIGRATE", "false")
	t.Setenv("PANDA_MIGRATE_BACKUP", "false")
	databases, databasePath := openTestDB(t)
	runner, err := NewRunner(databases.Writer, databasePath, embedded, DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	if runner.options.AutoMigrate {
		t.Fatal("PANDA_AUTO_MIGRATE=false was ignored")
	}
	if runner.options.Backup {
		t.Fatal("PANDA_MIGRATE_BACKUP=false was ignored")
	}
}

func TestStaticCollectionsMigration(t *testing.T) {
	ctx := context.Background()
	databases, databasePath := openTestDB(t)
	options := DefaultOptions()
	options.Backup = false

	before := newTestRunner(t, databases.Writer, databasePath, embeddedPrefixFS(t, 4), options)
	if err := before.Up(ctx); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`INSERT INTO users (id, username, password_hash, created_at, updated_at) VALUES (1, 'owner', 'x', 1, 1)`,
		`INSERT INTO libraries (id, name, slug, created_at, updated_at) VALUES (1, 'Public', 'public', 1, 1)`,
		`INSERT INTO books (id, library_id, title, sort_title, created_at, updated_at) VALUES (1, 1, 'Alpha', 'alpha', 1, 1)`,
		`INSERT INTO shelves (id, kind, owner_id, name, created_by, created_at, updated_at, mode, rules, rule_groups)
			VALUES (1, 'private', 1, 'Manual', 1, 1, 1, 'manual', NULL, '[]')`,
		`INSERT INTO shelf_books (shelf_id, book_id, position, added_by, added_at) VALUES (1, 1, 5, 1, 1)`,
		`INSERT INTO shelves (id, kind, owner_id, name, created_by, created_at, updated_at, mode, rules, rule_groups)
			VALUES (2, 'private', 1, 'Automatic', 1, 1, 1, 'automatic',
				'{"match":"all","conditions":[{"field":"title","op":"contains","value":"Alpha"}]}',
				'[{"id":"g1","name":"Alpha","rules":{"match":"all","conditions":[{"field":"title","op":"contains","value":"Alpha"}]}}]')`,
	} {
		if _, err := databases.Writer.ExecContext(ctx, statement); err != nil {
			t.Fatalf("seed %q: %v", statement, err)
		}
	}

	upgrade := newTestRunner(t, databases.Writer, databasePath, embedded, options)
	if err := upgrade.Up(ctx); err != nil {
		t.Fatal(err)
	}
	var removedColumns int
	if err := databases.Writer.QueryRowContext(ctx,
		`SELECT count(*) FROM pragma_table_info('shelves') WHERE name IN ('mode', 'rules', 'rule_groups')`,
	).Scan(&removedColumns); err != nil {
		t.Fatal(err)
	}
	if removedColumns != 0 {
		t.Fatalf("rule columns still present after migration: %d", removedColumns)
	}
	var members, automaticMembers int
	if err := databases.Writer.QueryRowContext(ctx, `SELECT count(*) FROM shelf_books`).Scan(&members); err != nil {
		t.Fatal(err)
	}
	if err := databases.Writer.QueryRowContext(ctx,
		`SELECT count(*) FROM shelf_books WHERE shelf_id = 2`,
	).Scan(&automaticMembers); err != nil {
		t.Fatal(err)
	}
	if members != 2 || automaticMembers != 1 {
		t.Fatalf("shelf_books = %d total, %d snapshotted; want 2 total, 1 snapshotted", members, automaticMembers)
	}

	if err := upgrade.DownTo(ctx, 4); err != nil {
		t.Fatal(err)
	}
	var restoredColumns int
	if err := databases.Writer.QueryRowContext(ctx,
		`SELECT count(*) FROM pragma_table_info('shelves') WHERE name IN ('mode', 'rules', 'rule_groups')`,
	).Scan(&restoredColumns); err != nil {
		t.Fatal(err)
	}
	if restoredColumns != 3 {
		t.Fatalf("rule columns after down = %d, want 3", restoredColumns)
	}
	if err := databases.Writer.QueryRowContext(ctx, `SELECT count(*) FROM shelf_books`).Scan(&members); err != nil {
		t.Fatal(err)
	}
	if members != 2 {
		t.Fatalf("shelf_books after down = %d, want 2", members)
	}
}

func TestPurgeDashboardLayoutMigration(t *testing.T) {
	ctx := context.Background()
	databases, databasePath := openTestDB(t)
	options := DefaultOptions()
	options.Backup = false

	before := newTestRunner(t, databases.Writer, databasePath, embeddedPrefixFS(t, 5), options)
	if err := before.Up(ctx); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`INSERT INTO users (id, username, password_hash, created_at, updated_at) VALUES (1, 'reader', 'x', 1, 1)`,
		`INSERT INTO user_settings (user_id, key, value, updated_at, rev)
			VALUES (1, 'dashboard.layout.v1', '{"version":1,"sections":[]}', 1, 1)`,
		`INSERT INTO user_settings (user_id, key, value, updated_at, rev)
			VALUES (1, 'reader.pdf', '{"zoom":1}', 2, 2)`,
	} {
		if _, err := databases.Writer.ExecContext(ctx, statement); err != nil {
			t.Fatalf("seed %q: %v", statement, err)
		}
	}

	upgrade := newTestRunner(t, databases.Writer, databasePath, embedded, options)
	if err := upgrade.Up(ctx); err != nil {
		t.Fatal(err)
	}
	var dashboardRows, otherRows int
	if err := databases.Writer.QueryRowContext(ctx,
		`SELECT count(*) FROM user_settings WHERE key = 'dashboard.layout.v1'`,
	).Scan(&dashboardRows); err != nil {
		t.Fatal(err)
	}
	if err := databases.Writer.QueryRowContext(ctx,
		`SELECT count(*) FROM user_settings WHERE key = 'reader.pdf'`,
	).Scan(&otherRows); err != nil {
		t.Fatal(err)
	}
	if dashboardRows != 0 || otherRows != 1 {
		t.Fatalf("user_settings = %d dashboard rows, %d other rows; want 0 and 1", dashboardRows, otherRows)
	}
}

// TestMessageEventsMigration covers the messages rebuild in 00008: a database
// created before 00001 widened the CHECK constraints must accept the new events
// and entity kinds without losing existing messages or their recipients, and a
// rollback must restore the narrow constraints.
func TestMessageEventsMigration(t *testing.T) {
	ctx := context.Background()
	databases, databasePath := openTestDB(t)
	options := DefaultOptions()
	options.Backup = false

	before := newTestRunner(t, databases.Writer, databasePath, embeddedPrefixFS(t, 7), options)
	if err := before.Up(ctx); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`INSERT INTO users (id, username, password_hash, created_at, updated_at) VALUES (1, 'owner', 'x', 1, 1)`,
		`INSERT INTO users (id, username, password_hash, created_at, updated_at) VALUES (2, 'reader', 'x', 1, 1)`,
		`INSERT INTO messages (id, kind, event, title, body, entity_kind, entity_id, created_at)
			VALUES (1, 'system', 'submission_pending', 'Pending', 'body', 'submission', 5, 1)`,
		`INSERT INTO message_recipients (message_id, user_id, read_at) VALUES (1, 1, 10)`,
		`INSERT INTO message_recipients (message_id, user_id, read_at) VALUES (1, 2, NULL)`,
	} {
		if _, err := databases.Writer.ExecContext(ctx, statement); err != nil {
			t.Fatalf("seed %q: %v", statement, err)
		}
	}

	upgrade := newTestRunner(t, databases.Writer, databasePath, embedded, options)
	if err := upgrade.Up(ctx); err != nil {
		t.Fatal(err)
	}
	var title string
	if err := databases.Writer.QueryRowContext(ctx,
		`SELECT title FROM messages WHERE id = 1`,
	).Scan(&title); err != nil {
		t.Fatalf("message row lost during rebuild: %v", err)
	}
	if title != "Pending" {
		t.Fatalf("message title = %q, want %q", title, "Pending")
	}
	var recipients int
	var readAt sql.NullInt64
	if err := databases.Writer.QueryRowContext(ctx,
		`SELECT count(*) FROM message_recipients WHERE message_id = 1`,
	).Scan(&recipients); err != nil {
		t.Fatal(err)
	}
	if err := databases.Writer.QueryRowContext(ctx,
		`SELECT read_at FROM message_recipients WHERE message_id = 1 AND user_id = 1`,
	).Scan(&readAt); err != nil {
		t.Fatal(err)
	}
	if recipients != 2 || !readAt.Valid || readAt.Int64 != 10 {
		t.Fatalf("recipients after up = %d, read_at = %v; want 2 rows keeping read_at 10", recipients, readAt)
	}
	assertNoForeignKeyViolations(t, ctx, databases.Writer)
	if _, err := databases.Writer.ExecContext(ctx,
		`INSERT INTO messages (id, kind, event, title, body, entity_kind, entity_id, created_at)
			VALUES (2, 'system', 'import_failed', 'Import Failed', '', 'import', 7, 2)`,
	); err != nil {
		t.Fatalf("insert widened event after up: %v", err)
	}
	if _, err := databases.Writer.ExecContext(ctx,
		`INSERT INTO message_recipients (message_id, user_id, read_at) VALUES (2, 1, NULL)`,
	); err != nil {
		t.Fatal(err)
	}

	if err := upgrade.DownTo(ctx, 7); err != nil {
		t.Fatal(err)
	}
	var messages, recipientsAfterDown int
	if err := databases.Writer.QueryRowContext(ctx, `SELECT count(*) FROM messages`).Scan(&messages); err != nil {
		t.Fatal(err)
	}
	if err := databases.Writer.QueryRowContext(ctx,
		`SELECT count(*) FROM message_recipients`,
	).Scan(&recipientsAfterDown); err != nil {
		t.Fatal(err)
	}
	if messages != 1 || recipientsAfterDown != 2 {
		t.Fatalf("after down = %d messages, %d recipients; want 1 and 2", messages, recipientsAfterDown)
	}
	assertNoForeignKeyViolations(t, ctx, databases.Writer)
	if _, err := databases.Writer.ExecContext(ctx,
		`INSERT INTO messages (id, kind, event, title, created_at) VALUES (3, 'system', 'import_failed', 'x', 3)`,
	); err == nil {
		t.Fatal("down migration left the widened event CHECK in place")
	}
}

// TestOriginalTitleMigration covers 00012: the column, both view definitions and
// the widened book_field_sources CHECK arrive together, existing provenance
// survives the rebuild, and a rollback restores the narrower CHECK and views.
func TestOriginalTitleMigration(t *testing.T) {
	ctx := context.Background()
	databases, databasePath := openTestDB(t)
	options := DefaultOptions()
	options.Backup = false

	before := newTestRunner(t, databases.Writer, databasePath, embeddedPrefixFS(t, 11), options)
	if err := before.Up(ctx); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`INSERT INTO users (id, username, password_hash, created_at, updated_at) VALUES (1, 'owner', 'x', 1, 1)`,
		`INSERT INTO libraries (id, name, slug, created_at, updated_at) VALUES (1, 'Public', 'public', 1, 1)`,
		`INSERT INTO books (id, library_id, title, sort_title, subtitle, created_at, updated_at)
			VALUES (1, 1, 'Alpha', 'alpha', 'A subtitle', 1, 1)`,
		`INSERT INTO book_field_sources (book_id, field, source, source_ref, chosen_by, chosen_at)
			VALUES (1, 'subtitle', 'manual', NULL, 1, 1)`,
	} {
		if _, err := databases.Writer.ExecContext(ctx, statement); err != nil {
			t.Fatalf("seed %q: %v", statement, err)
		}
	}

	upgrade := newTestRunner(t, databases.Writer, databasePath, embedded, options)
	if err := upgrade.Up(ctx); err != nil {
		t.Fatal(err)
	}
	for _, check := range []struct {
		query string
		want  int
	}{
		{`SELECT count(*) FROM pragma_table_info('books') WHERE name = 'original_title'`, 1},
		{`SELECT count(*) FROM pragma_table_info('active_books') WHERE name = 'original_title'`, 1},
		{`SELECT count(*) FROM pragma_table_info('readable_books') WHERE name = 'original_title'`, 1},
		{`SELECT count(*) FROM active_books WHERE id = 1`, 1},
	} {
		var got int
		if err := databases.Writer.QueryRowContext(ctx, check.query).Scan(&got); err != nil {
			t.Fatalf("%s: %v", check.query, err)
		}
		if got != check.want {
			t.Fatalf("%s = %d, want %d", check.query, got, check.want)
		}
	}
	var kept string
	if err := databases.Writer.QueryRowContext(ctx,
		`SELECT source FROM book_field_sources WHERE book_id = 1 AND field = 'subtitle'`,
	).Scan(&kept); err != nil {
		t.Fatalf("existing field source lost during rebuild: %v", err)
	}
	if kept != "manual" {
		t.Fatalf("subtitle source after rebuild = %q, want %q", kept, "manual")
	}
	if _, err := databases.Writer.ExecContext(ctx,
		`INSERT INTO book_field_sources (book_id, field, source, source_ref, chosen_by, chosen_at)
			VALUES (1, 'original_title', 'douban', '1234567', 1, 2)`,
	); err != nil {
		t.Fatalf("insert original_title source after up: %v", err)
	}
	assertNoForeignKeyViolations(t, ctx, databases.Writer)

	if err := upgrade.DownTo(ctx, 11); err != nil {
		t.Fatal(err)
	}
	var remaining int
	if err := databases.Writer.QueryRowContext(ctx,
		`SELECT count(*) FROM pragma_table_info('books') WHERE name = 'original_title'`,
	).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Fatal("down migration left books.original_title in place")
	}
	for _, query := range []string{
		`SELECT count(*) FROM pragma_table_info('active_books') WHERE name = 'original_title'`,
		`SELECT count(*) FROM pragma_table_info('readable_books') WHERE name = 'original_title'`,
	} {
		if err := databases.Writer.QueryRowContext(ctx, query).Scan(&remaining); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		if remaining != 0 {
			t.Fatalf("%s = %d, want 0 after down", query, remaining)
		}
	}
	var sources int
	if err := databases.Writer.QueryRowContext(ctx, `SELECT count(*) FROM book_field_sources`).Scan(&sources); err != nil {
		t.Fatal(err)
	}
	if sources != 1 {
		t.Fatalf("book_field_sources after down = %d rows, want only the subtitle row", sources)
	}
	assertNoForeignKeyViolations(t, ctx, databases.Writer)
	if _, err := databases.Writer.ExecContext(ctx,
		`INSERT INTO book_field_sources (book_id, field, source, source_ref, chosen_by, chosen_at)
			VALUES (1, 'original_title', 'manual', NULL, 1, 3)`,
	); err == nil {
		t.Fatal("down migration left the widened field CHECK in place")
	}
}

func assertNoForeignKeyViolations(t *testing.T, ctx context.Context, writer *sql.DB) {
	t.Helper()
	rows, err := writer.QueryContext(ctx, `PRAGMA foreign_key_check`)
	if err != nil {
		t.Fatal(err)
	}
	if rows.Next() {
		var table, parent string
		var rowID sql.NullInt64
		var constraint int
		if err := rows.Scan(&table, &rowID, &parent, &constraint); err != nil {
			_ = rows.Close()
			t.Fatal(err)
		}
		_ = rows.Close()
		t.Fatalf("foreign key violation in table %q row %v referencing %q (constraint %d)", table, rowID, parent, constraint)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		t.Fatal(err)
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
}

func openTestDB(t *testing.T) (*db.DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "library.db")
	databases, err := db.Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := databases.Close(); err != nil {
			t.Errorf("close test database: %v", err)
		}
	})
	return databases, path
}

func newTestRunner(t *testing.T, writer *sql.DB, path string, files fs.FS, options Options) *Runner {
	t.Helper()
	options.ReadEnvironment = false
	runner, err := NewRunner(writer, path, files, options)
	if err != nil {
		t.Fatal(err)
	}
	return runner
}

const embeddedLatest = 13

// embeddedPrefixFS returns the embedded migrations up to and including version max, with a matching sum.
func embeddedPrefixFS(t *testing.T, max int) fstest.MapFS {
	t.Helper()
	entries, err := fs.ReadDir(embedded, ".")
	if err != nil {
		t.Fatal(err)
	}
	files := fstest.MapFS{}
	var sum strings.Builder
	for _, entry := range entries {
		match := migrationFilePattern.FindStringSubmatch(entry.Name())
		if match == nil {
			continue
		}
		var version int
		if _, err := fmt.Sscanf(match[1], "%d", &version); err != nil {
			t.Fatal(err)
		}
		if version > max {
			continue
		}
		data, err := fs.ReadFile(embedded, entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		files[entry.Name()] = &fstest.MapFile{Data: data}
		fmt.Fprintf(&sum, "%x  %s\n", sha256.Sum256(data), entry.Name())
	}
	files["migrations.sum"] = &fstest.MapFile{Data: []byte(sum.String())}
	return files
}

func migrationFS(t *testing.T, up, down string) fs.FS {
	t.Helper()
	files := embeddedPrefixFS(t, embeddedLatest)
	name := fmt.Sprintf("%05d_fake.sql", embeddedLatest+1)
	fake := []byte(fmt.Sprintf("-- +goose Up\n\n%s\n\n-- +goose Down\n\n%s\n", up, down))
	files[name] = &fstest.MapFile{Data: fake}
	sum := string(files["migrations.sum"].Data) + fmt.Sprintf("%x  %s\n", sha256.Sum256(fake), name)
	files["migrations.sum"] = &fstest.MapFile{Data: []byte(sum)}
	return files
}
