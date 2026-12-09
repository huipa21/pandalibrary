package catalog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"pandalibrary/internal/db/sqlc"
)

// viewerBook loads one visible book. While the private shelf is unlocked it
// also resolves the viewer's own hidden personal books, so list hydration
// agrees with the unlocked list queries.
func viewerBook(ctx context.Context, queries *sqlc.Queries, viewer Viewer, id int64) (sqlc.ActiveBook, error) {
	if viewer.PrivateShelfUnlocked {
		row, err := queries.CatalogGetBookIncludingHidden(ctx, sqlc.CatalogGetBookIncludingHiddenParams{
			BookID: id, IsAdmin: adminFlag(viewer), UserID: viewer.UserID,
		})
		switch {
		case err == nil:
			ownErr := requireOwnPersonalLibrary(ctx, queries, viewer, row.LibraryID)
			if ownErr == nil {
				return row, nil
			}
			// A visible book from any other library is not ours to resolve here;
			// fall through to the ordinary visible-book lookup.
			if !errors.Is(ownErr, ErrForbidden) && !errors.Is(ownErr, ErrNotFound) {
				return sqlc.ActiveBook{}, fmt.Errorf("resolve book library: %w", ownErr)
			}
		case errors.Is(err, sql.ErrNoRows):
			// Fall through to the ordinary visible-book lookup.
		default:
			return sqlc.ActiveBook{}, fmt.Errorf("get book including hidden: %w", err)
		}
	}
	return visibleBook(ctx, queries, viewer, id)
}
