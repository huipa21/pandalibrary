package catalog

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
)

type publicationCall struct {
	viewer Viewer
	bookID int64
}

type fakePublicationRequester struct {
	mu      sync.Mutex
	request PublicationRequest
	err     error
	calls   []publicationCall
}

func (f *fakePublicationRequester) RequestPublication(_ context.Context, viewer Viewer, bookID int64) (PublicationRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, publicationCall{viewer: viewer, bookID: bookID})
	request := f.request
	request.BookID = bookID
	return request, f.err
}

func (f *fakePublicationRequester) recorded() []publicationCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]publicationCall(nil), f.calls...)
}

func TestCopyBookPublicToPersonalCopiesRecordAndReusesFiles(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	reader := Viewer{UserID: 2, PrivateShelfUnlocked: true}
	stranger := Viewer{UserID: 3, PrivateShelfUnlocked: true}
	admin := Viewer{UserID: 1, IsAdmin: true}
	personal, err := fixture.service.EnsurePersonalLibrary(ctx, reader.UserID)
	if err != nil {
		t.Fatal(err)
	}
	strangerPersonal, err := fixture.service.EnsurePersonalLibrary(ctx, stranger.UserID)
	if err != nil {
		t.Fatal(err)
	}
	adminPersonal, err := fixture.service.EnsurePersonalLibrary(ctx, admin.UserID)
	if err != nil {
		t.Fatal(err)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := fixture.db.Writer.ExecContext(ctx, query, args...); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}

	// A signed-in reader who did not upload the public book may still copy it:
	// copying only adds a record and never removes the public source.
	outcome, err := fixture.service.CopyBook(ctx, stranger, 101)
	if err != nil || outcome.Status != "copied" || outcome.Submission != nil || outcome.Book == nil {
		t.Fatalf("public -> personal = %+v, %v", outcome, err)
	}
	copied := outcome.Book
	if copied.ID == 101 || copied.LibraryID != strangerPersonal || copied.Visibility != "private" ||
		copied.OwnerID == nil || *copied.OwnerID != stranger.UserID || !copied.CanCopy {
		t.Fatalf("copied book = %+v", copied)
	}
	assertCount(t, fixture.db.Reader, `SELECT count(*) FROM books WHERE id = 101 AND library_id = 10`, 1)
	assertCount(t, fixture.db.Reader, `SELECT count(*) FROM book_files WHERE book_id = 101 AND id = 201`, 1)
	var sourceSHA, copiedSHA string
	if err := fixture.db.Reader.QueryRowContext(ctx,
		`SELECT sha256 FROM book_files WHERE book_id = 101 AND deleted_at IS NULL AND blob_purged_at IS NULL`).
		Scan(&sourceSHA); err != nil {
		t.Fatal(err)
	}
	if err := fixture.db.Reader.QueryRowContext(ctx,
		`SELECT sha256 FROM book_files WHERE book_id = ? AND deleted_at IS NULL AND blob_purged_at IS NULL`, copied.ID).
		Scan(&copiedSHA); err != nil {
		t.Fatal(err)
	}
	if copiedSHA != sourceSHA {
		t.Fatalf("copied file sha = %q, want %q", copiedSHA, sourceSHA)
	}
	assertCount(t, fixture.db.Reader, `SELECT count(*) FROM books WHERE id = 101 AND series_id = 1 AND series_index = 1`, 1)
	var authors, tags, identifiers, fieldSources int
	if err := fixture.db.Reader.QueryRowContext(ctx, `
SELECT (SELECT count(*) FROM book_authors WHERE book_id = ?),
       (SELECT count(*) FROM book_tags WHERE book_id = ?),
       (SELECT count(*) FROM book_identifiers WHERE book_id = ?),
       (SELECT count(*) FROM book_field_sources WHERE book_id = ?)`,
		copied.ID, copied.ID, copied.ID, copied.ID).Scan(&authors, &tags, &identifiers, &fieldSources); err != nil {
		t.Fatal(err)
	}
	if authors != 1 || tags != 1 || identifiers != 1 || fieldSources != 1 {
		t.Fatalf("copied associations = authors %d, tags %d, identifiers %d, field sources %d", authors, tags, identifiers, fieldSources)
	}
	var indexed int
	if err := fixture.db.Reader.QueryRowContext(ctx,
		`SELECT count(*) FROM books_fts WHERE rowid = ?`, copied.ID).Scan(&indexed); err != nil || indexed != 1 {
		t.Fatalf("copied book index rows = %d, %v", indexed, err)
	}

	// A second copy of the same file is idempotent: the shelf reports the book it
	// already holds instead of creating a duplicate row.
	again, err := fixture.service.CopyBook(ctx, stranger, 101)
	if err != nil || again.Status != "exists" || again.BookID != copied.ID || again.Book != nil || again.Submission != nil {
		t.Fatalf("duplicate copy = %+v, %v", again, err)
	}
	assertCount(t, fixture.db.Reader, `SELECT count(*) FROM books WHERE id = 101 AND library_id = 10`, 1)
	var sameFileBooks int
	if err := fixture.db.Reader.QueryRowContext(ctx, `
SELECT count(*) FROM book_files f JOIN books b ON b.id = f.book_id
WHERE f.sha256 = ? AND f.deleted_at IS NULL AND b.library_id = ?`, sourceSHA, strangerPersonal).Scan(&sameFileBooks); err != nil {
		t.Fatal(err)
	}
	if sameFileBooks != 1 {
		t.Fatalf("copies holding the same file = %d, want 1", sameFileBooks)
	}

	// The uploader copies into their own pre-existing personal library.
	ownerOutcome, err := fixture.service.CopyBook(ctx, reader, 101)
	if err != nil || ownerOutcome.Status != "copied" || ownerOutcome.Book == nil || ownerOutcome.Book.LibraryID != personal {
		t.Fatalf("owner copy = %+v, %v", ownerOutcome, err)
	}

	// Administrators copy any public book, and the copy keeps its associations.
	adminOutcome, err := fixture.service.CopyBook(ctx, admin, 103)
	if err != nil || adminOutcome.Status != "copied" || adminOutcome.Book == nil || adminOutcome.Book.LibraryID != adminPersonal {
		t.Fatalf("admin copy = %+v, %v", adminOutcome, err)
	}
	adminCopy := adminOutcome.Book
	if len(adminCopy.Authors) != 2 || len(adminCopy.Tags) != 2 || len(adminCopy.Identifiers) != 1 {
		t.Fatalf("admin copy associations = %+v", adminCopy)
	}

	// Copying never clears the source book's per-user hidden row.
	exec(`INSERT INTO books (id,library_id,title,sort_title,owner_id,visibility,added_by,created_at,updated_at)
		VALUES (150,?,'Hidden source','hidden source',?,'private',?,1,1)`, strangerPersonal, stranger.UserID, stranger.UserID)
	exec(`INSERT INTO book_hidden (user_id,book_id,hidden_by,created_at) VALUES (?,150,?,1)`, stranger.UserID, stranger.UserID)
	exec(`UPDATE books SET library_id = 10, visibility = 'library', owner_id = NULL WHERE id = 150`)
	hiddenOutcome, err := fixture.service.CopyBook(ctx, admin, 150)
	if err != nil || hiddenOutcome.Status != "copied" || hiddenOutcome.Book == nil || hiddenOutcome.Book.LibraryID != adminPersonal {
		t.Fatalf("hidden copy = %+v, %v", hiddenOutcome, err)
	}
	assertCount(t, fixture.db.Reader, `SELECT count(*) FROM book_hidden WHERE book_id = 150`, 1)
	assertCount(t, fixture.db.Reader, `SELECT count(*) FROM books WHERE id = 150 AND library_id = 10`, 1)
}

