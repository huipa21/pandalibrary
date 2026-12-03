package words

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"pandalibrary/internal/catalog"
	"pandalibrary/internal/db"
	"pandalibrary/internal/dictionary"
)

const testSchema = `
CREATE TABLE books (id INTEGER PRIMARY KEY);
CREATE TABLE wordbooks (
	id INTEGER PRIMARY KEY,
	user_id INTEGER NOT NULL,
	name TEXT NOT NULL,
	archived INTEGER NOT NULL DEFAULT 0,
	is_default INTEGER NOT NULL DEFAULT 0,
	deleted_at INTEGER
);
CREATE TABLE wordbook_entries (
	id INTEGER PRIMARY KEY,
	wordbook_id INTEGER NOT NULL,
	kind TEXT NOT NULL,
	text TEXT NOT NULL,
	source TEXT NOT NULL,
	deleted_at INTEGER
);
CREATE TABLE dictionary_words (
	id INTEGER PRIMARY KEY,
	user_id INTEGER NOT NULL,
	book_id INTEGER NOT NULL,
	text TEXT NOT NULL,
	text_key TEXT NOT NULL,
	kind TEXT NOT NULL,
	lookup_count INTEGER NOT NULL DEFAULT 1,
	status TEXT NOT NULL,
	book_file_id INTEGER,
	locator TEXT NOT NULL DEFAULT '{}',
	fraction REAL NOT NULL DEFAULT 0,
	chapter TEXT NOT NULL DEFAULT '',
	first_looked_at INTEGER NOT NULL,
	last_looked_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL,
	UNIQUE (user_id, book_id, text_key)
);
CREATE TABLE dictionary_word_entries (
	id INTEGER PRIMARY KEY,
	word_id INTEGER NOT NULL,
	entry_key TEXT NOT NULL,
	from_lang TEXT NOT NULL,
	to_lang TEXT NOT NULL,
	source TEXT NOT NULL,
	source_name TEXT NOT NULL,
	headword TEXT NOT NULL,
	reading TEXT NOT NULL DEFAULT '',
	part_of_speech TEXT NOT NULL DEFAULT '',
	definitions TEXT NOT NULL,
	hidden_definitions TEXT NOT NULL DEFAULT '[]',
	audio_url TEXT NOT NULL DEFAULT '',
	match_kind TEXT NOT NULL,
	last_seen_at INTEGER NOT NULL,
	UNIQUE (word_id, entry_key)
);
`

type stubCatalog struct {
	book catalog.Book
}

func (s stubCatalog) GetBook(_ context.Context, viewer catalog.Viewer, id int64) (catalog.Book, error) {
	if viewer.UserID == 0 {
		return catalog.Book{}, catalog.ErrForbidden
	}
	if id != s.book.ID {
		return catalog.Book{}, catalog.ErrNotFound
	}
	return s.book, nil
}

type stubDictionary struct {
	result dictionary.Result
	err    error
	calls  int
}

func (s *stubDictionary) Lookup(context.Context, dictionary.Query) (dictionary.Result, error) {
	s.calls++
	if s.err != nil {
		return dictionary.Result{}, s.err
	}
	return s.result, nil
}

type wordsFixture struct {
	service *Service
	writer  *sql.DB
	dict    *stubDictionary
	viewer  catalog.Viewer
	fileID  int64
}

