package catalog

import (
	"context"
	"errors"
	"testing"
)

func TestLibraryRoleResolution(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	admin := Viewer{UserID: 1, IsAdmin: true}
	reader := Viewer{UserID: 2}
	other := Viewer{UserID: 3}
	ungranted := Viewer{UserID: 4}

	if role, err := fixture.service.LibraryRole(ctx, admin, 10); err != nil || role != LibraryRoleOwner {
		t.Fatalf("admin role = %q, %v, want owner", role, err)
	}
	if role, err := fixture.service.LibraryRole(ctx, reader, 10); err != nil || role != LibraryRoleReader {
		t.Fatalf("reader role = %q, %v, want reader", role, err)
	}
	for _, viewer := range []Viewer{other, ungranted} {
		if _, err := fixture.service.LibraryRole(ctx, viewer, 10); !errors.Is(err, ErrNotFound) {
			t.Fatalf("ungranted role error = %v, want ErrNotFound", err)
		}
	}
	if _, err := fixture.service.LibraryRole(ctx, admin, 999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing library role error = %v, want ErrNotFound", err)
	}

	if err := fixture.service.RequireLibraryRole(ctx, reader, 10, LibraryRoleReader); err != nil {
		t.Fatalf("require reader = %v", err)
	}
	if err := fixture.service.RequireLibraryRole(ctx, reader, 10, LibraryRoleEditor); !errors.Is(err, ErrForbidden) {
		t.Fatalf("require editor = %v, want ErrForbidden", err)
	}
	if err := fixture.service.RequireLibraryRole(ctx, admin, 10, LibraryRoleOwner); err != nil {
		t.Fatalf("require admin owner = %v", err)
	}
	if err := fixture.service.RequireLibraryRole(ctx, reader, 10, LibraryRole("bogus")); !errors.Is(err, ErrInvalid) {
		t.Fatalf("require invalid minimum = %v, want ErrInvalid", err)
	}
}

