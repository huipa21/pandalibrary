package catalog

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"sync"
	"testing"
)

type bulkShelfMember struct {
	bookID   int64
	position int64
	addedBy  sql.NullInt64
	addedAt  int64
}

func bulkShelfMembers(t *testing.T, fixture catalogFixture, shelfID int64) []bulkShelfMember {
	t.Helper()
	rows, err := fixture.db.Reader.QueryContext(context.Background(),
		`SELECT book_id, position, added_by, added_at FROM shelf_books WHERE shelf_id = ? ORDER BY position, book_id`, shelfID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	members := []bulkShelfMember{}
	for rows.Next() {
		var member bulkShelfMember
		if err := rows.Scan(&member.bookID, &member.position, &member.addedBy, &member.addedAt); err != nil {
			t.Fatal(err)
		}
		members = append(members, member)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return members
}

func assertBulkResult(t *testing.T, result ShelfBookBulkResult, succeeded, failed []int64) {
	t.Helper()
	if !slices.Equal(result.Succeeded, succeeded) || !slices.Equal(result.Failed, failed) {
		t.Fatalf("bulk result = %+v, want succeeded %v and failed %v", result, succeeded, failed)
	}
}

func TestBulkRemoveShelfBooksVisibleHiddenAndNonMembers(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	viewer := Viewer{UserID: 2}
	shelf := createTestShelf(t, fixture.service, viewer, "private", "Bulk remove")
	if err := fixture.service.PutShelfBook(ctx, viewer, shelf.ID, 101, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.db.Writer.ExecContext(ctx, `
		INSERT INTO shelf_books (shelf_id, book_id, position, added_by, added_at)
		VALUES (?, ?, ?, ?, ?)`, shelf.ID, int64(102), int64(1),
		sql.NullInt64{Int64: viewer.UserID, Valid: true}, fixture.service.now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	result, err := fixture.service.BulkRemoveShelfBooks(ctx, viewer, shelf.ID, []int64{101, 104, 102, 9999})
	if err != nil {
		t.Fatal(err)
	}
	assertBulkResult(t, result, []int64{101, 104}, []int64{102, 9999})
	assertShelfOrder(t, fixture, shelf.ID, []int64{102})
	if ids := shelfBookIDs(t, fixture.service, viewer, shelf.ID, 100); len(ids) != 0 {
		t.Fatalf("visible shelf books = %v, want none", ids)
	}
}

func TestBulkRemoveShelfBooksClearsOnlyManualRuleMatch(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	viewer := Viewer{UserID: 2}
	groups := []RuleGroup{testRuleGroup("match", "all", condition("title", "contains", `"Tie A"`))}
	shelf, err := fixture.service.CreateShelf(ctx, viewer, ShelfInput{
		Kind: "private", Name: "Bulk rules", RuleGroups: groups,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.PutShelfBook(ctx, viewer, shelf.ID, 101, nil); err != nil {
		t.Fatal(err)
	}
	result, err := fixture.service.BulkRemoveShelfBooks(ctx, viewer, shelf.ID, []int64{101})
	if err != nil {
		t.Fatal(err)
	}
	assertBulkResult(t, result, []int64{101}, []int64{})
	assertCollectionBooks(t, fixture, viewer, shelf.ID, 101)
	assertShelfOrder(t, fixture, shelf.ID, nil)
}

func TestBulkMoveShelfBooks(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	viewer := Viewer{UserID: 2}
	source := createTestShelf(t, fixture.service, viewer, "private", "Bulk source")
	target := createTestShelf(t, fixture.service, viewer, "private", "Bulk target")
	for _, id := range []int64{101, 104} {
		if err := fixture.service.PutShelfBook(ctx, viewer, source.ID, id, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := fixture.service.PutShelfBook(ctx, viewer, target.ID, 104, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.db.Writer.ExecContext(ctx, `
		UPDATE shelf_books SET added_by = ?, added_at = ? WHERE shelf_id = ? AND book_id = ?`,
		sql.NullInt64{Int64: 3, Valid: true}, int64(7), target.ID, int64(104)); err != nil {
		t.Fatal(err)
	}
	result, err := fixture.service.BulkMoveShelfBooks(ctx, viewer, source.ID, target.ID, []int64{101, 104, 102, 9999})
	if err != nil {
		t.Fatal(err)
	}
	assertBulkResult(t, result, []int64{101, 104}, []int64{102, 9999})
	assertShelfOrder(t, fixture, source.ID, nil)
	assertShelfOrder(t, fixture, target.ID, []int64{104, 101})
	members := bulkShelfMembers(t, fixture, target.ID)
	if len(members) != 2 {
		t.Fatalf("destination members = %+v, want 2", members)
	}
	if members[0].bookID != 104 || !members[0].addedBy.Valid || members[0].addedBy.Int64 != 3 || members[0].addedAt != 7 {
		t.Fatalf("existing destination member changed: %+v", members[0])
	}
	if members[1].bookID != 101 || !members[1].addedBy.Valid || members[1].addedBy.Int64 != viewer.UserID ||
		members[1].addedAt != fixture.service.now().UnixMilli() {
		t.Fatalf("moved member provenance = %+v", members[1])
	}
	if ids := shelfBookIDs(t, fixture.service, viewer, source.ID, 100); len(ids) != 0 {
		t.Fatalf("source books = %v, want none", ids)
	}
	if got := shelfBookIDs(t, fixture.service, viewer, target.ID, 100); !slices.Equal(got, []int64{104, 101}) {
		t.Fatalf("destination books = %v, want [104 101]", got)
	}
}

func TestBulkShelfBooksRejectInvalidInput(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	viewer := Viewer{UserID: 2}
	source := createTestShelf(t, fixture.service, viewer, "private", "Invalid source")
	target := createTestShelf(t, fixture.service, viewer, "private", "Invalid target")
	if err := fixture.service.PutShelfBook(ctx, viewer, source.ID, 101, nil); err != nil {
		t.Fatal(err)
	}
	tooMany := make([]int64, maximumBulkShelfBooks+1)
	for index := range tooMany {
		tooMany[index] = int64(1000 + index)
	}
	for _, test := range []struct {
		name string
		ids  []int64
	}{
		{"empty", nil},
		{"zero", []int64{101, 0}},
		{"negative", []int64{-1}},
		{"duplicate", []int64{101, 101}},
		{"too many", tooMany},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := fixture.service.BulkRemoveShelfBooks(ctx, viewer, source.ID, test.ids); !errors.Is(err, ErrInvalid) {
				t.Fatalf("bulk remove error = %v, want ErrInvalid", err)
			}
			if _, err := fixture.service.BulkMoveShelfBooks(ctx, viewer, source.ID, target.ID, test.ids); !errors.Is(err, ErrInvalid) {
				t.Fatalf("bulk move error = %v, want ErrInvalid", err)
			}
			assertShelfOrder(t, fixture, source.ID, []int64{101})
			assertShelfOrder(t, fixture, target.ID, nil)
		})
	}
	if _, err := fixture.service.BulkMoveShelfBooks(ctx, viewer, source.ID, source.ID, []int64{101}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("same shelf error = %v, want ErrInvalid", err)
	}
	if _, err := fixture.service.BulkRemoveShelfBooks(ctx, viewer, 0, []int64{101}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid shelf remove error = %v, want ErrInvalid", err)
	}
	if _, err := fixture.service.BulkMoveShelfBooks(ctx, viewer, 0, target.ID, []int64{101}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid source error = %v, want ErrInvalid", err)
	}
	if _, err := fixture.service.BulkMoveShelfBooks(ctx, viewer, source.ID, 0, []int64{101}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid target error = %v, want ErrInvalid", err)
	}
	assertShelfOrder(t, fixture, source.ID, []int64{101})
	assertShelfOrder(t, fixture, target.ID, nil)
}

func TestBulkShelfBooksPermissions(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	admin, reader, other := Viewer{UserID: 1, IsAdmin: true}, Viewer{UserID: 2}, Viewer{UserID: 3}
	adminShelf := createTestShelf(t, fixture.service, admin, "private", "Bulk admin")
	private := createTestShelf(t, fixture.service, reader, "private", "Bulk reader")
	otherPrivate := createTestShelf(t, fixture.service, other, "private", "Bulk other")
	if err := fixture.service.PutShelfBook(ctx, admin, adminShelf.ID, 101, nil); err != nil {
		t.Fatal(err)
	}
	// Collections are personal: a different account, including an administrator,
	// cannot see another user's shelf and therefore gets not-found.
	for _, test := range []struct {
		name string
		run  func() error
	}{
		{"remove admin private", func() error {
			_, err := fixture.service.BulkRemoveShelfBooks(ctx, reader, adminShelf.ID, []int64{101})
			return err
		}},
		{"move from admin private", func() error {
			_, err := fixture.service.BulkMoveShelfBooks(ctx, reader, adminShelf.ID, private.ID, []int64{101})
			return err
		}},
		{"move to admin private", func() error {
			_, err := fixture.service.BulkMoveShelfBooks(ctx, reader, private.ID, adminShelf.ID, []int64{101})
			return err
		}},
		{"remove invisible", func() error {
			_, err := fixture.service.BulkRemoveShelfBooks(ctx, reader, otherPrivate.ID, []int64{101})
			return err
		}},
		{"move from invisible", func() error {
			_, err := fixture.service.BulkMoveShelfBooks(ctx, reader, otherPrivate.ID, private.ID, []int64{101})
			return err
		}},
		{"move to invisible", func() error {
			_, err := fixture.service.BulkMoveShelfBooks(ctx, reader, private.ID, otherPrivate.ID, []int64{101})
			return err
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := test.run(); !errors.Is(err, ErrNotFound) {
				t.Fatalf("error = %v, want ErrNotFound", err)
			}
		})
	}
	result, err := fixture.service.BulkRemoveShelfBooks(ctx, admin, adminShelf.ID, []int64{101})
	if err != nil {
		t.Fatal(err)
	}
	assertBulkResult(t, result, []int64{101}, []int64{})
	assertShelfOrder(t, fixture, adminShelf.ID, nil)
}

func TestBulkShelfBooksRollBackOnOrderFailure(t *testing.T) {
	t.Run("remove", func(t *testing.T) {
		fixture := newCatalogFixture(t)
		ctx := context.Background()
		viewer := Viewer{UserID: 2}
		shelf := createTestShelf(t, fixture.service, viewer, "private", "Rollback remove")
		for _, id := range []int64{101, 104} {
			if err := fixture.service.PutShelfBook(ctx, viewer, shelf.ID, id, nil); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := fixture.db.Writer.ExecContext(ctx, `
			CREATE TRIGGER test_bulk_remove_fail_order BEFORE UPDATE OF position ON shelf_books
			BEGIN SELECT RAISE(ABORT, 'deliberate test failure'); END`); err != nil {
			t.Fatal(err)
		}
		result, err := fixture.service.BulkRemoveShelfBooks(ctx, viewer, shelf.ID, []int64{101})
		if err == nil {
			t.Fatalf("bulk remove succeeded despite failed reorder: %+v", result)
		}
		assertShelfOrder(t, fixture, shelf.ID, []int64{101, 104})
	})
	t.Run("move", func(t *testing.T) {
		fixture := newCatalogFixture(t)
		ctx := context.Background()
		viewer := Viewer{UserID: 2}
		source := createTestShelf(t, fixture.service, viewer, "private", "Rollback source")
		target := createTestShelf(t, fixture.service, viewer, "private", "Rollback target")
		for _, id := range []int64{101, 104} {
			if err := fixture.service.PutShelfBook(ctx, viewer, source.ID, id, nil); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := fixture.db.Writer.ExecContext(ctx, `
			CREATE TRIGGER test_bulk_move_fail_order BEFORE UPDATE OF position ON shelf_books
			BEGIN SELECT RAISE(ABORT, 'deliberate test failure'); END`); err != nil {
			t.Fatal(err)
		}
		result, err := fixture.service.BulkMoveShelfBooks(ctx, viewer, source.ID, target.ID, []int64{101})
		if err == nil {
			t.Fatalf("bulk move succeeded despite failed reorder: %+v", result)
		}
		assertShelfOrder(t, fixture, source.ID, []int64{101, 104})
		assertShelfOrder(t, fixture, target.ID, nil)
	})
}

func TestBulkShelfBooksConcurrentMovesAndRemoves(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	viewer := Viewer{UserID: 2}
	source := createTestShelf(t, fixture.service, viewer, "private", "Concurrent source")
	target := createTestShelf(t, fixture.service, viewer, "private", "Concurrent target")
	ids := []int64{101, 104}
	for _, id := range ids {
		if err := fixture.service.PutShelfBook(ctx, viewer, source.ID, id, nil); err != nil {
			t.Fatal(err)
		}
	}
	var workers sync.WaitGroup
	failures := make(chan error, 3)
	for attempt := 0; attempt < 3; attempt++ {
		workers.Add(1)
		go func(attempt int) {
			defer workers.Done()
			var err error
			if attempt == 2 {
				_, err = fixture.service.BulkRemoveShelfBooks(ctx, viewer, source.ID, ids)
			} else {
				_, err = fixture.service.BulkMoveShelfBooks(ctx, viewer, source.ID, target.ID, ids)
			}
			failures <- err
		}(attempt)
	}
	workers.Wait()
	close(failures)
	for err := range failures {
		if err != nil {
			t.Errorf("concurrent bulk operation: %v", err)
		}
	}
	assertShelfOrder(t, fixture, source.ID, nil)
	assertShelfOrder(t, fixture, target.ID, ids)
	members := bulkShelfMembers(t, fixture, target.ID)
	if len(members) != len(ids) {
		t.Fatalf("destination members = %+v, want each book exactly once", members)
	}
	for _, id := range ids {
		var count int
		if err := fixture.db.Reader.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM shelf_books WHERE shelf_id = ? AND book_id = ?`, target.ID, id).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 1 {
			t.Fatalf("book %d appears %d times in destination, want once", id, count)
		}
	}
}
