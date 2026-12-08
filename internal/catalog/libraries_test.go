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
	if sourceBooks != 3 || setting != "10" {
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
	for _, id := range []int64{101, 102, 104} {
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
	for range 2 {
		if err := fixture.service.SetHidden(ctx, reader, 103, true); err != nil {
			t.Fatalf("hide book: %v", err)
		}
	}
	if _, err := fixture.service.GetBook(ctx, reader, 103); !errors.Is(err, ErrNotFound) {
		t.Fatalf("reader sees hidden book: %v", err)
	}
	hidden, err := fixture.service.ListHiddenBooks(ctx, reader, PageOptions{})
	if err != nil || len(hidden.Items) != 2 || hidden.Items[1].ID != 103 ||
		!hidden.Items[1].HiddenAt.Equal(time.UnixMilli(123456789).UTC()) {
		t.Fatalf("hidden books = %+v, %v", hidden, err)
	}
	if _, err := fixture.service.GetBook(ctx, other, 103); err != nil {
		t.Fatalf("another user's hide affected visibility: %v", err)
	}
	for range 2 {
		if err := fixture.service.SetHidden(ctx, reader, 103, false); err != nil {
			t.Fatalf("unhide book: %v", err)
		}
		if err := fixture.service.SetAccess(ctx, admin, 20, 2, false); err != nil {
			t.Fatalf("revoke access: %v", err)
		}
	}
	if _, err := fixture.service.GetBook(ctx, reader, 103); !errors.Is(err, ErrNotFound) {
		t.Fatalf("reader sees revoked book: %v", err)
	}
	if err := fixture.service.SetHidden(ctx, reader, 103, true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("hide invisible book = %v", err)
	}
	if err := fixture.service.SetHidden(ctx, reader, 103, false); err != nil {
		t.Fatalf("unhide invisible book = %v", err)
	}
	if _, err := fixture.service.GetBook(ctx, admin, 103); !errors.Is(err, ErrNotFound) {
		t.Fatalf("admin bypassed own hide list: %v", err)
	}
	if err := fixture.service.DeleteBook(ctx, admin, 103); !errors.Is(err, ErrNotFound) {
		t.Fatalf("admin deleted own hidden book: %v", err)
	}
	title := "Forbidden"
	if _, err := fixture.service.UpdateBook(ctx, admin, 103, BookPatch{Title: Optional[string]{Set: true, Value: &title}}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("admin edited own hidden book: %v", err)
	}
	adminHidden, err := fixture.service.ListHiddenBooks(ctx, admin, PageOptions{})
	if err != nil || len(adminHidden.Items) != 1 || adminHidden.Items[0].ID != 103 {
		t.Fatalf("admin hidden books = %+v, %v", adminHidden, err)
	}
	if err := fixture.service.SetHidden(ctx, admin, 103, false); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.service.GetBook(ctx, admin, 103); err != nil {
		t.Fatalf("admin cannot see unhidden book: %v", err)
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
