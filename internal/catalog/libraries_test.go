package catalog

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"
)

func TestLibraryCRUDAndDefaultGuard(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	admin := Viewer{UserID: 1, IsAdmin: true}
	reader := Viewer{UserID: 2}
	library, err := fixture.service.CreateLibrary(ctx, admin, " Comics ", "comics")
	if err != nil || library.Name != "Comics" || library.Slug != "comics" {
		t.Fatalf("create library = %+v, %v", library, err)
	}
	for _, test := range []struct {
		name string
		slug string
		want error
	}{
		{"comics", "other", ErrConflict},
		{"Other", "comics", ErrConflict},
		{"", "valid", ErrInvalid},
		{"Other", "../escape", ErrInvalid},
		{"Other", "UPPER", ErrInvalid},
	} {
		if _, err := fixture.service.CreateLibrary(ctx, admin, test.name, test.slug); !errors.Is(err, test.want) {
			t.Errorf("create %q / %q error = %v, want %v", test.name, test.slug, err, test.want)
		}
	}
	if _, err := fixture.service.CreateLibrary(ctx, reader, "Forbidden", "forbidden"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-admin create = %v", err)
	}
	renamed := "Graphic Novels"
	updated, err := fixture.service.UpdateLibrary(ctx, admin, library.ID, LibraryPatch{Name: Optional[string]{Set: true, Value: &renamed}})
	if err != nil || updated.Name != renamed || updated.Slug != "comics" {
		t.Fatalf("update library = %+v, %v", updated, err)
	}
	duplicate := "main"
	if _, err := fixture.service.UpdateLibrary(ctx, admin, library.ID, LibraryPatch{Slug: Optional[string]{Set: true, Value: &duplicate}}); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate slug = %v", err)
	}
	if _, err := fixture.service.UpdateLibrary(ctx, admin, library.ID, LibraryPatch{Name: Optional[string]{Set: true}}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("null name = %v", err)
	}
	if err := fixture.service.DeleteLibrary(ctx, admin, 10); !errors.Is(err, ErrConflict) {
		t.Fatalf("delete nonempty library = %v", err)
	}
	if _, err := fixture.db.Writer.ExecContext(ctx, `INSERT INTO server_settings (key, value, updated_at) VALUES ('default_library_id', '30', 1)`); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.DeleteLibrary(ctx, admin, 30); !errors.Is(err, ErrConflict) {
		t.Fatalf("delete default library = %v", err)
	}
	if _, err := fixture.db.Writer.ExecContext(ctx, `UPDATE server_settings SET value = 'null' WHERE key = 'default_library_id'`); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.DeleteLibrary(ctx, admin, 30); err != nil {
		t.Fatalf("delete empty library = %v", err)
	}
	if err := fixture.service.DeleteLibrary(ctx, admin, library.ID); err != nil {
		t.Fatalf("delete created library = %v", err)
	}
	if err := fixture.service.DeleteLibrary(ctx, admin, library.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete missing library = %v", err)
	}
}

