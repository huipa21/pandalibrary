package catalog

import (
	"context"
	"errors"
	"testing"

	"pandalibrary/internal/db/sqlc"
)

func TestBookSharingVisibilityRoots(t *testing.T) {
	f := newCatalogFixture(t)
	ctx := context.Background()
	personal2, err := f.service.EnsurePersonalLibrary(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Writer.Exec(`UPDATE books SET library_id = ?, owner_id = 2, visibility = 'private' WHERE id = 101`,
		personal2); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name    string
		viewer  Viewer
		visible map[int64]bool
	}{
		{"owner", Viewer{UserID: 2}, map[int64]bool{101: true, 104: true}},
		{"nonowner", Viewer{UserID: 4}, map[int64]bool{}},
		// Book 102 is reader's private hidden personal-shelf book, invisible to
		// administrators; book 103 is a public library-20 book administrators see.
		{"admin-nonowner", Viewer{UserID: 1, IsAdmin: true}, map[int64]bool{103: true, 104: true}},
	} {
		t.Run(test.name, func(t *testing.T) {
			queries := sqlc.New(f.db.Reader)
			for id := int64(101); id <= 104; id++ {
				for _, read := range bookVisibilityReads(ctx, queries, test.viewer, id, f.files[id]) {
					got, err := read.read()
					if err != nil || got != test.visible[id] {
						t.Errorf("%s book %d visible=%v err=%v", read.name, id, got, err)
					}
				}
			}
			page, err := f.service.ListBooks(ctx, test.viewer, BookFilters{}, PageOptions{})
			if err != nil || len(page.Items) != len(test.visible) {
				t.Fatalf("list=%v err=%v", page, err)
			}
			count, err := f.service.CountBooks(ctx, test.viewer)
			if err != nil || count != int64(len(test.visible)) {
				t.Fatalf("count=%d err=%v", count, err)
			}
		})
	}
	if _, err := f.service.GetBook(ctx, Viewer{}, 103); err == nil {
		t.Fatal("anonymous viewer read public book")
	}
}

func TestVisibilityMappingAndRetiredToggle(t *testing.T) {
	f := newCatalogFixture(t)
	ctx := context.Background()
	reader := Viewer{UserID: 2}
	admin := Viewer{UserID: 1, IsAdmin: true}

	// Public-library books are internally 'library' but exposed as "public".
	legacy, err := f.service.GetBook(ctx, reader, 101)
	if err != nil || legacy.Visibility != "public" || legacy.OwnerID != nil || legacy.CanManageVisibility {
		t.Fatalf("public book=%+v err=%v", legacy, err)
	}
	for _, visibility := range []string{"", "library", "PUBLIC"} {
		if _, err := f.service.SetVisibility(ctx, reader, 101, visibility); !errors.Is(err, ErrInvalid) {
			t.Fatalf("invalid visibility %q: %v", visibility, err)
		}
	}
	// A public-library book cannot become private through the toggle.
	if _, err := f.service.SetVisibility(ctx, admin, 101, "private"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("admin made public book private: %v", err)
	}
	// Readers cannot rename a public book's visibility; editors and admins can.
	if _, err := f.service.SetVisibility(ctx, reader, 101, "public"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("reader toggled public book: %v", err)
	}
	claimed, err := f.service.SetVisibility(ctx, admin, 101, "public")
	if err != nil || claimed.OwnerID == nil || *claimed.OwnerID != admin.UserID || claimed.Visibility != "public" ||
		claimed.CanManageVisibility {
		t.Fatalf("admin claim=%+v err=%v", claimed, err)
	}

	// Personal books are always private and only their owner may see them.
	personal, err := f.service.EnsurePersonalLibrary(ctx, reader.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Writer.Exec(`INSERT INTO books (id,library_id,title,sort_title,owner_id,visibility,added_by,created_at,updated_at)
		VALUES (150,?, 'Mine','mine',2,'private',2,1,1)`, personal); err != nil {
		t.Fatal(err)
	}
	book, err := f.service.GetBook(ctx, reader, 150)
	if err != nil || book.Visibility != "private" {
		t.Fatalf("personal book=%+v err=%v", book, err)
	}
	if _, err := f.service.SetVisibility(ctx, reader, 150, "public"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("personal book published through toggle: %v", err)
	}
	if got, err := f.service.SetVisibility(ctx, reader, 150, "private"); err != nil || got.Visibility != "private" {
		t.Fatalf("personal private no-op=%+v err=%v", got, err)
	}
	for _, viewer := range []Viewer{admin, {UserID: 3}} {
		if _, err := f.service.GetBook(ctx, viewer, 150); !errors.Is(err, ErrNotFound) {
			t.Fatalf("viewer %d read personal book: %v", viewer.UserID, err)
		}
	}
}

func TestAdminClaimsOwnerlessBook(t *testing.T) {
	f := newCatalogFixture(t)
	ctx := context.Background()
	admin := Viewer{UserID: 1, IsAdmin: true}
	reader := Viewer{UserID: 2}

	legacy, err := f.service.GetBook(ctx, admin, 101)
	if err != nil || legacy.OwnerID != nil || legacy.Visibility != "public" || legacy.CanManageVisibility {
		t.Fatalf("admin legacy=%+v err=%v", legacy, err)
	}
	if _, err := f.service.SetVisibility(ctx, reader, 101, "public"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("reader claimed ownerless book: %v", err)
	}
	claimed, err := f.service.SetVisibility(ctx, admin, 101, "public")
	if err != nil || claimed.OwnerID == nil || *claimed.OwnerID != admin.UserID || claimed.Visibility != "public" {
		t.Fatalf("claimed=%+v err=%v", claimed, err)
	}
	if _, err := f.service.GetBook(ctx, reader, 101); err != nil {
		t.Fatalf("reader could not see public book: %v", err)
	}
	otherAdmin := Viewer{UserID: 3, IsAdmin: true}
	if _, err := f.service.SetVisibility(ctx, otherAdmin, 101, "private"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("other admin changed public book: %v", err)
	}
}

func TestConcurrentAdminClaimsHaveOneOwner(t *testing.T) {
	f := newCatalogFixture(t)
	ctx := context.Background()
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, id := range []int64{1, 3} {
		go func() {
			<-start
			_, err := f.service.SetVisibility(ctx, Viewer{UserID: id, IsAdmin: true}, 101, "public")
			results <- err
		}()
	}
	close(start)
	first, second := <-results, <-results
	if first != nil || second != nil {
		t.Fatalf("claims returned %v and %v", first, second)
	}
	book, err := f.service.GetBook(ctx, Viewer{UserID: 2}, 101)
	if err != nil || book.OwnerID == nil || (*book.OwnerID != 1 && *book.OwnerID != 3) || book.Visibility != "public" {
		t.Fatalf("claimed book=%+v err=%v", book, err)
	}
}
