package catalog

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"
)

func favoritesID(t *testing.T, service *Service, viewer Viewer) int64 {
	t.Helper()
	shelf, err := service.GetSystemShelf(context.Background(), viewer, SystemShelfFavorites)
	if err != nil || shelf.ShelfID == nil || shelf.Key != SystemShelfFavorites {
		t.Fatalf("favorites = %+v, %v", shelf, err)
	}
	return *shelf.ShelfID
}

func systemBookIDs(t *testing.T, service *Service, viewer Viewer, key string, limit int) []int64 {
	t.Helper()
	var ids []int64
	options := PageOptions{Limit: limit}
	for {
		page, err := service.ListSystemShelfBooks(context.Background(), viewer, key, options)
		if err != nil {
			t.Fatalf("list %s books: %v", key, err)
		}
		for _, book := range page.Items {
			ids = append(ids, book.ID)
		}
		if page.NextCursor == nil {
			return ids
		}
		options.Cursor = *page.NextCursor
	}
}

func TestFavoritesSystemShelf(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	admin, reader := Viewer{UserID: 1, IsAdmin: true}, Viewer{UserID: 2}
	id := favoritesID(t, fixture.service, reader)
	if again := favoritesID(t, fixture.service, reader); again != id {
		t.Fatalf("favorites ID changed from %d to %d", id, again)
	}
	shelf, err := fixture.service.GetShelf(ctx, reader, id)
	if err != nil || shelf.SystemKey == nil || *shelf.SystemKey != SystemShelfFavorites || shelf.Kind != "private" ||
		shelf.Name != "Favorites" {
		t.Fatalf("favorites shelf DTO = %+v, %v", shelf, err)
	}
	custom, err := fixture.service.CreateShelf(ctx, reader, ShelfInput{Kind: "private", Name: "favorites"})
	if err != nil {
		t.Fatalf("custom shelf named like the system shelf: %v", err)
	}
	if custom.SystemKey != nil || custom.ID == id {
		t.Fatalf("custom shelf = %+v", custom)
	}

	if _, err := fixture.service.UpdateShelf(ctx, reader, id, ShelfPatch{
		Name: Optional[string]{Set: true, Value: ptrString("Loved")},
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("rename favorites = %v, want conflict", err)
	}
	if err := fixture.service.DeleteShelf(ctx, reader, id); !errors.Is(err, ErrConflict) {
		t.Fatalf("delete favorites = %v, want conflict", err)
	}
	updated, err := fixture.service.UpdateShelf(ctx, reader, id, ShelfPatch{
		Description: Optional[string]{Set: true, Value: ptrString("best")},
	})
	if err != nil || updated.Description == nil || *updated.Description != "best" || updated.Name != "Favorites" {
		t.Fatalf("favorites description update = %+v, %v", updated, err)
	}

	if err := fixture.service.PutShelfBook(ctx, reader, id, 104, nil); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.PutShelfBook(ctx, reader, id, 101, nil); err != nil {
		t.Fatal(err)
	}
	if got := systemBookIDs(t, fixture.service, reader, SystemShelfFavorites, 1); !reflect.DeepEqual(got, []int64{104, 101}) {
		t.Fatalf("favorites books = %v, want manual order [104 101]", got)
	}
	meta, err := fixture.service.GetSystemShelf(ctx, reader, SystemShelfFavorites)
	if err != nil || meta.VisibleBookCount != 2 {
		t.Fatalf("favorites metadata = %+v, %v", meta, err)
	}
	if err := fixture.service.RemoveShelfBook(ctx, reader, id, 101); err != nil {
		t.Fatal(err)
	}

	if _, err := fixture.service.GetShelf(ctx, admin, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("admin reading another user's favorites = %v, want not found", err)
	}
	if err := fixture.service.PutShelfBook(ctx, admin, id, 101, nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("admin adding to another user's favorites = %v, want not found", err)
	}
	page, err := fixture.service.ListShelves(ctx, admin, PageOptions{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range page.Items {
		if item.ID == id {
			t.Fatal("admin shelf list exposed another user's favorites")
		}
	}
	if len(page.Items) != 1 || page.Items[0].SystemKey == nil || page.Items[0].OwnerID == nil || *page.Items[0].OwnerID != 1 {
		t.Fatalf("admin list = %+v, want only own favorites", page.Items)
	}

	for _, key := range []string{"", "Favorites", "recent", "1"} {
		if _, err := fixture.service.GetSystemShelf(ctx, reader, key); !errors.Is(err, ErrNotFound) {
			t.Fatalf("system key %q = %v, want not found", key, err)
		}
		if _, err := fixture.service.ListSystemShelfBooks(ctx, reader, key, PageOptions{}); !errors.Is(err, ErrNotFound) {
			t.Fatalf("system key %q books = %v, want not found", key, err)
		}
	}
}

func TestFavoritesConcurrentProvisioning(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	viewer := Viewer{UserID: 4}
	if _, err := fixture.db.Writer.ExecContext(ctx, "DELETE FROM shelves WHERE owner_id = 4"); err != nil {
		t.Fatal(err)
	}
	const workers = 16
	ids := make([]int64, workers)
	errs := make([]error, workers)
	var wait sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < workers; i++ {
		wait.Add(1)
		go func(i int) {
			defer wait.Done()
			<-start
			if i%2 == 0 {
				var shelf SystemShelf
				shelf, errs[i] = fixture.service.GetSystemShelf(ctx, viewer, SystemShelfFavorites)
				if shelf.ShelfID != nil {
					ids[i] = *shelf.ShelfID
				}
				return
			}
			var page Page[Shelf]
			page, errs[i] = fixture.service.ListShelves(ctx, viewer, PageOptions{})
			if len(page.Items) > 0 {
				ids[i] = page.Items[0].ID
			}
		}(i)
	}
	close(start)
	wait.Wait()
	for i := range ids {
		if errs[i] != nil || ids[i] == 0 || ids[i] != ids[0] {
			t.Fatalf("worker %d = %d, %v (first %d)", i, ids[i], errs[i], ids[0])
		}
	}
	var count int
	if err := fixture.db.Writer.QueryRowContext(ctx,
		"SELECT count(*) FROM shelves WHERE owner_id = 4 AND system_key = 'favorites'").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("favorites rows = %d, want exactly 1", count)
	}
}

func TestUnshelvedSystemShelf(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	admin, reader, other := Viewer{UserID: 1, IsAdmin: true}, Viewer{UserID: 2}, Viewer{UserID: 3}
	assertUnshelved := func(viewer Viewer, want []int64) {
		t.Helper()
		for _, limit := range []int{1, 2, 100} {
			if got := systemBookIDs(t, fixture.service, viewer, SystemShelfUnshelved, limit); !reflect.DeepEqual(got, want) {
				t.Fatalf("viewer %d unshelved (limit %d) = %v, want %v", viewer.UserID, limit, got, want)
			}
		}
		meta, err := fixture.service.GetSystemShelf(ctx, viewer, SystemShelfUnshelved)
		if err != nil || meta.VisibleBookCount != int64(len(want)) || meta.ShelfID != nil ||
			meta.Key != SystemShelfUnshelved {
			t.Fatalf("viewer %d unshelved metadata = %+v, %v", viewer.UserID, meta, err)
		}
	}
	assertUnshelved(reader, []int64{103, 101, 104})
	assertUnshelved(admin, []int64{103, 101, 104})
	assertUnshelved(other, []int64{103, 101, 104})

	mine := createTestShelf(t, fixture.service, reader, "private", "Mine")
	if err := fixture.service.PutShelfBook(ctx, reader, mine.ID, 101, nil); err != nil {
		t.Fatal(err)
	}
	assertUnshelved(reader, []int64{103, 104})
	assertUnshelved(admin, []int64{103, 101, 104})

	if err := fixture.service.PutShelfBook(ctx, reader, favoritesID(t, fixture.service, reader), 104, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.db.Writer.ExecContext(ctx, `
		INSERT INTO shelves (id, kind, owner_id, name, created_by, created_at, updated_at) VALUES (900, 'private', 3, 'Theirs', 3, 1, 1);
		INSERT INTO shelf_books (shelf_id, book_id, position, added_by, added_at) VALUES (900, 104, 0, 3, 1)`); err != nil {
		t.Fatal(err)
	}
	assertUnshelved(reader, []int64{103, 104})

	// A hidden book on the reader's own shelf neither appears nor counts.
	if _, err := fixture.db.Writer.ExecContext(ctx,
		`INSERT INTO shelf_books (shelf_id, book_id, position, added_by, added_at) VALUES (?, 102, 5, 1, 1)`, mine.ID); err != nil {
		t.Fatal(err)
	}
	assertUnshelved(admin, []int64{103, 101, 104})
	assertUnshelved(reader, []int64{103, 104})

	first, err := fixture.service.ListSystemShelfBooks(ctx, admin, SystemShelfUnshelved, PageOptions{Limit: 1})
	if err != nil || first.NextCursor == nil {
		t.Fatalf("admin first unshelved page = %+v, %v", first, err)
	}
	if _, err := fixture.service.ListSystemShelfBooks(ctx, reader, SystemShelfUnshelved,
		PageOptions{Cursor: *first.NextCursor}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("cross-viewer unshelved cursor = %v, want invalid", err)
	}
	if _, err := fixture.service.ListSystemShelfBooks(ctx, admin, SystemShelfFavorites,
		PageOptions{Cursor: *first.NextCursor}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unshelved cursor reused for favorites = %v, want invalid", err)
	}
	for _, page := range []PageOptions{{Limit: -1}, {Limit: 101}, {Cursor: "%%%"}} {
		if _, err := fixture.service.ListSystemShelfBooks(ctx, reader, SystemShelfUnshelved, page); !errors.Is(err, ErrInvalid) {
			t.Fatalf("page %+v = %v, want invalid", page, err)
		}
	}
}
