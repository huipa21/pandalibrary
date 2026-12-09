package catalog

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestMoveBookPermissionsHiddenCleanupAndConflict(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	admin := Viewer{UserID: 1, IsAdmin: true}
	owner := Viewer{UserID: 2, PrivateShelfUnlocked: true}
	stranger := Viewer{UserID: 3}
	personal, err := fixture.service.EnsurePersonalLibrary(ctx, owner.UserID)
	if err != nil {
		t.Fatal(err)
	}
	otherPersonal, err := fixture.service.EnsurePersonalLibrary(ctx, stranger.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.SetMemberRole(ctx, admin, 10, owner.UserID, LibraryRoleEditor); err != nil {
		t.Fatal(err)
	}
	const fileHash = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := fixture.db.Writer.ExecContext(ctx, query, args...); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	exec(`INSERT INTO books (id,library_id,title,sort_title,owner_id,visibility,added_by,created_at,updated_at)
		VALUES (150,?,'Mine','mine',2,'private',2,1,1)`, personal)
	exec(`INSERT INTO book_files (id,book_id,sha256,format,size_bytes,original_filename,created_at)
		VALUES (251,150,?,'epub',10,'mine.epub',1)`, fileHash)
	exec(`INSERT INTO book_hidden (user_id,book_id,hidden_by,created_at) VALUES (2,150,2,1)`)

	// A locked viewer cannot reach a hidden personal book by ID.
	if _, err := fixture.service.MoveBook(ctx, Viewer{UserID: 2}, 150, 10); !errors.Is(err, ErrNotFound) {
		t.Fatalf("locked move of hidden book = %v", err)
	}
	var lockedLibrary int64
	if err := fixture.db.Reader.QueryRowContext(ctx, `SELECT library_id FROM books WHERE id = 150`).Scan(&lockedLibrary); err != nil || lockedLibrary != personal {
		t.Fatalf("locked move changed source = %d, %v", lockedLibrary, err)
	}

	book, err := fixture.service.MoveBook(ctx, owner, 150, 10)
	if err != nil || book.LibraryID != 10 || book.Visibility != "public" || book.OwnerID != nil {
		t.Fatalf("personal -> public = %+v, %v", book, err)
	}
	var hidden int
	if err := fixture.db.Reader.QueryRowContext(ctx, `SELECT count(*) FROM book_hidden WHERE book_id = 150`).Scan(&hidden); err != nil || hidden != 0 {
		t.Fatalf("hidden rows after move = %d, %v", hidden, err)
	}
	var files int
	if err := fixture.db.Reader.QueryRowContext(ctx, `SELECT count(*) FROM book_files WHERE book_id = 150`).Scan(&files); err != nil || files != 1 {
		t.Fatalf("files after move = %d, %v", files, err)
	}

	book, err = fixture.service.MoveBook(ctx, owner, 150, personal)
	if err != nil || book.LibraryID != personal || book.Visibility != "private" || book.OwnerID == nil || *book.OwnerID != 2 {
		t.Fatalf("public -> personal = %+v, %v", book, err)
	}
	if _, err := fixture.service.MoveBook(ctx, owner, 150, otherPersonal); !errors.Is(err, ErrInvalid) {
		t.Fatalf("move to another personal shelf = %v", err)
	}
	if _, err := fixture.service.MoveBook(ctx, stranger, 150, otherPersonal); !errors.Is(err, ErrNotFound) {
		t.Fatalf("stranger moved personal book = %v", err)
	}

	// A duplicate file in the destination blocks the move without changing state.
	exec(`INSERT INTO books (id,library_id,title,sort_title,owner_id,visibility,added_by,created_at,updated_at)
		VALUES (151,?,'Copy','copy',2,'private',2,1,1)`, personal)
	exec(`INSERT INTO book_files (id,book_id,sha256,format,size_bytes,original_filename,created_at)
		VALUES (252,151,?,'epub',10,'copy.epub',1)`, fileHash)
	exec(`INSERT INTO book_hidden (user_id,book_id,hidden_by,created_at) VALUES (2,151,2,1)`)
	exec(`INSERT INTO books (id,library_id,title,sort_title,created_at,updated_at)
		VALUES (160,10,'Destination copy','destination copy',1,1)`)
	exec(`INSERT INTO book_files (id,book_id,sha256,format,size_bytes,original_filename,created_at)
		VALUES (260,160,?,'epub',10,'destination.epub',1)`, fileHash)
	if _, err := fixture.service.MoveBook(ctx, owner, 151, 10); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate move = %v", err)
	}
	var storedLibrary int64
	if err := fixture.db.Reader.QueryRowContext(ctx, `SELECT library_id FROM books WHERE id = 151`).Scan(&storedLibrary); err != nil || storedLibrary != personal {
		t.Fatalf("conflicted move changed source = %d, %v", storedLibrary, err)
	}
	if err := fixture.db.Reader.QueryRowContext(ctx, `SELECT count(*) FROM book_hidden WHERE book_id = 151`).Scan(&hidden); err != nil || hidden != 1 {
		t.Fatalf("conflicted move cleared hidden rows = %d, %v", hidden, err)
	}
}

