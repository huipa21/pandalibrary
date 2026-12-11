package catalog

import (
	"context"
	"strconv"
	"strings"
	"testing"
)

func previewCoverIDs(t *testing.T, urls []string) []int64 {
	t.Helper()
	ids := make([]int64, 0, len(urls))
	for _, raw := range urls {
		// /api/v1/books/{id}/cover?v={hash}
		parts := strings.Split(raw, "/")
		if len(parts) != 6 || parts[1] != "api" || parts[2] != "v1" || parts[3] != "books" || !strings.HasPrefix(parts[5], "cover?v=") {
			t.Fatalf("cover URL %q has an unexpected shape", raw)
		}
		version := strings.TrimPrefix(parts[5], "cover?v=")
		if len(version) != 64 {
			t.Fatalf("cover URL %q is missing a 64-character version", raw)
		}
		id, err := strconv.ParseInt(parts[4], 10, 64)
		if err != nil {
			t.Fatalf("cover URL %q has an invalid book ID: %v", raw, err)
		}
		ids = append(ids, id)
	}
	return ids
}

func shelfPreviewIDs(t *testing.T, fixture catalogFixture, viewer Viewer, shelfID int64, libraryIDs ...int64) []int64 {
	t.Helper()
	shelf, err := fixture.service.GetShelf(context.Background(), viewer, shelfID, libraryIDs...)
	if err != nil {
		t.Fatalf("get shelf %d: %v", shelfID, err)
	}
	return previewCoverIDs(t, shelf.PreviewCoverURLs)
}

func TestShelfPreviewCoversFollowManualOrderAndVisibility(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	reader := Viewer{UserID: 2}
	shelf, err := fixture.service.CreateShelf(ctx, reader, ShelfInput{Kind: "private", Name: "Mosaic"})
	if err != nil {
		t.Fatal(err)
	}
	if shelf.PreviewCoverURLs == nil || len(shelf.PreviewCoverURLs) != 0 {
		t.Fatalf("new shelf covers = %#v, want an empty slice", shelf.PreviewCoverURLs)
	}
	for _, bookID := range []int64{104, 101, 103} {
		if err := fixture.service.PutShelfBook(ctx, reader, shelf.ID, bookID, nil); err != nil {
			t.Fatalf("add book %d: %v", bookID, err)
		}
	}
	if got := shelfPreviewIDs(t, fixture, reader, shelf.ID); len(got) != 3 || got[0] != 104 || got[1] != 101 || got[2] != 103 {
		t.Fatalf("preview covers = %v, want manual order [104 101 103]", got)
	}

	// A book without a stored cover contributes nothing to the mosaic.
	if _, err := fixture.db.Writer.ExecContext(ctx, `UPDATE books SET cover_sha256 = NULL WHERE id = 103`); err != nil {
		t.Fatal(err)
	}
	if got := shelfPreviewIDs(t, fixture, reader, shelf.ID); len(got) != 2 || got[0] != 104 || got[1] != 101 {
		t.Fatalf("preview covers without a cover = %v, want [104 101]", got)
	}

	// A hidden personal book stays out unless the viewer unlocked the private shelf.
	if _, err := fixture.db.Writer.ExecContext(ctx, `
		INSERT INTO shelf_books (shelf_id, book_id, position, added_by, added_at) VALUES (?, 102, 99, 2, 1)`,
		shelf.ID); err != nil {
		t.Fatal(err)
	}
	if got := shelfPreviewIDs(t, fixture, reader, shelf.ID); len(got) != 2 {
		t.Fatalf("locked preview covers = %v, want the hidden book excluded", got)
	}
	unlocked := Viewer{UserID: 2, PrivateShelfUnlocked: true}
	if got := shelfPreviewIDs(t, fixture, unlocked, shelf.ID); len(got) != 3 || got[2] != 102 {
		t.Fatalf("unlocked preview covers = %v, want the hidden book last", got)
	}
}

func TestShelfPreviewCoversCapAtNine(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	reader := Viewer{UserID: 2}
	for id := int64(201); id <= 212; id++ {
		if _, err := fixture.db.Writer.ExecContext(ctx, `
			INSERT INTO books (id, library_id, title, sort_title, owner_id, visibility, created_at, updated_at)
			VALUES (?, 10, ?, ?, NULL, 'library', 100, 100)`,
			id, "Extra "+strconv.FormatInt(id, 10), "extra"); err != nil {
			t.Fatal(err)
		}
		if _, err := fixture.db.Writer.ExecContext(ctx, `UPDATE books SET cover_sha256 = ? WHERE id = ?`,
			strings.Repeat("b", 64), id); err != nil {
			t.Fatal(err)
		}
	}
	shelf, err := fixture.service.CreateShelf(ctx, reader, ShelfInput{Kind: "private", Name: "Capped"})
	if err != nil {
		t.Fatal(err)
	}
	for id := int64(201); id <= 212; id++ {
		if err := fixture.service.PutShelfBook(ctx, reader, shelf.ID, id, nil); err != nil {
			t.Fatalf("add book %d: %v", id, err)
		}
	}
	got := shelfPreviewIDs(t, fixture, reader, shelf.ID)
	if len(got) != shelfPreviewCoverLimit {
		t.Fatalf("preview covers = %d, want %d", len(got), shelfPreviewCoverLimit)
	}
	if got[0] != 201 || got[len(got)-1] != 209 {
		t.Fatalf("preview covers = %v, want the first nine books", got)
	}
	list, err := fixture.service.ListShelves(ctx, reader, PageOptions{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range list.Items {
		if item.ID != shelf.ID {
			continue
		}
		if len(item.PreviewCoverURLs) != shelfPreviewCoverLimit {
			t.Fatalf("list covers = %d, want %d", len(item.PreviewCoverURLs), shelfPreviewCoverLimit)
		}
	}
}

func TestShelfPreviewCoversRespectLibraryScope(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	reader := Viewer{UserID: 2}
	shelf, err := fixture.service.CreateShelf(ctx, reader, ShelfInput{Kind: "private", Name: "Scoped"})
	if err != nil {
		t.Fatal(err)
	}
	for _, bookID := range []int64{101, 103, 104} {
		if err := fixture.service.PutShelfBook(ctx, reader, shelf.ID, bookID, nil); err != nil {
			t.Fatalf("add book %d: %v", bookID, err)
		}
	}
	if got := shelfPreviewIDs(t, fixture, reader, shelf.ID, 10); len(got) != 2 || got[0] != 101 || got[1] != 104 {
		t.Fatalf("library-scoped preview covers = %v, want [101 104]", got)
	}
}
