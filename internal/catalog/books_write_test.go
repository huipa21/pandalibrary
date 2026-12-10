package catalog

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"pandalibrary/internal/db"
	"pandalibrary/internal/search"
)

func bookPatch(t *testing.T, data string) BookPatch {
	t.Helper()
	var patch BookPatch
	if err := json.Unmarshal([]byte(data), &patch); err != nil {
		t.Fatal(err)
	}
	return patch
}

func TestSortTitle(t *testing.T) {
	for _, test := range []struct {
		title string
		want  string
	}{
		{"The Great Gatsby", "great gatsby, the"},
		{"A 中国 History", "zhongguo history, a"},
		{"An Apple", "apple, an"},
		{"三体", "santi"},
		{"  The 三体 II  ", "santi ii, the"},
		{"Theodore", "theodore"},
		{"the", "the"},
	} {
		if got := SortTitle(test.title); got != test.want {
			t.Errorf("SortTitle(%q) = %q, want %q", test.title, got, test.want)
		}
	}
}

func TestUpdateBookMetadataProvenanceAndIndex(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	admin := Viewer{UserID: 1, IsAdmin: true}
	if _, err := fixture.db.Writer.ExecContext(ctx, `
		INSERT INTO authors (id, name, sort_name, created_at) VALUES (3, 'Orphan', 'Orphan', 1);
		INSERT INTO book_authors (book_id, author_id, role, position) VALUES (101, 3, 'editor', 1);
		UPDATE book_field_sources SET source_ref = 'old-provider' WHERE book_id = 101 AND field = 'title'`); err != nil {
		t.Fatal(err)
	}
	patch := bookPatch(t, `{
		"title":"The 三体", "subtitle":"  new subtitle  ", "description":"A distant future",
		"language":"zh-Hans", "publisher":"Future Press", "published_date":"2024-02-29", "page_count":400,
		"series":{"name":"shared series","index":1.5},
		"authors":[{"name":"shared author","role":"author"},{"name":"Alice","role":"translator"}],
		"tags":["SHARED TAG","Space"], "identifiers":[{"scheme":"isbn13","value":" 978123 "}]
	}`)
	book, err := fixture.service.UpdateBook(ctx, admin, 101, patch)
	if err != nil {
		t.Fatal(err)
	}
	if book.Title != "The 三体" || book.SortTitle != "santi, the" || book.Subtitle == nil ||
		*book.Subtitle != "new subtitle" || book.Series == nil || book.Series.ID != 1 ||
		book.Series.Name != "Shared Series" || book.Series.Index == nil || *book.Series.Index != 1.5 {
		t.Fatalf("updated scalar fields = %+v", book)
	}
	if len(book.Authors) != 2 || book.Authors[0].ID != 1 || book.Authors[0].Name != "Shared Author" ||
		book.Authors[1].Name != "Alice" || book.Authors[1].Role != "translator" ||
		len(book.Tags) != 2 || book.Tags[0].ID != 1 || book.Tags[0].Name != "Shared Tag" ||
		len(book.Identifiers) != 1 || book.Identifiers[0].Value != "978123" {
		t.Fatalf("updated associations = %+v", book)
	}
	expectedFields := map[string]bool{
		"title": true, "subtitle": true, "description": true, "language": true, "publisher": true,
		"published_date": true, "page_count": true, "series": true, "authors": true,
		"tags": true, "identifiers": true,
	}
	for _, source := range book.FieldSources {
		if !expectedFields[source.Field] || source.Source != "manual" || source.SourceRef != nil ||
			source.ChosenBy == nil || *source.ChosenBy != 1 || source.ChosenAt.UnixMilli() != 123456789 {
			t.Errorf("unexpected field source %+v", source)
		}
		delete(expectedFields, source.Field)
	}
	if len(expectedFields) != 0 {
		t.Errorf("missing sources for %v", expectedFields)
	}
	var title, authors, series, tags, publisher, identifiers, description string
	if err := fixture.db.Reader.QueryRowContext(ctx, `
		SELECT title, authors, series, tags, publisher, identifiers, description FROM books_fts WHERE rowid = 101`).
		Scan(&title, &authors, &series, &tags, &publisher, &identifiers, &description); err != nil {
		t.Fatal(err)
	}
	if title != "The 三体" || authors != "Shared Author Alice" || series != "Shared Series" ||
		tags != "Shared Tag Space" || publisher != "Future Press" || identifiers != "978123" ||
		description != "A distant future" {
		t.Fatalf("indexed fields = %q %q %q %q %q %q %q", title, authors, series, tags, publisher, identifiers, description)
	}
	assertCount(t, fixture.db.Reader, `SELECT count(*) FROM authors WHERE id = 3`, 0)
	assertCount(t, fixture.db.Reader, `SELECT count(*) FROM authors WHERE id = 1`, 1)

	cleared, err := fixture.service.UpdateBook(ctx, admin, 101, bookPatch(t, `{
		"subtitle":null,"series":null,"page_count":null,"authors":[],"tags":[],"identifiers":[]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if cleared.Title != book.Title || cleared.Subtitle != nil || cleared.Series != nil || cleared.PageCount != nil ||
		len(cleared.Authors) != 0 || len(cleared.Tags) != 0 || len(cleared.Identifiers) != 0 {
		t.Fatalf("cleared fields = %+v", cleared)
	}
	assertCount(t, fixture.db.Reader, `SELECT count(*) FROM authors WHERE name = 'Alice'`, 0)
	assertCount(t, fixture.db.Reader, `SELECT count(*) FROM authors WHERE id = 1`, 1)
	var indexedAuthors, indexedSeries, indexedTags, indexedIdentifiers string
	if err := fixture.db.Reader.QueryRowContext(ctx, `
		SELECT authors, series, tags, identifiers FROM books_fts WHERE rowid = 101`).
		Scan(&indexedAuthors, &indexedSeries, &indexedTags, &indexedIdentifiers); err != nil {
		t.Fatal(err)
	}
	if indexedAuthors != "" || indexedSeries != "" || indexedTags != "" || indexedIdentifiers != "" {
		t.Fatalf("cleared index = %q %q %q %q", indexedAuthors, indexedSeries, indexedTags, indexedIdentifiers)
	}
}

func TestBookPatchValidationAndRollback(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	admin := Viewer{UserID: 1, IsAdmin: true}
	for _, input := range []string{
		`{}`, `{"title":null}`, `{"title":"  "}`, `{"page_count":0}`, `{"published_date":"2023-02-29"}`,
		`{"series":{"name":"X","index":-1}}`, `{"authors":null}`,
		`{"authors":[{"name":"A","role":"invalid"}]}`,
		`{"authors":[{"name":"A","role":"author"},{"name":"a","role":"author"}]}`,
		`{"tags":["Tag","tag"]}`,
		`{"identifiers":[{"scheme":"unknown","value":"x"}]}`,
		`{"identifiers":[{"scheme":"isbn13","value":"x"},{"scheme":"isbn13","value":" x "}]}`,
		`{"genres":null}`, `{"genres":["Fantasy","fantasy"]}`, `{"moods":[" "]}`, `{"moods":["Dark","DARK"]}`,
		`{"age_rating":-1}`, `{"age_rating":22}`, `{"content_rating":"kids"}`,
		`{"ratings":null}`, `{"ratings":[{"provider":" ","rating":4}]}`,
		`{"ratings":[{"provider":"neodb","rating":4},{"provider":"neodb","rating":3}]}`,
		`{"ratings":[{"provider":"neodb","rating":5.1}]}`, `{"ratings":[{"provider":"neodb","rating":-0.5}]}`,
		`{"ratings":[{"provider":"neodb","count":-1}]}`, `{"series":{"name":"X","total":0}}`,
	} {
		if _, err := fixture.service.UpdateBook(ctx, admin, 101, bookPatch(t, input)); !errors.Is(err, ErrInvalid) {
			t.Errorf("patch %s returned %v, want invalid", input, err)
		}
	}
	if err := db.WithTx(ctx, fixture.db.Writer, func(tx *sql.Tx) error { return search.IndexBook(ctx, tx, 101) }); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.db.Writer.ExecContext(ctx, `
		CREATE TRIGGER fail_tag_source BEFORE INSERT ON book_field_sources
		WHEN NEW.field = 'tags' BEGIN SELECT RAISE(ABORT, 'forced failure'); END`); err != nil {
		t.Fatal(err)
	}
	_, err := fixture.service.UpdateBook(ctx, admin, 101, bookPatch(t, `{"title":"Changed title","tags":["Rollback Tag"]}`))
	if err == nil || !strings.Contains(err.Error(), "forced failure") {
		t.Fatalf("injected update error = %v", err)
	}
	var title, source, indexedTitle string
	if err := fixture.db.Reader.QueryRowContext(ctx, `
		SELECT b.title, s.source, f.title FROM books b
		JOIN book_field_sources s ON s.book_id = b.id AND s.field = 'title'
		JOIN books_fts f ON f.rowid = b.id WHERE b.id = 101`).Scan(&title, &source, &indexedTitle); err != nil {
		t.Fatal(err)
	}
	if title != "Tie A" || source != "file" || indexedTitle != "Tie A" {
		t.Fatalf("rollback state = %q %q %q", title, source, indexedTitle)
	}
	assertCount(t, fixture.db.Reader, `SELECT count(*) FROM tags WHERE name = 'Rollback Tag'`, 0)
	assertCount(t, fixture.db.Reader, `SELECT count(*) FROM book_tags WHERE book_id = 101 AND tag_id = 1`, 1)
}

func TestDeleteBookPreservesDependentsAndFTSRollback(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	admin := Viewer{UserID: 1, IsAdmin: true}
	var fileHash string
	if err := fixture.db.Reader.QueryRowContext(ctx, `SELECT sha256 FROM book_files WHERE id = 201`).Scan(&fileHash); err != nil {
		t.Fatal(err)
	}
	if err := db.WithTx(ctx, fixture.db.Writer, func(tx *sql.Tx) error {
		if err := search.IndexBook(ctx, tx, 101); err != nil {
			return err
		}
		return search.IndexBook(ctx, tx, 104)
	}); err != nil {
		t.Fatal(err)
	}
	statements := []string{
		`INSERT INTO user_books (user_id, book_id, updated_at, rev) VALUES (2, 101, 1, 1), (3, 101, 1, 1)`,
		`INSERT INTO reading_progress (user_id, book_id, book_file_id, source, percentage, updated_at, rev)
			VALUES (2, 101, 201, 'web', 0.5, 1, 1)`,
		`INSERT INTO reading_sessions (id, user_id, book_id, source, started_at, ended_at, active_seconds, created_at)
			VALUES ('00000000-0000-0000-0000-000000000001', 2, 101, 'web', 1, 2, 1, 1)`,
		`INSERT INTO highlights (seq, id, user_id, book_id, locator, text, created_at, updated_at, rev) VALUES
			(11, '00000000-0000-0000-0000-000000000011', 2, 101, '{}', 'first highlight', 1, 1, 1),
			(12, '00000000-0000-0000-0000-000000000012', 2, 104, '{}', 'keep highlight', 1, 1, 1)`,
		`INSERT INTO highlights_fts (rowid, text, user_id, book_id) VALUES
			(11, 'first highlight', 2, 101), (12, 'keep highlight', 2, 104)`,
		`CREATE TRIGGER fail_book_delete BEFORE UPDATE OF deleted_at ON books WHEN OLD.id = 101
			BEGIN SELECT RAISE(ABORT, 'forced delete failure'); END`,
	}
	for _, statement := range statements {
		if _, err := fixture.db.Writer.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := fixture.service.DeleteBook(ctx, admin, 101); err == nil || !strings.Contains(err.Error(), "forced delete failure") {
		t.Fatalf("injected delete error = %v", err)
	}
	for _, query := range []string{
		`SELECT count(*) FROM books WHERE id = 101`,
		`SELECT count(*) FROM books_fts WHERE rowid = 101`,
		`SELECT count(*) FROM highlights_fts WHERE rowid = 11`,
	} {
		assertCount(t, fixture.db.Reader, query, 1)
	}
	if _, err := fixture.db.Writer.ExecContext(ctx, `DROP TRIGGER fail_book_delete`); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.DeleteBook(ctx, admin, 101); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		`SELECT count(*) FROM active_books WHERE id = 101`,
		`SELECT count(*) FROM books_fts WHERE rowid = 101`,
		`SELECT count(*) FROM highlights_fts WHERE rowid = 11`,
	} {
		assertCount(t, fixture.db.Reader, query, 0)
	}
	for _, query := range []string{
		`SELECT count(*) FROM books WHERE id = 101 AND deleted_at IS NOT NULL`,
		`SELECT count(*) FROM book_files WHERE book_id = 101`,
		`SELECT count(*) FROM reading_progress WHERE book_id = 101`,
		`SELECT count(*) FROM reading_sessions WHERE book_id = 101`,
		`SELECT count(*) FROM highlights WHERE seq = 11`,
		`SELECT count(*) FROM books_fts WHERE rowid = 104`,
		`SELECT count(*) FROM highlights_fts WHERE rowid = 12`,
		`SELECT count(*) FROM authors WHERE id = 1`,
	} {
		assertCount(t, fixture.db.Reader, query, 1)
	}
	assertCount(t, fixture.db.Reader, `SELECT count(*) FROM user_books WHERE book_id = 101`, 2)
	file, err := fixture.store.OpenBook(fileHash, "epub")
	if err != nil {
		t.Fatalf("deleted book's shared blob was removed: %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func assertCount(t *testing.T, database *sql.DB, query string, want int) {
	t.Helper()
	var got int
	if err := database.QueryRowContext(context.Background(), query).Scan(&got); err != nil || got != want {
		t.Fatalf("%s = %d, %v; want %d", query, got, err, want)
	}
}

func TestMoveBookPreservesContentAndProvenance(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	admin := Viewer{UserID: 1, IsAdmin: true}
	personal, err := fixture.service.EnsurePersonalLibrary(ctx, admin.UserID)
	if err != nil {
		t.Fatal(err)
	}
	// Public -> personal: an administrator may claim a book they did not upload.
	book, err := fixture.service.MoveBook(ctx, admin, 101, personal)
	if err != nil || book.LibraryID != personal || book.Visibility != "private" || book.OwnerID == nil ||
		*book.OwnerID != admin.UserID {
		t.Fatalf("move to personal = %+v, %v", book, err)
	}
	// Personal -> public: administrators implicitly own public libraries.
	book, err = fixture.service.MoveBook(ctx, admin, 101, 20)
	if err != nil || book.LibraryID != 20 || book.Visibility != "public" || book.OwnerID != nil {
		t.Fatalf("move to public = %+v, %v", book, err)
	}
	fields := make([]string, 0, len(book.FieldSources))
	for _, source := range book.FieldSources {
		fields = append(fields, source.Field)
	}
	if !reflect.DeepEqual(fields, []string{"title"}) {
		t.Fatalf("field sources after move = %v", fields)
	}
	// Every signed-in user reads the public library, so the moved book is visible.
	if moved, err := fixture.service.GetBook(ctx, Viewer{UserID: 2}, 101); err != nil || moved.LibraryID != 20 {
		t.Fatalf("reader sees moved book: %+v, %v", moved, err)
	}
	if moved, err := fixture.service.GetBook(ctx, Viewer{UserID: 3}, 101); err != nil || moved.LibraryID != 20 {
		t.Fatalf("destination reader cannot see moved book: %+v, %v", moved, err)
	}
	assertCount(t, fixture.db.Reader, `SELECT count(*) FROM books WHERE id = 101 AND library_id = 10`, 0)
	assertCount(t, fixture.db.Reader, `SELECT count(*) FROM book_files WHERE id = 201 AND book_id = 101`, 1)
}

func TestMoveBookRejectsInvalidTargets(t *testing.T) {
	for _, tc := range []struct {
		name    string
		viewer  Viewer
		bookID  int64
		target  int64
		wantErr error
	}{
		{"same-library", Viewer{UserID: 1, IsAdmin: true}, 101, 10, ErrInvalid},
		{"missing", Viewer{UserID: 1, IsAdmin: true}, 101, 999, ErrNotFound},
		{"public-to-public", Viewer{UserID: 1, IsAdmin: true}, 101, 30, ErrInvalid},
		{"not-uploader", Viewer{UserID: 2}, 101, 0, ErrForbidden},
		{"public-to-public-reader", Viewer{UserID: 2}, 101, 30, ErrInvalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := newCatalogFixture(t)
			ctx := context.Background()
			target := tc.target
			if target == 0 {
				var err error
				target, err = fixture.service.EnsurePersonalLibrary(ctx, tc.viewer.UserID)
				if err != nil {
					t.Fatal(err)
				}
			}
			if _, err := fixture.service.MoveBook(ctx, tc.viewer, tc.bookID, target); !errors.Is(err, tc.wantErr) {
				t.Fatalf("move error=%v, want %v", err, tc.wantErr)
			}
			book, err := fixture.service.GetBook(ctx, Viewer{UserID: 1, IsAdmin: true}, 101)
			if err != nil || book.LibraryID != 10 || book.Title != "Tie A" {
				t.Fatalf("rejected move changed source: %+v, %v", book, err)
			}
		})
	}
}

func TestUpdateHiddenPersonalBookFollowsPrivateShelfUnlock(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	locked := Viewer{UserID: 2}
	unlocked := Viewer{UserID: 2, PrivateShelfUnlocked: true}
	personal, err := fixture.service.EnsurePersonalLibrary(ctx, locked.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.db.Writer.ExecContext(ctx, `
		UPDATE books SET library_id = ?, owner_id = 2, visibility = 'private' WHERE id = 101`, personal); err != nil {
		t.Fatal(err)
	}
	hideBook(t, fixture, locked.UserID, 101, 1)

	if _, err := fixture.service.UpdateBook(ctx, locked, 101, bookPatch(t, `{"title":"Locked Edit"}`)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("locked UpdateBook = %v, want ErrNotFound", err)
	}
	book, err := fixture.service.UpdateBook(ctx, unlocked, 101, bookPatch(t, `{"title":"Hidden Edit"}`))
	if err != nil {
		t.Fatalf("unlocked UpdateBook: %v", err)
	}
	if book.Title != "Hidden Edit" || book.Series == nil || book.Series.ID != 1 ||
		len(book.Authors) != 1 || book.Authors[0].ID != 1 || !book.Hidden {
		t.Fatalf("unlocked updated hidden book = %+v", book)
	}
	var stored string
	if err := fixture.db.Reader.QueryRowContext(ctx, `SELECT title FROM books WHERE id = 101`).Scan(&stored); err != nil || stored != "Hidden Edit" {
		t.Fatalf("stored title = %q, %v", stored, err)
	}
}

func TestUpdateBookExtendedMetadata(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	admin := Viewer{UserID: 1, IsAdmin: true}
	before, err := fixture.service.GetBook(ctx, admin, 101)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(before)
	if err != nil {
		t.Fatal(err)
	}
	for _, empty := range []string{`"genres":[]`, `"moods":[]`, `"ratings":[]`, `"age_rating":null`, `"content_rating":null`} {
		if !strings.Contains(string(encoded), empty) {
			t.Fatalf("book JSON missing %s: %s", empty, encoded)
		}
	}
	book, err := fixture.service.UpdateBook(ctx, admin, 101, bookPatch(t, `{
		"genres":[" Science Fiction ","Fantasy"], "moods":["Dark"], "age_rating":13, "content_rating":" teen ",
		"ratings":[{"provider":"neodb","rating":4.25,"count":12},{"provider":"hardcover","rating":null,"count":null}],
		"series":{"name":"Saga","index":2,"total":5},
		"identifiers":[{"scheme":"goodreads","value":"12345"}]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	rating, count := 4.25, int64(12)
	wantRatings := []ProviderRating{{Provider: "hardcover"}, {Provider: "neodb", Rating: &rating, Count: &count}}
	if !reflect.DeepEqual(book.Genres, []string{"Science Fiction", "Fantasy"}) || !reflect.DeepEqual(book.Moods, []string{"Dark"}) ||
		book.AgeRating == nil || *book.AgeRating != 13 || book.ContentRating == nil || *book.ContentRating != "teen" ||
		!reflect.DeepEqual(book.Ratings, wantRatings) || book.Series == nil || book.Series.Total == nil ||
		*book.Series.Total != 5 || len(book.Identifiers) != 1 || book.Identifiers[0].Scheme != "goodreads" {
		t.Fatalf("extended metadata = %+v", book)
	}
	sources := map[string]bool{}
	for _, source := range book.FieldSources {
		if source.Source == "manual" {
			sources[source.Field] = true
		}
	}
	for _, field := range []string{"genres", "moods", "age_rating", "content_rating", "ratings", "series", "identifiers"} {
		if !sources[field] {
			t.Errorf("missing manual source for %s", field)
		}
	}
	var indexedTags string
	if err := fixture.db.Reader.QueryRowContext(ctx, `SELECT tags FROM books_fts WHERE rowid = 101`).Scan(&indexedTags); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(indexedTags, "Science Fiction Fantasy") {
		t.Fatalf("indexed tags = %q", indexedTags)
	}

	cleared, err := fixture.service.UpdateBook(ctx, admin, 101, bookPatch(t, `{
		"genres":[], "moods":[], "age_rating":null, "content_rating":null, "ratings":[], "series":{"name":"Saga"}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(cleared.Genres) != 0 || len(cleared.Moods) != 0 || cleared.AgeRating != nil || cleared.ContentRating != nil ||
		len(cleared.Ratings) != 0 || cleared.Series == nil || cleared.Series.Total != nil {
		t.Fatalf("cleared extended metadata = %+v", cleared)
	}
	encoded, err = json.Marshal(cleared)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(encoded), `"genres":[]`) || !strings.Contains(string(encoded), `"ratings":[]`) {
		t.Fatalf("cleared JSON = %s", encoded)
	}
}