func TestPersonalLibraryIsPrivateToItsOwner(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	admin := Viewer{UserID: 1, IsAdmin: true}
	owner := Viewer{UserID: 2}
	other := Viewer{UserID: 3}

	id, err := fixture.service.EnsurePersonalLibrary(ctx, owner.UserID)
	if err != nil {
		t.Fatal(err)
	}
	again, err := fixture.service.EnsurePersonalLibrary(ctx, owner.UserID)
	if err != nil || again != id {
		t.Fatalf("EnsurePersonalLibrary idempotence = (%d, %v), want %d", again, err, id)
	}
	if role, err := fixture.service.LibraryRole(ctx, owner, id); err != nil || role != LibraryRoleOwner {
		t.Fatalf("personal owner role = %q, %v", role, err)
	}
	for _, viewer := range []Viewer{admin, other} {
		if _, err := fixture.service.LibraryRole(ctx, viewer, id); !errors.Is(err, ErrNotFound) {
			t.Fatalf("personal library role for user %d = %v, want ErrNotFound", viewer.UserID, err)
		}
		if _, err := fixture.service.GetLibrary(ctx, viewer, id); !errors.Is(err, ErrNotFound) {
			t.Fatalf("GetLibrary for user %d = %v, want ErrNotFound", viewer.UserID, err)
		}
	}

	library, err := fixture.service.GetLibrary(ctx, owner, id)
	if err != nil {
		t.Fatal(err)
	}
	if library.Kind != "personal" || !library.Personal {
		t.Fatalf("personal library DTO = %+v", library)
	}

	adminPage, err := fixture.service.ListLibraries(ctx, admin, PageOptions{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range adminPage.Items {
		if item.ID == id {
			t.Fatalf("admin list exposed personal library %d", id)
		}
	}
	ownerPage, err := fixture.service.ListLibraries(ctx, owner, PageOptions{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range ownerPage.Items {
		if item.ID == id {
			found = item.Kind == "personal" && item.Personal
		}
	}
	if !found {
		t.Fatalf("owner list did not expose personal library %d: %+v", id, ownerPage.Items)
	}
}

func TestLibraryDTOPermissions(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	admin := Viewer{UserID: 1, IsAdmin: true}
	reader := Viewer{UserID: 2}
	owner := Viewer{UserID: 3}
	for _, statement := range []string{
		`UPDATE library_access SET role = 'editor' WHERE library_id = 10 AND user_id = 2`,
		`UPDATE library_access SET role = 'owner' WHERE library_id = 20 AND user_id = 3`,
	} {
		if _, err := fixture.db.Writer.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	check := func(name string, viewer Viewer, id int64, role string, manage, upload, purge bool) {
		t.Helper()
		library, err := fixture.service.GetLibrary(ctx, viewer, id)
		if err != nil {
			t.Fatalf("%s: GetLibrary(%d): %v", name, id, err)
		}
		if library.ViewerRole != role || library.CanManageMembers != manage ||
			library.CanUpload != upload || library.CanPurge != purge {
			t.Fatalf("%s library %d flags = role %q manage %t upload %t purge %t, want %q %t %t %t",
				name, id, library.ViewerRole, library.CanManageMembers, library.CanUpload, library.CanPurge,
				role, manage, upload, purge)
		}
	}
	check("admin", admin, 10, "owner", true, true, true)
	check("editor", reader, 10, "editor", false, true, false)
	check("reader", reader, 30, "reader", false, false, false)
	check("owner", owner, 20, "owner", true, true, true)

	// A library list carries the same flags as the detail endpoint.
	for _, viewer := range []Viewer{admin, reader, owner} {
		page, err := fixture.service.ListLibraries(ctx, viewer, PageOptions{Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range page.Items {
			detail, err := fixture.service.GetLibrary(ctx, viewer, item.ID)
			if err != nil {
				t.Fatalf("GetLibrary(%d): %v", item.ID, err)
			}
			if item.ViewerRole != detail.ViewerRole || item.CanManageMembers != detail.CanManageMembers ||
				item.CanUpload != detail.CanUpload || item.CanPurge != detail.CanPurge {
				t.Fatalf("library %d list flags %+v differ from detail %+v", item.ID, item, detail)
			}
		}
	}

	personalID, err := fixture.service.EnsurePersonalLibrary(ctx, reader.UserID)
	if err != nil {
		t.Fatal(err)
	}
	check("personal owner", reader, personalID, "owner", true, true, true)
	if _, err := fixture.service.GetLibrary(ctx, admin, personalID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("admin read personal library: %v", err)
	}
}

func TestBookDetailPermissions(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	admin := Viewer{UserID: 1, IsAdmin: true}
	reader := Viewer{UserID: 2}
	if _, err := fixture.db.Writer.ExecContext(ctx, `UPDATE books SET added_by = 2 WHERE id = 101`); err != nil {
		t.Fatal(err)
	}
	check := func(name string, viewer Viewer, id int64, edit, del, move, hide, hidden bool) {
		t.Helper()
		book, err := fixture.service.GetBook(ctx, viewer, id)
		if err != nil {
			t.Fatalf("%s: GetBook(%d): %v", name, id, err)
		}
		if book.CanEdit != edit || book.CanDelete != del || book.CanMove != move ||
			book.CanHide != hide || book.Hidden != hidden {
			t.Fatalf("%s book %d flags = edit %t delete %t move %t hide %t hidden %t, want %t %t %t %t %t",
				name, id, book.CanEdit, book.CanDelete, book.CanMove, book.CanHide, book.Hidden,
				edit, del, move, hide, hidden)
		}
	}
	// A plain reader who uploaded the book may move it but not edit or delete it.
	check("reader uploader", reader, 101, false, false, true, false, false)
	check("admin", admin, 101, true, true, true, false, false)
	if _, err := fixture.db.Writer.ExecContext(ctx, `UPDATE library_access SET role = 'editor' WHERE library_id = 10 AND user_id = 2`); err != nil {
		t.Fatal(err)
	}
	check("editor", reader, 101, true, true, true, false, false)

	// The personal owner gets every capability, and the hidden flag follows the
	// viewer's own book_hidden row.
	personalID, err := fixture.service.EnsurePersonalLibrary(ctx, reader.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.db.Writer.ExecContext(ctx, `INSERT INTO books (id,library_id,title,sort_title,owner_id,visibility,created_at,updated_at)
		VALUES (150,?,'Mine','mine',2,'private',1,1)`, personalID); err != nil {
		t.Fatal(err)
	}
	check("personal owner", reader, 150, true, true, true, true, false)
	if err := fixture.service.SetHidden(ctx, reader, 150, true); err != nil {
		t.Fatal(err)
	}
	unlocked := Viewer{UserID: 2, PrivateShelfUnlocked: true}
	hidden, err := fixture.service.GetBookIncludingHidden(ctx, unlocked, 150)
	if err != nil {
		t.Fatal(err)
	}
	if !hidden.Hidden || !hidden.CanHide {
		t.Fatalf("hidden detail flags = %+v", hidden)
	}
	if _, err := fixture.service.GetBook(ctx, reader, 150); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetBook on a hidden personal book = %v, want ErrNotFound", err)
	}
}