func TestDeleteLibraryTransfersAllBooksAndDefaultAtomically(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	admin := Viewer{UserID: 1, IsAdmin: true}
	for _, statement := range []string{
		`INSERT INTO server_settings (key, value, updated_at) VALUES ('default_library_id', '10', 1)`,
		`UPDATE books SET visibility = 'private', owner_id = 2 WHERE id = 104`,
		`INSERT INTO import_jobs (id, source, library_id, original_name, created_at) VALUES (1, 'upload', 10, 'book.epub', 1)`,
		`CREATE TRIGGER reject_library_trash BEFORE UPDATE OF deleted_at ON libraries BEGIN SELECT RAISE(ABORT, 'test rollback'); END`,
	} {
		if _, err := fixture.db.Writer.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := fixture.service.DeleteLibrary(ctx, admin, 10, 20); err == nil {
		t.Fatal("expected injected deletion failure")
	}
	var sourceBooks int
	var setting string
	if err := fixture.db.Reader.QueryRowContext(ctx, `SELECT count(*) FROM books WHERE library_id = 10`).Scan(&sourceBooks); err != nil {
		t.Fatal(err)
	}
	if err := fixture.db.Reader.QueryRowContext(ctx, `SELECT value FROM server_settings WHERE key = 'default_library_id'`).Scan(&setting); err != nil {
		t.Fatal(err)
	}
	// Library 10 now holds only books 101 and 104; book 102 lives on reader's
	// personal shelf and is not part of the source library.
	if sourceBooks != 2 || setting != "10" {
		t.Fatalf("failed deletion was not rolled back: books=%d default=%s", sourceBooks, setting)
	}
	if _, err := fixture.db.Writer.ExecContext(ctx, `DROP TRIGGER reject_library_trash`); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		viewer Viewer
		dest   int64
		want   error
	}{
		{Viewer{UserID: 2}, 20, ErrForbidden},
		{admin, 10, ErrInvalid},
		{admin, 0, ErrInvalid},
		{admin, 999, ErrNotFound},
	} {
		if err := fixture.service.DeleteLibrary(ctx, test.viewer, 10, test.dest); !errors.Is(err, test.want) {
			t.Fatalf("delete to %d = %v, want %v", test.dest, err, test.want)
		}
	}
	if err := fixture.service.DeleteLibrary(ctx, admin, 10, 20); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{101, 104} {
		var libraryID int64
		if err := fixture.db.Reader.QueryRowContext(ctx, `SELECT library_id FROM books WHERE id = ?`, id).Scan(&libraryID); err != nil || libraryID != 20 {
			t.Fatalf("book %d destination = %d, %v", id, libraryID, err)
		}
		var files int
		if err := fixture.db.Reader.QueryRowContext(ctx, `SELECT count(*) FROM book_files WHERE book_id = ?`, id).Scan(&files); err != nil || files == 0 {
			t.Fatalf("book %d lost files: %d, %v", id, files, err)
		}
	}
	var importLibrary int64
	if err := fixture.db.Reader.QueryRowContext(ctx, `SELECT library_id FROM import_jobs WHERE id = 1`).Scan(&importLibrary); err != nil || importLibrary != 20 {
		t.Fatalf("import destination = %d, %v", importLibrary, err)
	}
	if err := fixture.db.Reader.QueryRowContext(ctx, `SELECT value FROM server_settings WHERE key = 'default_library_id'`).Scan(&setting); err != nil || setting != "20" {
		t.Fatalf("default library = %s, %v", setting, err)
	}
	if _, err := fixture.service.GetBook(ctx, Viewer{UserID: 2}, 101); !errors.Is(err, ErrNotFound) {
		t.Fatalf("source access was copied to destination: %v", err)
	}
	if _, err := fixture.service.GetBook(ctx, Viewer{UserID: 2}, 104); err != nil {
		t.Fatalf("private book ownership was lost: %v", err)
	}
	if _, err := fixture.service.GetLibrary(ctx, admin, 10); !errors.Is(err, ErrNotFound) {
		t.Fatalf("source library is still listed: %v", err)
	}
	var deletedAt sql.NullInt64
	if err := fixture.db.Reader.QueryRowContext(ctx, `SELECT deleted_at FROM libraries WHERE id = 10`).Scan(&deletedAt); err != nil {
		t.Fatalf("soft-deleted library row was removed: %v", err)
	}
	if want := fixture.service.now().UnixMilli(); !deletedAt.Valid || deletedAt.Int64 != want {
		t.Fatalf("source library deleted_at = %+v, want %d", deletedAt, want)
	}
}

