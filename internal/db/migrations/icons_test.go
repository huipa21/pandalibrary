package migrations

import (
	"context"
	"strings"
	"testing"
)

func TestNavigationIconsMigration(t *testing.T) {
	ctx := context.Background()
	databases, path := openTestDB(t)
	previous := newTestRunner(t, databases.Writer, path, embeddedPrefixFS(t, 13), DefaultOptions())
	if err := previous.Up(ctx); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`INSERT INTO users (id, username, password_hash, role, created_at, updated_at) VALUES (1, 'owner', 'x', 'user', 1, 1)`,
		`INSERT INTO libraries (id, name, slug, created_at, updated_at) VALUES (1, 'Existing library', 'existing', 1, 1)`,
		`INSERT INTO shelves (id, kind, owner_id, name, created_at, updated_at) VALUES (1, 'private', 1, 'Existing shelf', 1, 1)`,
	} {
		if _, err := databases.Writer.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	latest := newTestRunner(t, databases.Writer, path, embedded, DefaultOptions())
	if err := latest.Up(ctx); err != nil {
		t.Fatal(err)
	}
	iconTables := []struct {
		table           string
		iconQuery       string
		updateIconQuery string
		nameQuery       string
	}{
		{
			table:           "libraries",
			iconQuery:       `SELECT icon FROM libraries WHERE id = 1`,
			updateIconQuery: `UPDATE libraries SET icon = ? WHERE id = 1`,
			nameQuery:       `SELECT name FROM libraries WHERE id = 1`,
		},
		{
			table:           "shelves",
			iconQuery:       `SELECT icon FROM shelves WHERE id = 1`,
			updateIconQuery: `UPDATE shelves SET icon = ? WHERE id = 1`,
			nameQuery:       `SELECT name FROM shelves WHERE id = 1`,
		},
	}
	for _, target := range iconTables {
		var icon string
		if err := databases.Reader.QueryRowContext(ctx, target.iconQuery).Scan(&icon); err != nil || icon != "" {
			t.Fatalf("%s existing icon = %q, %v", target.table, icon, err)
		}
		for _, invalid := range []any{nil, strings.Repeat("a", 65)} {
			if _, err := databases.Writer.ExecContext(ctx, target.updateIconQuery, invalid); err == nil {
				t.Fatalf("%s accepted invalid icon %v", target.table, invalid)
			}
		}
		if _, err := databases.Writer.ExecContext(ctx, target.updateIconQuery, "book-open"); err != nil {
			t.Fatal(err)
		}
		if err := databases.Reader.QueryRowContext(ctx, target.iconQuery).Scan(&icon); err != nil || icon != "book-open" {
			t.Fatalf("%s updated icon = %q, %v", target.table, icon, err)
		}
	}
	if err := latest.DownTo(ctx, 13); err != nil {
		t.Fatal(err)
	}
	for _, target := range iconTables {
		var name string
		if err := databases.Reader.QueryRowContext(ctx, target.nameQuery).Scan(&name); err != nil || !strings.HasPrefix(name, "Existing ") {
			t.Fatalf("%s name after downgrade = %q, %v", target.table, name, err)
		}
	}
	if err := latest.Up(ctx); err != nil {
		t.Fatal(err)
	}
}