func newWordsFixture(t *testing.T) *wordsFixture {
	t.Helper()
	ctx := context.Background()
	databases, err := db.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = databases.Reader.Close()
		_ = databases.Writer.Close()
	})
	for _, statement := range strings.Split(testSchema, ";") {
		if strings.TrimSpace(statement) == "" {
			continue
		}
		if _, err := databases.Writer.ExecContext(ctx, statement); err != nil {
			t.Fatalf("create schema: %v\n%s", err, statement)
		}
	}
	for _, statement := range []string{
		`INSERT INTO books(id) VALUES (1), (2)`,
		`INSERT INTO wordbooks(id,user_id,name,archived,is_default,deleted_at) VALUES
			(10,42,'Default',0,1,NULL),(11,42,'Archive',1,0,NULL),
			(12,99,'Foreign',0,1,NULL),(13,42,'Other',0,0,NULL)`,
		`INSERT INTO wordbook_entries(id,wordbook_id,kind,text,source) VALUES
			(100,10,'word','Apple','{"book_id":1}'),
			(101,11,'phrase','apple','{"book_id":1}'),
			(102,12,'word','apple','{"book_id":1}'),
			(103,10,'sentence','apple','{"book_id":1}'),
			(104,13,'word','apple','{"book_id":2}')`,
	} {
		if _, err := databases.Writer.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	dictionaries := &stubDictionary{}
	service := NewService(databases.Writer, databases.Reader, stubCatalog{book: catalog.Book{
		ID: 1, Title: "Book", Files: []catalog.BookFile{{ID: 11}},
	}}, dictionaries)
	return &wordsFixture{
		service: service,
		writer:  databases.Writer,
		dict:    dictionaries,
		viewer:  catalog.Viewer{UserID: 42},
		fileID:  11,
	}
}

func (f *wordsFixture) input(text string) LookupInput {
	fileID := f.fileID
	return LookupInput{
		Text: text, Kind: "word", From: dictionary.Lang("en"), To: dictionary.Lang("zh"),
		Source: LookupSource{
			BookFileID: &fileID,
			Locator:    json.RawMessage(`{"type":"pdf","page":2}`),
			Fraction:   0.25,
			Chapter:    "One",
		},
	}
}