func TestCopyBookPrivateRequestsPublicationWithoutChangingSource(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	owner := Viewer{UserID: 2, PrivateShelfUnlocked: true}
	personal, err := fixture.service.EnsurePersonalLibrary(ctx, owner.UserID)
	if err != nil {
		t.Fatal(err)
	}
	requester := &fakePublicationRequester{request: PublicationRequest{
		ID: 7, Status: "pending_review", Title: "Mine",
	}}
	fixture.service.SetPublicationRequester(requester)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := fixture.db.Writer.ExecContext(ctx, query, args...); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	const fileHash = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	exec(`INSERT INTO books (id,library_id,title,sort_title,owner_id,visibility,added_by,created_at,updated_at)
		VALUES (150,?,'Mine','mine',?,'private',?,1,1)`, personal, owner.UserID, owner.UserID)
	exec(`INSERT INTO book_files (id,book_id,sha256,format,size_bytes,original_filename,created_at)
		VALUES (251,150,?,'epub',10,'mine.epub',1)`, fileHash)
	exec(`INSERT INTO book_hidden (user_id,book_id,hidden_by,created_at) VALUES (?,150,?,1)`, owner.UserID, owner.UserID)

	outcome, err := fixture.service.CopyBook(ctx, owner, 150)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Status != "pending_review" || outcome.Submission == nil || outcome.Book == nil {
		t.Fatalf("private publication = %+v", outcome)
	}
	want := PublicationRequest{ID: 7, BookID: 150, Status: "pending_review", Title: "Mine"}
	if *outcome.Submission != want {
		t.Fatalf("submission = %+v, want %+v", *outcome.Submission, want)
	}
	if outcome.Book.ID != 150 || outcome.Book.LibraryID != personal || !outcome.Book.CanCopy {
		t.Fatalf("source book = %+v", outcome.Book)
	}
	calls := requester.recorded()
	if len(calls) != 1 || calls[0].viewer != owner || calls[0].bookID != 150 {
		t.Fatalf("requester calls = %+v", calls)
	}
	var libraryID, addedBy int64
	if err := fixture.db.Reader.QueryRowContext(ctx, `SELECT library_id, added_by FROM books WHERE id = 150`).Scan(&libraryID, &addedBy); err != nil ||
		libraryID != personal || addedBy != owner.UserID {
		t.Fatalf("source changed = %d, %d, %v", libraryID, addedBy, err)
	}
	assertCount(t, fixture.db.Reader, `SELECT count(*) FROM book_hidden WHERE book_id = 150`, 1)
	assertCount(t, fixture.db.Reader, `SELECT count(*) FROM book_files WHERE book_id = 150`, 1)

	// The hidden source is invisible while the private shelf is locked.
	if _, err := fixture.service.CopyBook(ctx, Viewer{UserID: owner.UserID}, 150); !errors.Is(err, ErrNotFound) {
		t.Fatalf("locked publication = %v", err)
	}
	if len(requester.recorded()) != 1 {
		t.Fatalf("requester called for invisible book: %+v", requester.recorded())
	}
}