func TestDeleteLibraryNeverDeletesLastLibrary(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	admin := Viewer{UserID: 1, IsAdmin: true}
	if err := fixture.service.DeleteLibrary(ctx, admin, 10, 30); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.DeleteLibrary(ctx, admin, 20, 30); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.DeleteLibrary(ctx, admin, 30); !errors.Is(err, ErrConflict) {
		t.Fatalf("delete last populated library = %v", err)
	}
	if _, err := fixture.db.Writer.ExecContext(ctx, `DELETE FROM books`); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.DeleteLibrary(ctx, admin, 30); !errors.Is(err, ErrConflict) {
		t.Fatalf("delete last empty library = %v", err)
	}
	if _, err := fixture.service.GetLibrary(ctx, admin, 30); err != nil {
		t.Fatalf("last library was removed: %v", err)
	}
}
func TestAccessAndHideChangesAffectVisibility(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	admin := Viewer{UserID: 1, IsAdmin: true}
	reader := Viewer{UserID: 2}
	readerUnlocked := Viewer{UserID: 2, PrivateShelfUnlocked: true}
	other := Viewer{UserID: 3}
	if _, err := fixture.service.GetBook(ctx, reader, 103); !errors.Is(err, ErrNotFound) {
		t.Fatalf("reader sees private book before grant: %v", err)
	}
	for range 2 {
		if err := fixture.service.SetAccess(ctx, admin, 20, 2, true); err != nil {
			t.Fatalf("grant access: %v", err)
		}
	}
	if _, err := fixture.service.GetBook(ctx, reader, 103); err != nil {
		t.Fatalf("reader cannot see granted book: %v", err)
	}

	// Only personal-shelf books may be hidden.
	personal, err := fixture.service.EnsurePersonalLibrary(ctx, reader.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.db.Writer.Exec(`INSERT INTO books (id,library_id,title,sort_title,owner_id,visibility,created_at,updated_at)
		VALUES (150,?, 'Mine','mine',2,'private',1,1)`, personal); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := fixture.service.SetHidden(ctx, reader, 150, true); err != nil {
			t.Fatalf("hide personal book: %v", err)
		}
	}
	if _, err := fixture.service.GetBook(ctx, reader, 150); !errors.Is(err, ErrNotFound) {
		t.Fatalf("reader sees hidden personal book: %v", err)
	}
	hidden, err := fixture.service.ListHiddenBooks(ctx, readerUnlocked, PageOptions{})
	// Reader's personal shelf also carries the fixture's hidden book 102, so the
	// list contains 150 plus that pre-existing hidden row.
	var hidden150 *HiddenBook
	if err == nil {
		for index := range hidden.Items {
			if hidden.Items[index].ID == 150 {
				hidden150 = &hidden.Items[index]
			}
		}
	}
	if err != nil || len(hidden.Items) != 2 || hidden150 == nil ||
		!hidden150.HiddenAt.Equal(time.UnixMilli(123456789).UTC()) {
		t.Fatalf("hidden books = %+v, %v", hidden, err)
	}
	if _, err := fixture.service.GetBook(ctx, other, 150); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another user read personal book: %v", err)
	}
	// A locked viewer cannot unhide a hidden book by ID.
	if err := fixture.service.SetHidden(ctx, reader, 150, false); !errors.Is(err, ErrNotFound) {
		t.Fatalf("locked unhide = %v", err)
	}
	var hiddenRows int
	if err := fixture.db.Reader.QueryRowContext(ctx, `SELECT count(*) FROM book_hidden WHERE book_id = 150`).Scan(&hiddenRows); err != nil || hiddenRows != 1 {
		t.Fatalf("locked unhide removed hidden row: %d, %v", hiddenRows, err)
	}
	for range 2 {
		if err := fixture.service.SetHidden(ctx, readerUnlocked, 150, false); err != nil {
			t.Fatalf("unhide personal book: %v", err)
		}
	}
	if _, err := fixture.service.GetBook(ctx, reader, 150); err != nil {
		t.Fatalf("reader cannot see unhidden personal book: %v", err)
	}
	if err := fixture.service.SetHidden(ctx, reader, 103, true); !errors.Is(err, ErrForbidden) {
		t.Fatalf("hid public library book: %v", err)
	}
	if _, err := fixture.service.GetBook(ctx, admin, 150); !errors.Is(err, ErrNotFound) {
		t.Fatalf("admin bypassed personal shelf: %v", err)
	}
	if err := fixture.service.DeleteBook(ctx, admin, 150); !errors.Is(err, ErrNotFound) {
		t.Fatalf("admin deleted personal book: %v", err)
	}
	title := "Forbidden"
	if _, err := fixture.service.UpdateBook(ctx, admin, 150, BookPatch{Title: Optional[string]{Set: true, Value: &title}}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("admin edited personal book: %v", err)
	}
	for range 2 {
		if err := fixture.service.RemoveAccess(ctx, admin, 20, 2); err != nil {
			t.Fatalf("revoke access: %v", err)
		}
	}
	if _, err := fixture.service.GetBook(ctx, reader, 103); !errors.Is(err, ErrNotFound) {
		t.Fatalf("reader sees revoked book: %v", err)
	}
	if err := fixture.service.SetHidden(ctx, reader, 103, true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("hide invisible book = %v", err)
	}
	if err := fixture.service.SetAccess(ctx, reader, 10, 3, true); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-admin grant = %v", err)
	}
	for _, operation := range []func() error{
		func() error { return fixture.service.SetAccess(ctx, admin, 999, 2, true) },
		func() error { return fixture.service.SetAccess(ctx, admin, 10, 999, true) },
		func() error { return fixture.service.SetHidden(ctx, admin, 999, true) },
		func() error { return fixture.service.SetHidden(ctx, admin, 999, false) },
	} {
		if err := operation(); !errors.Is(err, ErrNotFound) {
			t.Fatalf("missing resource operation = %v", err)
		}
	}
	if err := fixture.service.SetAccess(ctx, admin, 10, 1, true); !errors.Is(err, ErrInvalid) {
		t.Fatalf("grant to admin = %v", err)
	}
}