func TestLookupAggregatesWordsSourcesAndWordbooks(t *testing.T) {
	f := newWordsFixture(t)
	ctx := context.Background()
	english, chinese, japanese := dictionary.Lang("en"), dictionary.Lang("zh"), dictionary.Lang("ja")
	f.dict.result = dictionary.Result{
		Query: "Apple", Term: "Apple", From: english, To: chinese,
		Entries: []dictionary.Entry{
			{
				From: english, To: chinese, Source: "mw", SourceName: "Merriam-Webster",
				Headword: "apple", PartOfSpeech: "noun", Definitions: []string{"fruit"}, Match: dictionary.MatchExact,
			},
			{
				From: english, To: chinese, Source: "oxford", SourceName: "Oxford",
				Headword: "apple", PartOfSpeech: "noun", Definitions: []string{"pome"}, Match: dictionary.MatchExact,
			},
		},
	}
	output, err := f.service.Lookup(ctx, f.viewer, 1, f.input("Apple"))
	if err != nil {
		t.Fatal(err)
	}
	if !output.Recorded || output.Word == nil || output.Word.LookupCount != 1 || output.Word.Status != "ok" {
		t.Fatalf("first lookup = %+v", output)
	}
	if len(output.Word.Entries) != 2 || len(output.Word.Wordbooks) != 3 ||
		output.Word.Wordbooks[0].Name != "Default" || output.Word.Wordbooks[1].Name != "Archive" ||
		output.Word.Wordbooks[2].Name != "Other" {
		t.Fatalf("first lookup sources/wordbooks = %+v", output.Word)
	}

	f.dict.result = dictionary.Result{Query: "apple", Term: "apple", From: english, To: japanese, Entries: []dictionary.Entry{}}
	second := f.input("apple")
	second.To = japanese
	output, err = f.service.Lookup(ctx, f.viewer, 1, second)
	if err != nil {
		t.Fatal(err)
	}
	if output.Word == nil || output.Word.LookupCount != 2 || output.Word.Status != "no_result" ||
		len(output.Word.Entries) != 2 || len(output.Word.Wordbooks) != 3 {
		t.Fatalf("second lookup = %+v", output.Word)
	}

	f.dict.result = dictionary.Result{
		Query: "apple", Term: "apple", From: japanese, To: english,
		Entries: []dictionary.Entry{{
			From: japanese, To: english, Source: "jmdict", SourceName: "JMdict",
			Headword: "apple", Definitions: []string{"ringo"}, Match: dictionary.MatchExact,
		}},
	}
	third := f.input("apple")
	third.From, third.To = japanese, english
	output, err = f.service.Lookup(ctx, f.viewer, 1, third)
	if err != nil {
		t.Fatal(err)
	}
	if output.Word == nil || output.Word.LookupCount != 3 || output.Word.Status != "ok" || len(output.Word.Entries) != 3 {
		t.Fatalf("third lookup = %+v", output.Word)
	}

	page, err := f.service.List(ctx, f.viewer, 1, ListOptions{PageOptions: catalog.PageOptions{Limit: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].LookupCount != 3 || page.NextCursor != nil ||
		page.Total != 1 || page.MaxWords != MaxWordsPerBook {
		t.Fatalf("page = %+v", page)
	}

	bad := f.input("A sentence.")
	bad.Kind = "sentence"
	if _, err := f.service.Lookup(ctx, f.viewer, 1, bad); !errors.Is(err, catalog.ErrInvalid) {
		t.Fatalf("sentence lookup error = %v", err)
	}

	if err := f.service.Delete(ctx, f.viewer, 1, page.Items[0].ID); err != nil {
		t.Fatal(err)
	}
	page, err = f.service.List(ctx, f.viewer, 1, ListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 0 || len(page.Items) != 0 {
		t.Fatalf("page after delete = %+v", page)
	}
}

func TestListPagesLookupHistory(t *testing.T) {
	f := newWordsFixture(t)
	ctx := context.Background()
	for _, text := range []string{"alpha", "beta", "gamma"} {
		if _, err := f.service.Lookup(ctx, f.viewer, 1, f.input(text)); err != nil {
			t.Fatal(err)
		}
	}
	first, err := f.service.List(ctx, f.viewer, 1, ListOptions{PageOptions: catalog.PageOptions{Limit: 2}})
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Items) != 2 || first.NextCursor == nil || first.Total != 3 {
		t.Fatalf("first page = %+v", first)
	}
	second, err := f.service.List(ctx, f.viewer, 1, ListOptions{PageOptions: catalog.PageOptions{Limit: 2, Cursor: *first.NextCursor}})
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Items) != 1 || second.NextCursor != nil || second.Total != 3 {
		t.Fatalf("second page = %+v", second)
	}
	seen := map[int64]bool{}
	for _, word := range append(first.Items, second.Items...) {
		if seen[word.ID] {
			t.Fatalf("duplicate word across pages: %+v", first.Items)
		}
		seen[word.ID] = true
	}
}

func TestListSearchesWordsAndChapters(t *testing.T) {
	f := newWordsFixture(t)
	ctx := context.Background()
	for _, text := range []string{"alpha", "beta", "gamma"} {
		if _, err := f.service.Lookup(ctx, f.viewer, 1, f.input(text)); err != nil {
			t.Fatal(err)
		}
	}

	page, err := f.service.List(ctx, f.viewer, 1, ListOptions{Query: "BET"})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 1 || len(page.Items) != 1 || page.Items[0].Text != "beta" {
		t.Fatalf("text search = %+v", page)
	}

	page, err = f.service.List(ctx, f.viewer, 1, ListOptions{Query: "one"})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 3 || len(page.Items) != 3 {
		t.Fatalf("chapter search = %+v", page)
	}

	page, err = f.service.List(ctx, f.viewer, 1, ListOptions{Query: "%"})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 0 || len(page.Items) != 0 {
		t.Fatalf("literal search wildcard = %+v", page)
	}
}

func TestLookupStopsAtBookCap(t *testing.T) {
	f := newWordsFixture(t)
	ctx := context.Background()
	tx, err := f.writer.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < MaxWordsPerBook; i++ {
		text := fmt.Sprintf("seed %d", i)
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO dictionary_words(
				user_id, book_id, text, text_key, kind, lookup_count, status, locator, fraction,
				chapter, first_looked_at, last_looked_at, updated_at
			) VALUES (42, 1, ?, ?, 'word', 1, 'ok', '{}', 0, '', 0, 0, 0)`, text, text); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	output, err := f.service.Lookup(ctx, f.viewer, 1, f.input("apple"))
	if err != nil {
		t.Fatal(err)
	}
	if !output.LimitReached || output.Recorded || output.Word != nil {
		t.Fatalf("cap output = %+v", output)
	}
}