func TestCopyBookPrivateRequiresUploaderAndRequester(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	owner := Viewer{UserID: 2, PrivateShelfUnlocked: true}
	personal, err := fixture.service.EnsurePersonalLibrary(ctx, owner.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.db.Writer.ExecContext(ctx, `
		INSERT INTO books (id,library_id,title,sort_title,owner_id,visibility,created_at,updated_at)
		VALUES (150,?,'Mine','mine',?,'private',1,1)`, personal, owner.UserID); err != nil {
		t.Fatal(err)
	}
	requester := &fakePublicationRequester{request: PublicationRequest{ID: 8, Status: "pending_review", Title: "Mine"}}
	fixture.service.SetPublicationRequester(requester)
	if _, err := fixture.service.CopyBook(ctx, owner, 150); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-uploader publication = %v", err)
	}
	if len(requester.recorded()) != 0 {
		t.Fatalf("requester called for non-uploader: %+v", requester.recorded())
	}
	if _, err := fixture.db.Writer.ExecContext(ctx, `UPDATE books SET added_by = ? WHERE id = 150`, owner.UserID); err != nil {
		t.Fatal(err)
	}

	fixture.service.SetPublicationRequester(nil)
	_, err = fixture.service.CopyBook(ctx, owner, 150)
	if err == nil || errors.Is(err, ErrInvalid) || errors.Is(err, ErrNotFound) ||
		errors.Is(err, ErrForbidden) || errors.Is(err, ErrConflict) || !strings.Contains(err.Error(), "requester") {
		t.Fatalf("missing requester = %v", err)
	}
	var libraryID int64
	if err := fixture.db.Reader.QueryRowContext(ctx, `SELECT library_id FROM books WHERE id = 150`).Scan(&libraryID); err != nil || libraryID != personal {
		t.Fatalf("missing requester changed source = %d, %v", libraryID, err)
	}

	requester.err = errors.New("approval service unavailable")
	fixture.service.SetPublicationRequester(requester)
	if _, err := fixture.service.CopyBook(ctx, owner, 150); err == nil || !strings.Contains(err.Error(), "approval service unavailable") {
		t.Fatalf("requester error = %v", err)
	}
	if len(requester.recorded()) != 1 {
		t.Fatalf("requester calls = %+v", requester.recorded())
	}
}

