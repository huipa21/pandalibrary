package catalog

import (
	"context"
	"database/sql"
)

// Quota enforces the global private-shelf limits inside a write transaction.
type Quota interface {
	CheckPersonal(ctx context.Context, tx *sql.Tx, userID, libraryID int64, addBooks, addFiles, addBytes int64) error
}

// SetQuota installs the private-shelf quota checker. It is optional at
// construction because the catalog is built before the storage service.
func (s *Service) SetQuota(q Quota) {
	s.quota = q
}