func TestListHiddenBooksRequiresUnlockedViewer(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	if _, err := fixture.service.ListHiddenBooks(ctx, Viewer{UserID: 2}, PageOptions{}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("locked hidden list = %v", err)
	}
	if _, err := fixture.service.ListHiddenBooks(ctx, Viewer{UserID: 2, PrivateShelfUnlocked: true}, PageOptions{}); err != nil {
		t.Fatalf("unlocked hidden list = %v", err)
	}
}

func TestLibraryMembershipRolesAndOwnerInvariant(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	admin := Viewer{UserID: 1, IsAdmin: true}
	other := Viewer{UserID: 3}
	ungranted := Viewer{UserID: 4}
	if err := fixture.service.SetMemberRole(ctx, admin, 10, 4, LibraryRoleOwner); err != nil {
		t.Fatalf("assign owner: %v", err)
	}
	if err := fixture.service.SetMemberRole(ctx, admin, 10, 3, LibraryRoleEditor); err != nil {
		t.Fatalf("assign editor: %v", err)
	}
	if err := fixture.service.SetMemberRole(ctx, admin, 10, 2, LibraryRoleReader); err != nil {
		t.Fatalf("assign reader: %v", err)
	}
	page, err := fixture.service.ListAccess(ctx, admin, 10, PageOptions{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	roles := make(map[int64]string, len(page.Items))
	for _, item := range page.Items {
		roles[item.UserID] = item.Role
	}
	if roles[2] != "reader" || roles[3] != "editor" || roles[4] != "owner" {
		t.Fatalf("initial roles = %v", roles)
	}
	// Assigning a new owner demotes the previous owner to editor in one transaction.
	if err := fixture.service.SetMemberRole(ctx, admin, 10, 3, LibraryRoleOwner); err != nil {
		t.Fatalf("replace owner: %v", err)
	}
	var owners int
	var previous string
	if err := fixture.db.Reader.QueryRowContext(ctx,
		`SELECT count(*) FROM library_access WHERE library_id = 10 AND role = 'owner'`).Scan(&owners); err != nil {
		t.Fatal(err)
	}
	if err := fixture.db.Reader.QueryRowContext(ctx,
		`SELECT role FROM library_access WHERE library_id = 10 AND user_id = 4`).Scan(&previous); err != nil {
		t.Fatal(err)
	}
	if owners != 1 || previous != "editor" {
		t.Fatalf("owner invariant: owners=%d previous=%s", owners, previous)
	}
	// An owner may manage editor and reader memberships.
	if err := fixture.service.SetMemberRole(ctx, other, 10, 2, LibraryRoleEditor); err != nil {
		t.Fatalf("owner assigns editor: %v", err)
	}
	if err := fixture.service.SetMemberRole(ctx, other, 10, 4, LibraryRoleReader); err != nil {
		t.Fatalf("owner assigns reader: %v", err)
	}
	// An owner cannot assign or remove the owner role.
	if err := fixture.service.SetMemberRole(ctx, other, 10, 4, LibraryRoleOwner); !errors.Is(err, ErrForbidden) {
		t.Fatalf("owner assigns owner = %v", err)
	}
	if err := fixture.service.RemoveAccess(ctx, other, 10, 3); !errors.Is(err, ErrForbidden) {
		t.Fatalf("owner removes owner = %v", err)
	}
	if err := fixture.service.RemoveAccess(ctx, other, 10, 2); err != nil {
		t.Fatalf("owner removes editor: %v", err)
	}
	// Membership listing requires owner rank; a mere editor is forbidden.
	if _, err := fixture.service.ListAccess(ctx, ungranted, 10, PageOptions{}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("editor lists members = %v", err)
	}
	if _, err := fixture.service.ListAccess(ctx, Viewer{UserID: 4}, 20, PageOptions{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("non-member lists members = %v", err)
	}
	// Administrators cannot grant membership to another administrator.
	if err := fixture.service.SetMemberRole(ctx, admin, 10, 1, LibraryRoleReader); !errors.Is(err, ErrInvalid) {
		t.Fatalf("admin member = %v", err)
	}
	if err := fixture.service.SetMemberRole(ctx, admin, 10, 4, LibraryRole("bogus")); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid role = %v", err)
	}
	// Administrators can leave a public library ownerless and keep managing it.
	if err := fixture.service.RemoveAccess(ctx, admin, 10, 3); err != nil {
		t.Fatalf("remove owner: %v", err)
	}
	if err := fixture.db.Reader.QueryRowContext(ctx,
		`SELECT count(*) FROM library_access WHERE library_id = 10 AND role = 'owner'`).Scan(&owners); err != nil || owners != 0 {
		t.Fatalf("ownerless count = %d, %v", owners, err)
	}
	if err := fixture.service.SetMemberRole(ctx, admin, 10, 4, LibraryRoleReader); err != nil {
		t.Fatalf("admin manages ownerless library: %v", err)
	}
}

func TestPersonalLibrariesRejectMembershipAndAdminCRUD(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	admin := Viewer{UserID: 1, IsAdmin: true}
	reader := Viewer{UserID: 2}
	personalID, err := fixture.service.EnsurePersonalLibrary(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	again, err := fixture.service.EnsurePersonalLibrary(ctx, 2)
	if err != nil || again != personalID {
		t.Fatalf("personal library provisioning is not idempotent: %d, %v", again, err)
	}
	var role string
	if err := fixture.db.Reader.QueryRowContext(ctx,
		`SELECT role FROM library_access WHERE library_id = ? AND user_id = 2`, personalID).Scan(&role); err != nil || role != "owner" {
		t.Fatalf("personal owner access = %s, %v", role, err)
	}
	name := "Renamed"
	for _, test := range []struct {
		name string
		run  func() error
	}{
		{"update", func() error {
			_, err := fixture.service.UpdateLibrary(ctx, admin, personalID, LibraryPatch{Name: Optional[string]{Set: true, Value: &name}})
			return err
		}},
		{"delete", func() error { return fixture.service.DeleteLibrary(ctx, admin, personalID) }},
		{"list access", func() error {
			_, err := fixture.service.ListAccess(ctx, admin, personalID, PageOptions{})
			return err
		}},
		{"set access", func() error { return fixture.service.SetMemberRole(ctx, admin, personalID, 3, LibraryRoleReader) }},
		{"remove access", func() error { return fixture.service.RemoveAccess(ctx, admin, personalID, 3) }},
		{"owner members", func() error {
			_, err := fixture.service.ListAccess(ctx, reader, personalID, PageOptions{})
			return err
		}},
		{"owner set member", func() error { return fixture.service.SetMemberRole(ctx, reader, personalID, 3, LibraryRoleReader) }},
	} {
		if err := test.run(); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s personal library = %v, want not found", test.name, err)
		}
	}
	// The provisioning admin's own personal library is visible to them but still
	// cannot be changed through the admin CRUD endpoints.
	adminPersonal, err := fixture.service.EnsurePersonalLibrary(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.service.UpdateLibrary(ctx, admin, adminPersonal, LibraryPatch{Name: Optional[string]{Set: true, Value: &name}}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("admin updates own personal library = %v", err)
	}
	if err := fixture.service.DeleteLibrary(ctx, admin, adminPersonal); !errors.Is(err, ErrNotFound) {
		t.Fatalf("admin deletes own personal library = %v", err)
	}
	// Admin listing hides other users' personal libraries.
	adminPage, err := fixture.service.ListLibraries(ctx, admin, PageOptions{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range adminPage.Items {
		if item.ID == personalID {
			t.Fatalf("admin list exposes another user's personal library: %+v", item)
		}
	}
	// The personal owner still sees their own library.
	readerPage, err := fixture.service.ListLibraries(ctx, reader, PageOptions{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range readerPage.Items {
		if item.ID == personalID {
			found = true
		}
	}
	if !found {
		t.Fatal("personal owner cannot list their own library")
	}
}