func TestCopyBookPrivateAdminPublishesWithoutReview(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	admin := Viewer{UserID: 1, IsAdmin: true, PrivateShelfUnlocked: true}
	personal, err := fixture.service.EnsurePersonalLibrary(ctx, admin.UserID)
	if err != nil {
		t.Fatal(err)
	}
	requester := &fakePublicationRequester{request: PublicationRequest{
		ID: 9, Status: "importing", Title: "Mine",
	}}
	fixture.service.SetPublicationRequester(requester)
	if _, err := fixture.db.Writer.ExecContext(ctx, `
		INSERT INTO books (id,library_id,title,sort_title,owner_id,visibility,added_by,created_at,updated_at)
		VALUES (152,?,'Mine','mine',?,'private',?,1,1)`, personal, admin.UserID, admin.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.db.Writer.ExecContext(ctx, `
		INSERT INTO book_files (id,book_id,sha256,format,size_bytes,original_filename,created_at)
		VALUES (252,152,?,'epub',10,'mine.epub',1)`, strings.Repeat("c", 64)); err != nil {
		t.Fatal(err)
	}

	outcome, err := fixture.service.CopyBook(ctx, admin, 152)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Status != "published" || outcome.Submission == nil || outcome.Book == nil ||
		outcome.Submission.Status != "importing" {
		t.Fatalf("admin publication = %+v", outcome)
	}
	if outcome.Book.ID != 152 || outcome.Book.LibraryID != personal {
		t.Fatalf("source book = %+v", outcome.Book)
	}
	calls := requester.recorded()
	if len(calls) != 1 || calls[0].viewer != admin || calls[0].bookID != 152 {
		t.Fatalf("requester calls = %+v", calls)
	}
}

func TestCopyBookRejectsTrashedAndInvalidIDs(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	admin := Viewer{UserID: 1, IsAdmin: true}
	if err := fixture.service.DeleteBook(ctx, admin, 101); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.service.CopyBook(ctx, admin, 101); !errors.Is(err, ErrNotFound) {
		t.Fatalf("copied trashed book = %v", err)
	}
	if _, err := fixture.service.CopyBook(ctx, Viewer{}, 104); !errors.Is(err, ErrInvalid) {
		t.Fatalf("anonymous copy = %v", err)
	}
	for _, bookID := range []int64{0, -1} {
		if _, err := fixture.service.CopyBook(ctx, admin, bookID); !errors.Is(err, ErrInvalid) {
			t.Fatalf("invalid book ID %d = %v", bookID, err)
		}
	}
	if _, err := fixture.service.CopyBook(ctx, admin, 999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing book = %v", err)
	}
}
