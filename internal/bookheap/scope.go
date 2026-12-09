package bookheap

import (
	"context"
	"database/sql"
	"path"
	"strconv"

	"pandalibrary/internal/catalog"
)

// Scope selects which bookheap namespace a request reads or writes. Public
// items are shared with library members; personal items belong to one user and
// live under the private/ subtree of the heap.
type Scope string

const (
	ScopePublic   Scope = "public"
	ScopePersonal Scope = "personal"
)

// Quota enforces the global private-shelf limits inside a write transaction.
// storage.Service implements it; bookheap keeps its own copy so it never
// imports the storage package.
type Quota interface {
	CheckPersonal(ctx context.Context, tx *sql.Tx, userID, libraryID int64, addBooks, addFiles, addBytes int64) error
}

// scopeVisibility maps a scope to the stored bookheap_items.visibility value.
func scopeVisibility(scope Scope) (string, error) {
	switch scope {
	case ScopePublic:
		return "library", nil
	case ScopePersonal:
		return "private", nil
	default:
		return "", catalog.ErrInvalid
	}
}

// scopePrefix returns the heap-relative directory private uploads live under.
// Public uploads stay in the heap root.
func scopePrefix(scope Scope, userID int64) string {
	if scope == ScopePersonal {
		return path.Join("private", strconv.FormatInt(userID, 10))
	}
	return ""
}

// checkScope verifies the viewer may operate in scope.
func (s *Service) checkScope(ctx context.Context, viewer catalog.Viewer, scope Scope) error {
	switch scope {
	case ScopePublic:
		return s.checkUpload(ctx, viewer)
	case ScopePersonal:
		if viewer.UserID < 1 {
			return catalog.ErrForbidden
		}
		return nil
	default:
		return catalog.ErrInvalid
	}
}
