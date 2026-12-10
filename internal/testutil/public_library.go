// Package testutil holds helpers shared by tests. Application code never imports it.
package testutil

import (
	"context"
	"database/sql"
	"fmt"
)

var publicLibraryGuardTriggers = []string{
	"libraries_single_public_insert",
	"libraries_single_public_update",
	"libraries_public_no_delete",
	"libraries_public_no_trash",
	"libraries_public_kind_update",
}

// RelaxSinglePublicLibrary drops the database guards that enforce one public
// library. Fixtures use it to model historical multi-library databases; the
// production schema keeps the guards installed.
func RelaxSinglePublicLibrary(ctx context.Context, db *sql.DB) error {
	for _, name := range publicLibraryGuardTriggers {
		if _, err := db.ExecContext(ctx, "DROP TRIGGER IF EXISTS "+name); err != nil {
			return fmt.Errorf("drop %s: %w", name, err)
		}
	}
	return nil
}