func TestPublicToPersonalRequiresUploader(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	admin := Viewer{UserID: 1, IsAdmin: true}
	editor := Viewer{UserID: 2}
	personal, err := fixture.service.EnsurePersonalLibrary(ctx, editor.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.SetMemberRole(ctx, admin, 10, editor.UserID, LibraryRoleEditor); err != nil {
		t.Fatal(err)
	}
	// Book 101 has no uploader, so an editor cannot claim it.
	if _, err := fixture.service.MoveBook(ctx, editor, 101, personal); !errors.Is(err, ErrForbidden) {
		t.Fatalf("editor moved unowned upload = %v", err)
	}
	if _, err := fixture.db.Writer.ExecContext(ctx, `UPDATE books SET added_by = 2 WHERE id = 101`); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.service.MoveBook(ctx, editor, 101, personal); err != nil {
		t.Fatalf("uploader move = %v", err)
	}
	// Administrators may move any public book into their own personal shelf.
	adminPersonal, err := fixture.service.EnsurePersonalLibrary(ctx, admin.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.db.Writer.ExecContext(ctx, `UPDATE books SET added_by = 3 WHERE id = 104`); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.service.MoveBook(ctx, admin, 104, adminPersonal); err != nil {
		t.Fatalf("admin move = %v", err)
	}
}

func TestEditorMetadataWrites(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	admin := Viewer{UserID: 1, IsAdmin: true}
	reader := Viewer{UserID: 2}
	title := "Edited"
	patch := BookPatch{Title: Optional[string]{Set: true, Value: &title}}

	if _, err := fixture.service.UpdateBook(ctx, reader, 101, patch); !errors.Is(err, ErrForbidden) {
		t.Fatalf("reader updated book = %v", err)
	}
	if err := fixture.service.DeleteBook(ctx, reader, 101); !errors.Is(err, ErrForbidden) {
		t.Fatalf("reader deleted book = %v", err)
	}
	if _, err := fixture.service.SetDefaultFile(ctx, reader, 101, nil); !errors.Is(err, ErrForbidden) {
		t.Fatalf("reader set default file = %v", err)
	}
	if _, err := fixture.service.UpdateCover(ctx, reader, 101, "upload", nil); !errors.Is(err, ErrForbidden) {
		t.Fatalf("reader updated cover = %v", err)
	}

	if err := fixture.service.SetMemberRole(ctx, admin, 10, reader.UserID, LibraryRoleEditor); err != nil {
		t.Fatal(err)
	}
	book, err := fixture.service.UpdateBook(ctx, reader, 101, patch)
	if err != nil || book.Title != title {
		t.Fatalf("editor update = %+v, %v", book, err)
	}
	if _, err := fixture.service.SetDefaultFile(ctx, reader, 101, nil); err != nil {
		t.Fatalf("editor default file = %v", err)
	}

	personal, err := fixture.service.EnsurePersonalLibrary(ctx, 3)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.db.Writer.ExecContext(ctx, `INSERT INTO books (id,library_id,title,sort_title,owner_id,visibility,created_at,updated_at)
		VALUES (170,?,'Personal','personal',3,'private',1,1)`, personal); err != nil {
		t.Fatal(err)
	}
	owner := Viewer{UserID: 3}
	if updated, err := fixture.service.UpdateBook(ctx, owner, 170, patch); err != nil || updated.Title != title {
		t.Fatalf("personal owner update = %+v, %v", updated, err)
	}
	if _, err := fixture.service.UpdateBook(ctx, reader, 170, patch); !errors.Is(err, ErrNotFound) {
		t.Fatalf("editor wrote another user's personal book = %v", err)
	}
	if err := fixture.service.DeleteBook(ctx, reader, 170); !errors.Is(err, ErrNotFound) {
		t.Fatalf("editor deleted another user's personal book = %v", err)
	}
}

func TestMoveBookRejectsTrashedBook(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	admin := Viewer{UserID: 1, IsAdmin: true}
	if err := fixture.service.DeleteBook(ctx, admin, 101); err != nil {
		t.Fatal(err)
	}
	personal, err := fixture.service.EnsurePersonalLibrary(ctx, admin.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.service.MoveBook(ctx, admin, 101, personal); !errors.Is(err, ErrNotFound) {
		t.Fatalf("moved trashed book = %v", err)
	}
}

func TestMoveBookRejectsAnonymousAndInvalidIDs(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	if _, err := fixture.service.MoveBook(ctx, Viewer{}, 101, 10); !errors.Is(err, ErrInvalid) {
		t.Fatalf("anonymous move = %v", err)
	}
	if _, err := fixture.service.MoveBook(ctx, Viewer{UserID: 1, IsAdmin: true}, 0, 10); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid book ID = %v", err)
	}
	if _, err := fixture.service.MoveBook(ctx, Viewer{UserID: 1, IsAdmin: true}, 101, 0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid library ID = %v", err)
	}
	if _, err := fixture.service.MoveBook(ctx, Viewer{UserID: 1, IsAdmin: true}, 101, 10); !errors.Is(err, ErrInvalid) ||
		!strings.Contains(err.Error(), "destination") {
		t.Fatalf("same library move = %v", err)
	}
}
