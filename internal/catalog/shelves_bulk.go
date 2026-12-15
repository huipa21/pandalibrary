package catalog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"pandalibrary/internal/db"
	"pandalibrary/internal/db/sqlc"
)

// ShelfBookBulkResult reports the book IDs whose membership was applied and the
// IDs that were not visible to the caller. Both slices follow input order.
type ShelfBookBulkResult struct {
	Succeeded []int64 `json:"succeeded"`
	Failed    []int64 `json:"failed"`
}

const maximumBulkShelfBooks = 500

// bulkShelfBookIDs keeps unique positive IDs in input order. Duplicate and
// non-positive IDs are rejected so callers cannot silently lose books.
func bulkShelfBookIDs(bookIDs []int64) ([]int64, error) {
	if len(bookIDs) == 0 {
		return nil, invalid("at least one book ID is required")
	}
	if len(bookIDs) > maximumBulkShelfBooks {
		return nil, invalid("too many book IDs")
	}
	ids := make([]int64, 0, len(bookIDs))
	seen := make(map[int64]struct{}, len(bookIDs))
	for _, id := range bookIDs {
		if id < 1 {
			return nil, invalid("book IDs must be positive")
		}
		if _, exists := seen[id]; exists {
			return nil, invalid("duplicate book ID")
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	return ids, nil
}

// bulkPlaceholders builds only the "?,?,..." structure from a count; every
// runtime value is passed separately as a bound argument.
func bulkPlaceholders(count int) string {
	return strings.TrimSuffix(strings.Repeat("?,", count), ",")
}

func bulkDeleteShelfBooks(ctx context.Context, tx *sql.Tx, shelfID int64, ids []int64) (int64, error) {
	args := make([]any, 0, len(ids)+1)
	args = append(args, shelfID)
	for _, id := range ids {
		args = append(args, id)
	}
	result, err := tx.ExecContext(ctx,
		`DELETE FROM shelf_books WHERE shelf_id = ? AND book_id IN (`+bulkPlaceholders(len(ids))+`)`, args...) // #nosec G202 -- bulkPlaceholders emits only ? placeholders; all values are bound
	if err != nil {
		return 0, fmt.Errorf("bulk remove shelf books: %w", err)
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("count bulk removed shelf books: %w", err)
	}
	return deleted, nil
}

func bulkInsertShelfBooks(ctx context.Context, tx *sql.Tx, shelfID int64, members []sqlc.ShelfOrderedMembersRow, addedBy, addedAt int64) error {
	tuples := strings.TrimSuffix(strings.Repeat("(?,?,?,?,?),", len(members)), ",")
	args := make([]any, 0, len(members)*5)
	for _, member := range members {
		args = append(args, shelfID, member.BookID, member.Position, addedBy, addedAt)
	}
	// #nosec G202 -- tuples emits only (?,?,?,?,?) groups; all values are bound
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO shelf_books (shelf_id, book_id, position, added_by, added_at) VALUES `+tuples+
			` ON CONFLICT(shelf_id, book_id) DO NOTHING`, args...); err != nil {
		return fmt.Errorf("bulk add shelf books: %w", err)
	}
	return nil
}

// BulkRemoveShelfBooks clears manual provenance for visible books in one
// transaction. Books that are not manual members still succeed; books the
// caller cannot see fail individually without aborting the batch.
func (s *Service) BulkRemoveShelfBooks(ctx context.Context, viewer Viewer, shelfID int64, bookIDs []int64) (ShelfBookBulkResult, error) {
	if err := checkViewer(viewer); err != nil {
		return ShelfBookBulkResult{}, err
	}
	if shelfID < 1 {
		return ShelfBookBulkResult{}, invalid("shelf ID is invalid")
	}
	ids, err := bulkShelfBookIDs(bookIDs)
	if err != nil {
		return ShelfBookBulkResult{}, err
	}
	succeeded, failed := []int64{}, []int64{}
	var deleted int64
	err = db.WithTx(ctx, s.writer, func(tx *sql.Tx) error {
		queries := sqlc.New(tx)
		shelf, err := shelfForViewer(ctx, queries, viewer, shelfID)
		if err != nil {
			return err
		}
		if err := checkShelfManager(viewer, shelf); err != nil {
			return err
		}
		members, err := orderedShelfMembers(ctx, queries, viewer, shelfID)
		if err != nil {
			return err
		}
		visible := make([]int64, 0, len(ids))
		for _, id := range ids {
			if _, err := viewerBook(ctx, queries, viewer, id); err != nil {
				if errors.Is(err, ErrNotFound) {
					failed = append(failed, id)
					continue
				}
				return err
			}
			visible = append(visible, id)
			succeeded = append(succeeded, id)
		}
		if len(visible) > 0 {
			deleted, err = bulkDeleteShelfBooks(ctx, tx, shelfID, visible)
			if err != nil {
				return err
			}
		}
		removed := make(map[int64]struct{}, len(visible))
		for _, id := range visible {
			removed[id] = struct{}{}
		}
		remaining := make([]sqlc.ShelfOrderedMembersRow, 0, len(members))
		for _, member := range members {
			if _, ok := removed[member.BookID]; ok {
				continue
			}
			remaining = append(remaining, member)
		}
		changed, err := saveShelfOrder(ctx, queries, shelfID, remaining)
		if err != nil {
			return err
		}
		return touchShelf(ctx, queries, shelfID, s.now().UnixMilli(), changed || deleted > 0)
	})
	if err != nil {
		return ShelfBookBulkResult{}, err
	}
	return ShelfBookBulkResult{Succeeded: succeeded, Failed: failed}, nil
}

// BulkMoveShelfBooks moves manual provenance between two managed shelves in one
// transaction. A book already present on the destination is left untouched but
// still reported as succeeded.
func (s *Service) BulkMoveShelfBooks(ctx context.Context, viewer Viewer, fromShelfID, toShelfID int64, bookIDs []int64) (ShelfBookBulkResult, error) {
	if err := checkViewer(viewer); err != nil {
		return ShelfBookBulkResult{}, err
	}
	if fromShelfID < 1 || toShelfID < 1 {
		return ShelfBookBulkResult{}, invalid("shelf IDs must be positive")
	}
	if fromShelfID == toShelfID {
		return ShelfBookBulkResult{}, invalid("source and destination collections must differ")
	}
	ids, err := bulkShelfBookIDs(bookIDs)
	if err != nil {
		return ShelfBookBulkResult{}, err
	}
	succeeded, failed := []int64{}, []int64{}
	err = db.WithTx(ctx, s.writer, func(tx *sql.Tx) error {
		queries := sqlc.New(tx)
		from, err := shelfForViewer(ctx, queries, viewer, fromShelfID)
		if err != nil {
			return err
		}
		if err := checkShelfManager(viewer, from); err != nil {
			return err
		}
		to, err := shelfForViewer(ctx, queries, viewer, toShelfID)
		if err != nil {
			return err
		}
		if err := checkShelfManager(viewer, to); err != nil {
			return err
		}
		fromMembers, err := orderedShelfMembers(ctx, queries, viewer, fromShelfID)
		if err != nil {
			return err
		}
		toMembers, err := orderedShelfMembers(ctx, queries, viewer, toShelfID)
		if err != nil {
			return err
		}
		visible := make([]int64, 0, len(ids))
		for _, id := range ids {
			if _, err := viewerBook(ctx, queries, viewer, id); err != nil {
				if errors.Is(err, ErrNotFound) {
					failed = append(failed, id)
					continue
				}
				return err
			}
			visible = append(visible, id)
			succeeded = append(succeeded, id)
		}
		fromManual := make(map[int64]struct{}, len(fromMembers))
		for _, member := range fromMembers {
			fromManual[member.BookID] = struct{}{}
		}
		toManual := make(map[int64]struct{}, len(toMembers))
		for _, member := range toMembers {
			toManual[member.BookID] = struct{}{}
		}
		removeIDs := make([]int64, 0, len(visible))
		insertIDs := make([]int64, 0, len(visible))
		removeSet := make(map[int64]struct{}, len(visible))
		for _, id := range visible {
			if _, ok := fromManual[id]; ok {
				removeIDs = append(removeIDs, id)
				removeSet[id] = struct{}{}
			}
			if _, ok := toManual[id]; !ok {
				insertIDs = append(insertIDs, id)
			}
		}
		if len(removeIDs) > 0 {
			if _, err := bulkDeleteShelfBooks(ctx, tx, fromShelfID, removeIDs); err != nil {
				return err
			}
		}
		now := s.now().UnixMilli()
		nextPosition := int64(len(toMembers))
		for _, member := range toMembers {
			if member.Position >= nextPosition {
				nextPosition = member.Position + 1
			}
		}
		inserts := make([]sqlc.ShelfOrderedMembersRow, 0, len(insertIDs))
		for index, id := range insertIDs {
			inserts = append(inserts, sqlc.ShelfOrderedMembersRow{
				BookID: id, Position: nextPosition + int64(index), IsVisible: 1,
			})
		}
		if len(inserts) > 0 {
			if err := bulkInsertShelfBooks(ctx, tx, toShelfID, inserts, viewer.UserID, now); err != nil {
				return err
			}
		}
		remainingFrom := make([]sqlc.ShelfOrderedMembersRow, 0, len(fromMembers))
		for _, member := range fromMembers {
			if _, ok := removeSet[member.BookID]; ok {
				continue
			}
			remainingFrom = append(remainingFrom, member)
		}
		remainingTo := make([]sqlc.ShelfOrderedMembersRow, 0, len(toMembers)+len(inserts))
		remainingTo = append(remainingTo, toMembers...)
		remainingTo = append(remainingTo, inserts...)
		fromChanged, err := saveShelfOrder(ctx, queries, fromShelfID, remainingFrom)
		if err != nil {
			return err
		}
		toChanged, err := saveShelfOrder(ctx, queries, toShelfID, remainingTo)
		if err != nil {
			return err
		}
		if err := touchShelf(ctx, queries, fromShelfID, now, fromChanged || len(removeIDs) > 0); err != nil {
			return err
		}
		return touchShelf(ctx, queries, toShelfID, now, toChanged || len(inserts) > 0)
	})
	if err != nil {
		return ShelfBookBulkResult{}, err
	}
	return ShelfBookBulkResult{Succeeded: succeeded, Failed: failed}, nil
}
