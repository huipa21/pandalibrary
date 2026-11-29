package migrations

import (
	"context"
	"database/sql"
	"testing"
)

func TestDictionaryProvidersMigration(t *testing.T) {
	ctx := context.Background()
	databases, path := openTestDB(t)
	previous := newTestRunner(t, databases.Writer, path, embeddedPrefixFS(t, 24), DefaultOptions())
	if err := previous.Up(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := databases.Writer.ExecContext(ctx,
		`UPDATE dictionary_settings SET base_url = 'https://dict.example/api', api_key = 'secret', updated_at = 42 WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	beforeRemoval := newTestRunner(t, databases.Writer, path, embeddedPrefixFS(t, 32), DefaultOptions())
	if err := beforeRemoval.Up(ctx); err != nil {
		t.Fatal(err)
	}
	var base, key string
	var enabled, verified, updatedAt int64
	if err := databases.Writer.QueryRowContext(ctx,
		`SELECT base_url, api_key, enabled, verified, updated_at FROM dictionary_providers WHERE kind = 'custom'`,
	).Scan(&base, &key, &enabled, &verified, &updatedAt); err != nil || base != "https://dict.example/api" || key != "secret" || enabled != 1 || verified != 1 || updatedAt != 42 {
		t.Fatalf("custom provider = %q %q %d %d %d %v", base, key, enabled, verified, updatedAt, err)
	}
	runner := newTestRunner(t, databases.Writer, path, embedded, DefaultOptions())
	if err := runner.Up(ctx); err != nil {
		t.Fatal(err)
	}
	var custom int
	if err := databases.Writer.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM dictionary_providers WHERE kind = 'custom'`,
	).Scan(&custom); err != nil || custom != 0 {
		t.Fatalf("custom providers after migration = %d, %v", custom, err)
	}
	var presets int
	if err := databases.Writer.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM dictionary_providers WHERE kind IN ('mw-collegiate', 'mw-thesaurus') AND enabled = 0 AND verified = 0 AND api_key IS NULL AND base_url IS NULL`,
	).Scan(&presets); err != nil || presets != 2 {
		t.Fatalf("disabled presets = %d %v", presets, err)
	}
	if _, err := databases.Writer.ExecContext(ctx,
		`INSERT INTO dictionary_providers (kind, name, enabled, verified, priority, created_at, updated_at) VALUES ('future-adapter', 'Future', 0, 0, 1, 1, 1)`); err != nil {
		t.Fatalf("generic provider kind was rejected: %v", err)
	}
	if _, err := databases.Writer.ExecContext(ctx,
		`INSERT INTO dictionary_providers (kind, name, enabled, priority, created_at, updated_at) VALUES ('mw-thesaurus', 'Duplicate', 0, 1, 1, 1)`); err == nil {
		t.Fatal("inserted a duplicate preset")
	}
	if err := runner.DownTo(ctx, 24); err != nil {
		t.Fatal(err)
	}
	var restoredBase, restoredKey sql.NullString
	if err := databases.Writer.QueryRowContext(ctx, `SELECT base_url, api_key FROM dictionary_settings WHERE id = 1`).Scan(&restoredBase, &restoredKey); err != nil ||
		restoredBase.Valid || restoredKey.Valid {
		t.Fatalf("rollback = %v %v %v, want removed custom settings", restoredBase, restoredKey, err)
	}
	if err := runner.Up(ctx); err != nil {
		t.Fatal(err)
	}
}
