package bookheap

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pandalibrary/internal/blobstore"
	"pandalibrary/internal/catalog"
	"pandalibrary/internal/db"
)

type pendingNotifierStub struct {
	calls       int
	itemID      int64
	submitterID int64
	title       string
	submitter   string
	err         error
}

func (n *pendingNotifierStub) SubmissionPending(_ context.Context, itemID, submitterID int64, title, submitter string) error {
	n.calls++
	n.itemID, n.submitterID, n.title, n.submitter = itemID, submitterID, title, submitter
	return n.err
}

func ptrString(value string) *string  { return &value }
func ptrInt(value int64) *int64       { return &value }
func ptrFloat(value float64) *float64 { return &value }

func seedPublicationUser(t *testing.T, f fixture) {
	t.Helper()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := f.db.Writer.Exec(query, args...); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	exec(`INSERT INTO users (id, username, display_name, password_hash, role, locale, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, 2, "publisher", "Publisher", "test", "user", "en", 1, 1)
	exec(`INSERT INTO libraries (id, name, slug, created_at, updated_at, kind, personal_owner_id)
VALUES (?, ?, ?, ?, ?, ?, ?)`, 2, "Publisher Library", "personal-2", 1, 1, "personal", 2)
	exec(`INSERT INTO series (id, name, created_at) VALUES (?, ?, ?)`, 1, "Private Series", 1)
	exec(`INSERT INTO authors (id, name, sort_name, created_at) VALUES (?, ?, ?, ?)`, 10, "Shared Author", "Author, Shared", 1)
	exec(`INSERT INTO tags (id, name, created_at) VALUES (?, ?, ?)`, 10, "Private Tag", 1)
}

func seedPublicationSource(t *testing.T, f fixture, bookID int64, sha string, size int64) {
	t.Helper()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := f.db.Writer.Exec(query, args...); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	exec(`INSERT INTO books (id, library_id, title, sort_title, subtitle, description, language, publisher,
published_date, page_count, series_id, series_index, series_total, cover_sha256, cover_source,
age_rating, content_rating, added_by, created_at, updated_at, owner_id, visibility)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		bookID, 2, "Private Book", "private book", "A subtitle", "Private description", "en", "Private Press",
		"2020-05", 123, 1, 2.5, 3, strings.Repeat("c", 64), "file", 12, "teen", 2, 111, 222, 2, "private")
	exec(`INSERT INTO book_authors (book_id, author_id, role, position) VALUES (?, ?, ?, ?)`, bookID, 10, "author", 0)
	exec(`INSERT INTO book_tags (book_id, tag_id) VALUES (?, ?)`, bookID, 10)
	exec(`INSERT INTO book_identifiers (book_id, scheme, value) VALUES (?, ?, ?)`, bookID, "isbn13", "9780000000001")
	exec(`INSERT INTO book_terms (book_id, kind, name, position) VALUES (?, ?, ?, ?)`, bookID, "genre", "Adventure", 0)
	exec(`INSERT INTO book_terms (book_id, kind, name, position) VALUES (?, ?, ?, ?)`, bookID, "mood", "Bright", 1)
	exec(`INSERT INTO book_ratings (book_id, provider, rating, rating_count) VALUES (?, ?, ?, ?)`, bookID, "douban", 4.5, 10)
	exec(`INSERT INTO book_field_sources (book_id, field, source, source_ref, chosen_by, chosen_at)
VALUES (?, ?, ?, ?, ?, ?)`, bookID, "title", "manual", "private-ref", 2, 333)
	exec(`INSERT INTO book_files (id, book_id, sha256, format, size_bytes, original_filename, koreader_md5, is_default, blank_page_count, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, 200, bookID, sha, "epub", size, "private-book.epub", strings.Repeat("a", 32), 1, nil, 1)
	exec(`INSERT INTO book_files (id, book_id, sha256, format, size_bytes, original_filename, koreader_md5, is_default, blank_page_count, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, 201, bookID, strings.Repeat("b", 64), "pdf", 20, "extra.pdf", nil, 0, 4, 1)
	exec(`INSERT INTO book_hidden (user_id, book_id, hidden_by, created_at) VALUES (?, ?, ?, ?)`, 2, bookID, 2, 1)
	exec(`INSERT INTO book_reviews (id, book_id, user_id, body, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		1, bookID, 2, "Private review", 1, 1)
}

func writePublicationBlob(t *testing.T, f fixture, sha, format string, data []byte) {
	t.Helper()
	rel, err := blobstore.BookPath(sha, format)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(filepath.Dir(f.heap), filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o640); err != nil {
		t.Fatal(err)
	}
}

func seedPublicationItem(t *testing.T, f fixture, itemID int64, sha string) {
	t.Helper()
	if _, err := f.db.Writer.Exec(`
INSERT INTO bookheap_items (id, rel_path, file_name, size_bytes, mtime_ns, sha256, format, title,
    authors, source, status, visibility, approval_state, added_by, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		itemID, fmt.Sprintf("%d.epub", itemID), fmt.Sprintf("%d.epub", itemID), 10, 1, sha, "epub", "Heap Title",
		"[]", "upload", StatusReady, "library", ApprovalPending, 1, 1, 1); err != nil {
		t.Fatalf("seed heap item: %v", err)
	}
}

func TestRequestPublicationCreatesPendingSubmission(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	seedPublicationUser(t, f)
	catalogService, err := catalog.NewService(f.db.Writer, f.db.Reader, f.blobs)
	if err != nil {
		t.Fatal(err)
	}
	f.service.catalog = catalogService
	data := testEPUB(t, "publish-source")
	sha := sum(data)
	writePublicationBlob(t, f, sha, "epub", data)
	seedPublicationSource(t, f, 100, sha, int64(len(data)))
	var before struct {
		title, visibility             string
		libraryID, ownerID, createdAt int64
	}
	if err := f.db.Reader.QueryRowContext(ctx, `
SELECT title, visibility, library_id, COALESCE(owner_id, 0), created_at FROM books WHERE id = ?`, 100).Scan(
		&before.title, &before.visibility, &before.libraryID, &before.ownerID, &before.createdAt); err != nil {
		t.Fatal(err)
	}
	sourceCounts := func() [4]int64 {
		t.Helper()
		var counts [4]int64
		queries := []string{
			`SELECT count(*) FROM book_files WHERE book_id = ?`,
			`SELECT count(*) FROM book_authors WHERE book_id = ?`,
			`SELECT count(*) FROM book_hidden WHERE book_id = ?`,
			`SELECT count(*) FROM book_reviews WHERE book_id = ?`,
		}
		for index, query := range queries {
			if err := f.db.Reader.QueryRow(query, 100).Scan(&counts[index]); err != nil {
				t.Fatal(err)
			}
		}
		return counts
	}
	beforeCounts := sourceCounts()
	notifier := &pendingNotifierStub{}
	f.service.pendingNotifier = notifier
	viewer := catalog.Viewer{UserID: 2}

	request, err := f.service.RequestPublication(ctx, viewer, 100)
	if err != nil {
		t.Fatal(err)
	}
	if request.BookID != 100 || request.ID < 1 || request.Status != ApprovalPending || request.Title != "Private Book" {
		t.Fatalf("request: %+v", request)
	}
	var status, approval, visibility string
	var addedBy int64
	var itemSHA, itemTitle, itemAuthors, itemLanguage, itemSeries, itemCover string
	var itemSeriesIndex float64
	if err := f.db.Reader.QueryRowContext(ctx, `
SELECT status, approval_state, visibility, COALESCE(added_by, 0), COALESCE(sha256, ''),
    title, authors, COALESCE(language, ''), COALESCE(series, ''), COALESCE(series_index, 0), COALESCE(cover_sha256, '')
FROM bookheap_items WHERE id = ?`, request.ID).Scan(
		&status, &approval, &visibility, &addedBy, &itemSHA,
		&itemTitle, &itemAuthors, &itemLanguage, &itemSeries, &itemSeriesIndex, &itemCover); err != nil {
		t.Fatal(err)
	}
	if status != StatusReady || approval != ApprovalPending || visibility != "library" || addedBy != 2 || itemSHA != sha {
		t.Fatalf("pending item: status=%q approval=%q visibility=%q added_by=%d sha=%q", status, approval, visibility, addedBy, itemSHA)
	}
	if itemTitle != "Private Book" || itemAuthors != `["Shared Author"]` || itemLanguage != "en" ||
		itemSeries != "Private Series" || itemSeriesIndex != 2.5 || itemCover != strings.Repeat("c", 64) {
		t.Fatalf("pending item metadata: title=%q authors=%q language=%q series=%q index=%v cover=%q",
			itemTitle, itemAuthors, itemLanguage, itemSeries, itemSeriesIndex, itemCover)
	}
	var sourceBookID int64
	var encoded string
	if err := f.db.Reader.QueryRowContext(ctx, `
SELECT source_book_id, metadata_json FROM bookheap_publications WHERE item_id = ?`, request.ID).Scan(&sourceBookID, &encoded); err != nil {
		t.Fatal(err)
	}
	if sourceBookID != 100 {
		t.Fatalf("source book id = %d", sourceBookID)
	}
	for _, forbidden := range []string{"owner_id", "library_id", "visibility", "user_id", "chosen_by", "book_hidden", "book_reviews", "Private review", "extra.pdf"} {
		if strings.Contains(encoded, forbidden) {
			t.Fatalf("snapshot leaked %q: %s", forbidden, encoded)
		}
	}
	var snapshot publicationSnapshot
	if err := json.Unmarshal([]byte(encoded), &snapshot); err != nil {
		t.Fatal(err)
	}
	if snapshot.Title != "Private Book" || snapshot.SortTitle != "private book" || snapshot.Series == nil ||
		snapshot.Series.Name != "Private Series" || len(snapshot.Authors) != 1 || snapshot.Authors[0].SortName != "Author, Shared" ||
		len(snapshot.Tags) != 1 || len(snapshot.Identifiers) != 1 || len(snapshot.Terms) != 2 || len(snapshot.Ratings) != 1 ||
		len(snapshot.FieldSources) != 1 || len(snapshot.Files) != 1 {
		t.Fatalf("snapshot: %+v", snapshot)
	}
	if !snapshot.Files[0].IsDefault || snapshot.Files[0].SHA256 != sha || snapshot.Files[0].OriginalFilename != "private-book.epub" {
		t.Fatalf("snapshot files: %+v", snapshot.Files)
	}
	if notifier.calls != 1 || notifier.itemID != request.ID || notifier.submitterID != 2 || notifier.submitter != "publisher" || notifier.title != request.Title {
		t.Fatalf("notifier: %+v", notifier)
	}
	var after struct {
		title, visibility             string
		libraryID, ownerID, createdAt int64
	}
	if err := f.db.Reader.QueryRowContext(ctx, `
SELECT title, visibility, library_id, COALESCE(owner_id, 0), created_at FROM books WHERE id = ?`, 100).Scan(
		&after.title, &after.visibility, &after.libraryID, &after.ownerID, &after.createdAt); err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Fatalf("source book changed: before=%+v after=%+v", before, after)
	}
	if counts := sourceCounts(); counts != beforeCounts {
		t.Fatalf("source associations changed: before=%v after=%v", beforeCounts, counts)
	}
}

func TestRequestPublicationAdminSkipsReview(t *testing.T) {
	f := newAssignFixture(t)
	ctx := context.Background()
	personal, err := f.catalog.EnsurePersonalLibrary(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	data := testEPUB(t, "admin-publish")
	sha := sum(data)
	writePublicationBlob(t, f.fixture, sha, "epub", data)
	if _, err := f.db.Writer.ExecContext(ctx, `
INSERT INTO books (id, library_id, title, sort_title, owner_id, visibility, added_by, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		500, personal, "Admin Book", "admin book", 1, "private", 1, 1, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Writer.ExecContext(ctx, `
INSERT INTO book_files (book_id, sha256, format, size_bytes, original_filename, is_default, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?)`,
		500, sha, "epub", len(data), "admin-book.epub", 1, 1); err != nil {
		t.Fatal(err)
	}
	notifier := &pendingNotifierStub{}
	f.service.pendingNotifier = notifier

	request, err := f.service.RequestPublication(ctx, admin, 500)
	if err != nil {
		t.Fatal(err)
	}
	if request.BookID != 500 || request.Status != PublicationImporting || request.Title != "Admin Book" {
		t.Fatalf("request: %+v", request)
	}
	if notifier.calls != 0 {
		t.Fatalf("an administrator publication notified %d pending reviews", notifier.calls)
	}
	var approval, status string
	var importJob int64
	if err := f.db.Reader.QueryRowContext(ctx, `
SELECT approval_state, status, COALESCE(import_job_id, 0) FROM bookheap_items WHERE id = ?`,
		request.ID).Scan(&approval, &status, &importJob); err != nil {
		t.Fatal(err)
	}
	if approval != ApprovalLegacy || status != StatusQueued || importJob < 1 {
		t.Fatalf("published item: approval=%q status=%q job=%d", approval, status, importJob)
	}
	var libraryID int64
	if err := f.db.Reader.QueryRowContext(ctx, `SELECT library_id FROM import_jobs WHERE id = ?`, importJob).Scan(&libraryID); err != nil {
		t.Fatal(err)
	}
	if libraryID != 1 {
		t.Fatalf("import job library = %d, want the public library", libraryID)
	}
	items, _, err := f.service.ListSubmissions(ctx, admin, "", 50, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 0 {
		t.Fatalf("administrator publication stayed in review: %+v", items)
	}
	// The private source book is untouched.
	assertCount(t, f.db.Reader, `SELECT count(*) FROM books WHERE id = 500 AND library_id = ? AND visibility = 'private'`, personal)
}

func TestListSubmissionsNamesSubmittersAndPairsIdenticalFiles(t *testing.T) {
	f := newAssignFixture(t)
	ctx := context.Background()
	insert := func(id int64, name, sha string, addedBy int64) {
		t.Helper()
		if _, err := f.db.Writer.ExecContext(ctx, `
INSERT INTO bookheap_items (id, rel_path, file_name, size_bytes, mtime_ns, sha256, format, title,
    authors, source, status, visibility, approval_state, added_by, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, name, name, 10, 1, sha, "epub", "Same Title", "[]", "upload", StatusReady,
			"library", ApprovalPending, addedBy, id, id); err != nil {
			t.Fatal(err)
		}
	}
	identical := strings.Repeat("a", 64)
	insert(10, "first.epub", identical, 1)
	insert(11, "second.epub", identical, 2)
	insert(12, "other.epub", strings.Repeat("b", 64), 2)

	items, _, err := f.service.ListSubmissions(ctx, admin, "", 50, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 {
		t.Fatalf("submissions = %d, want 3", len(items))
	}
	byID := make(map[int64]Item, len(items))
	for _, item := range items {
		byID[item.ID] = item
	}
	if got := byID[10].Submitter; got == nil || *got != "admin" {
		t.Fatalf("submitter of item 10 = %v, want admin", got)
	}
	if got := byID[12].Submitter; got == nil || *got != "reader" {
		t.Fatalf("submitter of item 12 = %v, want reader", got)
	}
	if got := byID[10].DuplicateOfItemID; got == nil || *got != 11 {
		t.Fatalf("identical partner of item 10 = %v, want 11", got)
	}
	if byID[10].DuplicateOfTitle != "Same Title" || byID[10].DuplicateOfSubmitter != "reader" {
		t.Fatalf("identical partner label of item 10 = %q/%q, want Same Title/reader",
			byID[10].DuplicateOfTitle, byID[10].DuplicateOfSubmitter)
	}
	if got := byID[11].DuplicateOfItemID; got == nil || *got != 10 {
		t.Fatalf("identical partner of item 11 = %v, want 10", got)
	}
	if byID[11].DuplicateOfTitle != "Same Title" || byID[11].DuplicateOfSubmitter != "admin" {
		t.Fatalf("identical partner label of item 11 = %q/%q, want Same Title/admin",
			byID[11].DuplicateOfTitle, byID[11].DuplicateOfSubmitter)
	}
	if got := byID[12].DuplicateOfItemID; got != nil {
		t.Fatalf("item 12 reported an identical partner: %d", *got)
	}
	if byID[12].DuplicateOfTitle != "" || byID[12].DuplicateOfSubmitter != "" {
		t.Fatalf("item 12 reported a partner label: %q/%q",
			byID[12].DuplicateOfTitle, byID[12].DuplicateOfSubmitter)
	}
}

func TestRequestPublicationRejectsPublicDuplicate(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	seedPublicationUser(t, f)
	data := testEPUB(t, "publish-duplicate")
	sha := sum(data)
	writePublicationBlob(t, f, sha, "epub", data)
	seedPublicationSource(t, f, 100, sha, int64(len(data)))
	if _, err := f.db.Writer.Exec(`
INSERT INTO books (id, library_id, title, sort_title, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		101, 1, "Public Copy", "public copy", 1, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Writer.Exec(`
INSERT INTO book_files (book_id, sha256, format, size_bytes, original_filename, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		101, sha, "epub", len(data), "public.epub", 1); err != nil {
		t.Fatal(err)
	}
	viewer := catalog.Viewer{UserID: 2, IsAdmin: true}
	if _, err := f.service.RequestPublication(ctx, viewer, 100); !errors.Is(err, ErrPublicationDuplicate) ||
		!errors.Is(err, catalog.ErrConflict) {
		t.Fatalf("duplicate publication = %v, want ErrPublicationDuplicate wrapping ErrConflict", err)
	}
	if _, err := f.service.RequestPublication(ctx, viewer, 101); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("public source = %v, want ErrNotFound", err)
	}
}

func TestRejectedSubmissionAllowsReupload(t *testing.T) {
	f := newAssignFixture(t)
	ctx := context.Background()
	data := testEPUB(t, "rejected-resubmit")
	item, err := f.service.Upload(ctx, admin, ScopePublic, "first.epub", bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Writer.Exec(`UPDATE bookheap_items SET approval_state = ? WHERE id = ?`, ApprovalRejected, item.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.Upload(ctx, admin, ScopePublic, "second.epub", bytes.NewReader(data)); err != nil {
		t.Fatalf("a rejected submission blocked a re-upload: %v", err)
	}
}

func TestApplyPublicationSnapshotCopiesPublicMetadataOnly(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	sha := strings.Repeat("d", 64)
	seedPublicationItem(t, f, 1, sha)
	if _, err := f.db.Writer.Exec(`
INSERT INTO books (id, library_id, title, sort_title, added_by, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?)`, 500, 1, "File Title", "file title", 1, 444, 555); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Writer.Exec(`
INSERT INTO book_files (book_id, sha256, format, size_bytes, original_filename, created_at)
VALUES (?, ?, ?, ?, ?, ?)`, 500, sha, "epub", 10, "heap.epub", 555); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Writer.Exec(`
INSERT INTO authors (id, name, sort_name, created_at) VALUES (?, ?, ?, ?)`, 20, "Author A", "Old Sort", 1); err != nil {
		t.Fatal(err)
	}
	snapshot := publicationSnapshot{
		Title: "Public Title", SortTitle: "public title", Subtitle: ptrString("Sub"), Description: ptrString("Desc"),
		Language: ptrString("en"), Publisher: ptrString("Press"), PublishedDate: ptrString("2021"), PageCount: ptrInt(99),
		Series:      &publicationSeries{Name: "Series One", Index: ptrFloat(1), Total: ptrInt(2)},
		CoverSHA256: ptrString(strings.Repeat("e", 64)), CoverSource: ptrString("file"),
		AgeRating: ptrInt(16), ContentRating: ptrString("mature"),
		Authors:      []publicationAuthor{{Name: "Author A", SortName: "A, Author", Role: "author", Position: 0}},
		Tags:         []string{"Fiction"},
		Identifiers:  []publicationIdentifier{{Scheme: "isbn13", Value: "9780000000002"}},
		Terms:        []publicationTerm{{Kind: "genre", Name: "Adventure", Position: 0}},
		Ratings:      []publicationRating{{Provider: "douban", Rating: ptrFloat(4.2), RatingCount: ptrInt(7)}},
		FieldSources: []publicationFieldSource{{Field: "title", Source: "file", ChosenAt: 777}},
		Files: []publicationFile{
			{SHA256: sha, Format: "epub", SizeBytes: 10, OriginalFilename: "real.epub", IsDefault: true},
		},
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Writer.Exec(`
INSERT INTO bookheap_publications (item_id, source_book_id, metadata_json, created_at) VALUES (?, ?, ?, ?)`,
		1, 100, string(encoded), 1); err != nil {
		t.Fatal(err)
	}
	if err := db.WithTx(ctx, f.db.Writer, func(tx *sql.Tx) error {
		return applyPublicationSnapshot(ctx, tx, 1, 500)
	}); err != nil {
		t.Fatal(err)
	}
	var title, visibility string
	var libraryID, ownerID, addedBy, createdAt, seriesID, pageCount, ageRating int64
	var seriesIndex float64
	if err := f.db.Reader.QueryRowContext(ctx, `
SELECT title, visibility, library_id, COALESCE(owner_id, 0), COALESCE(added_by, 0), created_at,
    COALESCE(series_id, 0), COALESCE(series_index, 0), COALESCE(page_count, 0), COALESCE(age_rating, 0)
FROM books WHERE id = ?`, 500).Scan(&title, &visibility, &libraryID, &ownerID, &addedBy, &createdAt,
		&seriesID, &seriesIndex, &pageCount, &ageRating); err != nil {
		t.Fatal(err)
	}
	if title != "Public Title" || visibility != "library" || libraryID != 1 || ownerID != 0 || addedBy != 1 ||
		createdAt != 444 || seriesID == 0 || seriesIndex != 1 || pageCount != 99 || ageRating != 16 {
		t.Fatalf("book after snapshot: title=%q visibility=%q library=%d owner=%d added=%d created=%d series=%d/%v pages=%d age=%d",
			title, visibility, libraryID, ownerID, addedBy, createdAt, seriesID, seriesIndex, pageCount, ageRating)
	}
	assertCount(t, f.db.Reader, `SELECT count(*) FROM authors WHERE id = ? AND sort_name = ?`, 20, "Old Sort")
	assertCount(t, f.db.Reader, `SELECT count(*) FROM book_authors WHERE book_id = ?`, 500)
	assertCount(t, f.db.Reader, `SELECT count(*) FROM book_tags WHERE book_id = ?`, 500)
	assertCount(t, f.db.Reader, `SELECT count(*) FROM book_identifiers WHERE book_id = ?`, 500)
	assertCount(t, f.db.Reader, `SELECT count(*) FROM book_terms WHERE book_id = ?`, 500)
	assertCount(t, f.db.Reader, `SELECT count(*) FROM book_ratings WHERE book_id = ?`, 500)
	assertCount(t, f.db.Reader, `SELECT count(*) FROM book_field_sources WHERE book_id = ? AND chosen_by IS NULL AND chosen_at = ?`, 500, 777)
	var files int64
	if err := f.db.Reader.QueryRow(`SELECT count(*) FROM book_files WHERE book_id = ?`, 500).Scan(&files); err != nil || files != 1 {
		t.Fatalf("publication files = %d, %v; want 1", files, err)
	}
	assertCount(t, f.db.Reader, `SELECT count(*) FROM book_files WHERE book_id = ? AND sha256 = ? AND original_filename = ? AND is_default = 1`, 500, sha, "real.epub")
	assertCount(t, f.db.Reader, `SELECT count(*) FROM books_fts WHERE rowid = ?`, 500)
	var privateRows int64
	if err := f.db.Reader.QueryRow(`SELECT count(*) FROM book_hidden WHERE book_id = ?`, 500).Scan(&privateRows); err != nil || privateRows != 0 {
		t.Fatalf("book_hidden rows = %d, %v; want 0", privateRows, err)
	}
	if err := f.db.Reader.QueryRow(`SELECT count(*) FROM book_reviews WHERE book_id = ?`, 500).Scan(&privateRows); err != nil || privateRows != 0 {
		t.Fatalf("book_reviews rows = %d, %v; want 0", privateRows, err)
	}
}

func TestApplyPublicationSnapshotWithoutSnapshotIsNoop(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	seedPublicationItem(t, f, 2, strings.Repeat("a", 64))
	if _, err := f.db.Writer.Exec(`
INSERT INTO books (id, library_id, title, sort_title, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		600, 1, "Untouched", "untouched", 1, 1); err != nil {
		t.Fatal(err)
	}
	if err := db.WithTx(ctx, f.db.Writer, func(tx *sql.Tx) error {
		return applyPublicationSnapshot(ctx, tx, 2, 600)
	}); err != nil {
		t.Fatal(err)
	}
	assertCount(t, f.db.Reader, `SELECT count(*) FROM books WHERE id = ? AND title = ?`, 600, "Untouched")
	var authors int64
	if err := f.db.Reader.QueryRow(`SELECT count(*) FROM authors`).Scan(&authors); err != nil || authors != 0 {
		t.Fatalf("authors after no-op = %d, %v; want 0", authors, err)
	}
	var linkedAuthors int64
	if err := f.db.Reader.QueryRow(`SELECT count(*) FROM book_authors WHERE book_id = ?`, 600).Scan(&linkedAuthors); err != nil || linkedAuthors != 0 {
		t.Fatalf("authors after no-op = %d, %v; want 0", linkedAuthors, err)
	}
}

func TestCommitWithAfterInsertErrorRollsBack(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	pending, err := f.service.Receive(ctx, admin, ScopePublic, "rollback.epub", bytes.NewReader(testEPUB(t, "after-insert")))
	if err != nil {
		t.Fatal(err)
	}
	sentinel := errors.New("after insert failed")
	item, err := f.service.CommitWith(ctx, admin, ScopePublic, pending, CommitOptions{
		ApprovalState: ApprovalPending,
		AfterInsert: func(ctx context.Context, tx *sql.Tx, itemID int64) error {
			if _, err := tx.ExecContext(ctx, `
INSERT INTO bookheap_publications (item_id, source_book_id, metadata_json, created_at) VALUES (?, ?, ?, ?)`,
				itemID, 1, "{}", 1); err != nil {
				return fmt.Errorf("store publication snapshot: %w", err)
			}
			return sentinel
		},
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("commit = %v, want the after-insert error", err)
	}
	if item.ID != 0 {
		t.Fatalf("commit returned item %+v after a failed after-insert", item)
	}
	var items, publications int64
	if err := f.db.Reader.QueryRow(`SELECT count(*) FROM bookheap_items`).Scan(&items); err != nil || items != 0 {
		t.Fatalf("bookheap items = %d, %v; want 0", items, err)
	}
	if err := f.db.Reader.QueryRow(`SELECT count(*) FROM bookheap_publications`).Scan(&publications); err != nil || publications != 0 {
		t.Fatalf("publication snapshots = %d, %v; want 0", publications, err)
	}
	if names := f.visibleFiles(t); len(names) != 0 {
		t.Fatalf("heap files after rollback: %v", names)
	}
}

func TestApplyPublicationSnapshotRejectsStagedFileMismatch(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	seedPublicationItem(t, f, 3, strings.Repeat("d", 64))
	if _, err := f.db.Writer.Exec(`
INSERT INTO books (id, library_id, title, sort_title, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		700, 1, "Pending", "pending", 1, 1); err != nil {
		t.Fatal(err)
	}
	snapshot := publicationSnapshot{
		Title: "Mismatched", SortTitle: "mismatched",
		Files: []publicationFile{
			{SHA256: strings.Repeat("f", 64), Format: "epub", SizeBytes: 10, OriginalFilename: "other.epub", IsDefault: true},
		},
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Writer.Exec(`
INSERT INTO bookheap_publications (item_id, source_book_id, metadata_json, created_at) VALUES (?, ?, ?, ?)`,
		3, 100, string(encoded), 1); err != nil {
		t.Fatal(err)
	}
	if err := db.WithTx(ctx, f.db.Writer, func(tx *sql.Tx) error {
		return applyPublicationSnapshot(ctx, tx, 3, 700)
	}); err == nil {
		t.Fatal("a publication snapshot for a replaced blob was accepted")
	}
	var files int64
	if err := f.db.Reader.QueryRow(`SELECT count(*) FROM book_files WHERE book_id = ?`, 700).Scan(&files); err != nil || files != 0 {
		t.Fatalf("book_files after mismatch = %d, %v; want 0", files, err)
	}
	assertCount(t, f.db.Reader, `SELECT count(*) FROM books WHERE id = ? AND title = ?`, 700, "Pending")
}

func assertCount(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	var count int64
	if err := db.QueryRow(query, args...).Scan(&count); err != nil {
		t.Fatalf("count %q: %v", query, err)
	}
	if count != 1 {
		t.Fatalf("count %q = %d, want 1", query, count)
	}
}
