// Package words stores per-book dictionary lookup history and dictionary snapshots.
package words

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"

	"pandalibrary/internal/catalog"
	"pandalibrary/internal/dictionary"
)

const (
	MaxWordsPerBook = 1000
	defaultPageSize = 50
	maxPageSize     = 100
	maxCursorBytes  = 4096
	cursorKind      = "book_words"
)

// LookupSource records where the reader was when the lookup happened.
type LookupSource struct {
	BookFileID *int64          `json:"book_file_id"`
	Locator    json.RawMessage `json:"locator"`
	Fraction   float64         `json:"fraction"`
	Chapter    string          `json:"chapter,omitempty"`
}

// LookupInput is one dictionary lookup attempt.
type LookupInput struct {
	Text   string          `json:"text"`
	Kind   string          `json:"kind"`
	From   dictionary.Lang `json:"from"`
	To     dictionary.Lang `json:"to"`
	Source LookupSource    `json:"source"`
}

// LookupOutput returns the live result plus the recorded history row.
type LookupOutput struct {
	Result       dictionary.Result `json:"result"`
	Word         *Word             `json:"word"`
	Recorded     bool              `json:"recorded"`
	LimitReached bool              `json:"limit_reached"`
}

// ListOptions filters one bounded page of a viewer's lookup history.
type ListOptions struct {
	catalog.PageOptions
	Query string
}

// CaptureInput records a word or phrase saved into a wordbook without a separate
// dictionary lookup. Entries are the snapshots the wordbook already collected.
type CaptureInput struct {
	Text    string
	Kind    string
	Source  LookupSource
	Entries []dictionary.Entry
}

// Entry is one stored dictionary snapshot.
type Entry struct {
	dictionary.Entry
	LastSeenAt string `json:"last_seen_at"`
}

// Wordbook identifies a wordbook containing the looked-up text.
type Wordbook struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Archived bool   `json:"archived"`
}

// Word is one distinct word or phrase looked up in a book.
type Word struct {
	ID            int64        `json:"id"`
	BookID        int64        `json:"book_id"`
	Text          string       `json:"text"`
	Kind          string       `json:"kind"`
	LookupCount   int64        `json:"lookup_count"`
	Status        string       `json:"status"`
	Source        LookupSource `json:"source"`
	Entries       []Entry      `json:"entries"`
	Wordbooks     []Wordbook   `json:"wordbooks"`
	FirstLookedAt string       `json:"first_looked_at"`
	LastLookedAt  string       `json:"last_looked_at"`
}

// Page is one cursor page of lookup history.
type Page struct {
	Items      []Word  `json:"items"`
	NextCursor *string `json:"next_cursor"`
	Total      int     `json:"total"`
	MaxWords   int     `json:"max_words"`
}

type Catalog interface {
	GetBook(context.Context, catalog.Viewer, int64) (catalog.Book, error)
}

type Dictionary interface {
	Lookup(context.Context, dictionary.Query) (dictionary.Result, error)
}

type Service struct {
	writer     *sql.DB
	reader     *sql.DB
	catalog    Catalog
	dictionary Dictionary
}

func NewService(writer, reader *sql.DB, books Catalog, dictionaries Dictionary) *Service {
	return &Service{writer: writer, reader: reader, catalog: books, dictionary: dictionaries}
}

func invalid(message string) error { return fmt.Errorf("%w: %s", catalog.ErrInvalid, message) }

func nowMillis() int64 { return time.Now().UTC().UnixMilli() }

func formatMillis(value int64) string {
	return time.UnixMilli(value).UTC().Format(time.RFC3339Nano)
}

func timeFromMillis(value string) int64 {
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return 0
	}
	return parsed.UnixMilli()
}

func keyForText(text string) string {
	return cases.Fold().String(norm.NFC.String(strings.Join(strings.Fields(text), " ")))
}

func normalizeQuery(text string) (string, string, error) {
	collapsed := strings.Join(strings.Fields(text), " ")
	if collapsed == "" || utf8.RuneCountInString(collapsed) > dictionary.MaxQueryRunes {
		return "", "", invalid(fmt.Sprintf("the query must contain 1 to %d characters", dictionary.MaxQueryRunes))
	}
	return collapsed, keyForText(collapsed), nil
}

func normalizeSource(input LookupSource, book catalog.Book) (LookupSource, error) {
	locator := input.Locator
	if len(bytes.TrimSpace(locator)) == 0 {
		locator = json.RawMessage(`{}`)
	}
	if len(locator) > 65536 || !json.Valid(locator) || bytes.Equal(bytes.TrimSpace(locator), []byte("null")) {
		return LookupSource{}, invalid("source locator is invalid")
	}
	if math.IsNaN(input.Fraction) || math.IsInf(input.Fraction, 0) || input.Fraction < 0 || input.Fraction > 1 {
		return LookupSource{}, invalid("source fraction is invalid")
	}
	chapter := strings.TrimSpace(input.Chapter)
	if utf8.RuneCountInString(chapter) > 2000 {
		return LookupSource{}, invalid("source chapter is too long")
	}
	if input.BookFileID != nil {
		if *input.BookFileID < 1 {
			return LookupSource{}, invalid("source file ID is invalid")
		}
		found := false
		for _, file := range book.Files {
			if file.ID == *input.BookFileID {
				found = true
				break
			}
		}
		if !found {
			return LookupSource{}, catalog.ErrNotFound
		}
	}
	return LookupSource{BookFileID: input.BookFileID, Locator: locator, Fraction: input.Fraction, Chapter: chapter}, nil
}

// Lookup runs one dictionary lookup, records the attempt, and returns the current history row.
// Valid lookups are recorded even when the provider fails or returns no entries.
func (s *Service) Lookup(ctx context.Context, viewer catalog.Viewer, bookID int64, input LookupInput) (LookupOutput, error) {
	if bookID < 1 {
		return LookupOutput{}, invalid("book ID is invalid")
	}
	book, err := s.catalog.GetBook(ctx, viewer, bookID)
	if err != nil {
		return LookupOutput{}, err
	}
	text, key, err := normalizeQuery(input.Text)
	if err != nil {
		return LookupOutput{}, err
	}
	if input.Kind != "word" && input.Kind != "phrase" {
		return LookupOutput{}, invalid("kind must be word or phrase")
	}
	from, fromOK := dictionary.ParseLang(string(input.From))
	to, toOK := dictionary.ParseLang(string(input.To))
	if !fromOK || !toOK {
		return LookupOutput{}, invalid("source and target languages must be en, zh or ja")
	}
	source, err := normalizeSource(input.Source, book)
	if err != nil {
		return LookupOutput{}, err
	}

	result, lookupErr := s.dictionary.Lookup(ctx, dictionary.Query{Text: text, From: from, To: to})
	if lookupErr != nil && !errors.Is(lookupErr, dictionary.ErrInvalid) &&
		!errors.Is(lookupErr, dictionary.ErrUnavailable) && !errors.Is(lookupErr, dictionary.ErrNotConfigured) {
		return LookupOutput{}, lookupErr
	}
	if lookupErr != nil {
		result = dictionary.Result{Query: text, Term: text, From: from, To: to, Entries: []dictionary.Entry{}}
	}
	result.Entries = normalizeEntries(result.Entries, from, to)
	status := "ok"
	if lookupErr != nil || len(result.Entries) == 0 {
		status = "no_result"
	}

	output, err := s.record(ctx, viewer.UserID, bookID, text, key, input.Kind, source, result.Entries, status, true)
	if err != nil {
		return LookupOutput{}, err
	}
	output.Result = result
	if lookupErr != nil {
		return output, lookupErr
	}
	return output, nil
}

// Record adds a wordbook capture to the same per-book history as dictionary
// lookups. It records the capture even when no dictionary entries were found.
func (s *Service) Record(ctx context.Context, viewer catalog.Viewer, bookID int64, input CaptureInput) (LookupOutput, error) {
	if bookID < 1 {
		return LookupOutput{}, invalid("book ID is invalid")
	}
	book, err := s.catalog.GetBook(ctx, viewer, bookID)
	if err != nil {
		return LookupOutput{}, err
	}
	text, key, err := normalizeQuery(input.Text)
	if err != nil {
		return LookupOutput{}, err
	}
	if input.Kind != "word" && input.Kind != "phrase" {
		return LookupOutput{}, invalid("kind must be word or phrase")
	}
	source, err := normalizeSource(input.Source, book)
	if err != nil {
		return LookupOutput{}, err
	}
	entries := normalizeEntries(input.Entries, "", "")
	status := "ok"
	if len(entries) == 0 {
		status = "no_result"
	}
	return s.record(ctx, viewer.UserID, bookID, text, key, input.Kind, source, entries, status, false)
}

func normalizeEntries(entries []dictionary.Entry, from, to dictionary.Lang) []dictionary.Entry {
	normalized := make([]dictionary.Entry, 0, len(entries))
	for _, entry := range entries {
		parsedFrom, fromOK := dictionary.ParseLang(string(entry.From))
		if !fromOK {
			if from == "" {
				continue
			}
			parsedFrom = from
		}
		parsedTo, toOK := dictionary.ParseLang(string(entry.To))
		if !toOK {
			if to == "" {
				continue
			}
			parsedTo = to
		}
		entry.From, entry.To = parsedFrom, parsedTo
		switch entry.Match {
		case dictionary.MatchExact, dictionary.MatchLemma, dictionary.MatchPrefix:
		default:
			entry.Match = dictionary.MatchExact
		}
		if entry.Definitions == nil {
			entry.Definitions = []string{}
		}
		if entry.HiddenDefinitions == nil {
			entry.HiddenDefinitions = []string{}
		}
		normalized = append(normalized, entry)
	}
	return normalized
}

func (s *Service) record(
	ctx context.Context, userID, bookID int64, text, key, kind string,
	source LookupSource, entries []dictionary.Entry, status string, incrementCount bool,
) (LookupOutput, error) {
	stamp := nowMillis()
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return LookupOutput{}, err
	}
	defer tx.Rollback()

	var id int64
	err = tx.QueryRowContext(ctx,
		`SELECT id FROM dictionary_words WHERE user_id = ? AND book_id = ? AND text_key = ?`,
		userID, bookID, key).Scan(&id)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		result, insertErr := tx.ExecContext(ctx, `
			INSERT INTO dictionary_words(
				user_id, book_id, text, text_key, kind, lookup_count, status,
				book_file_id, locator, fraction, chapter, first_looked_at, last_looked_at, updated_at
			)
			SELECT ?, ?, ?, ?, ?, 1, ?, ?, ?, ?, ?, ?, ?, ?
			WHERE (SELECT count(*) FROM dictionary_words WHERE user_id = ? AND book_id = ?) < ?`,
			userID, bookID, text, key, kind, status,
			nullableID(source.BookFileID), string(source.Locator), source.Fraction, source.Chapter,
			stamp, stamp, stamp, userID, bookID, MaxWordsPerBook)
		if insertErr != nil {
			return LookupOutput{}, fmt.Errorf("insert dictionary word: %w", insertErr)
		}
		inserted, rowsErr := result.RowsAffected()
		if rowsErr != nil {
			return LookupOutput{}, rowsErr
		}
		if inserted == 0 {
			return LookupOutput{LimitReached: true}, nil
		}
		id, err = result.LastInsertId()
		if err != nil {
			return LookupOutput{}, err
		}
	case err != nil:
		return LookupOutput{}, err
	default:
		increment := 0
		if incrementCount {
			increment = 1
		}
		_, err = tx.ExecContext(ctx, `
			UPDATE dictionary_words
			SET text = ?, kind = ?, lookup_count = lookup_count + ?, status = ?,
				book_file_id = ?, locator = ?, fraction = ?, chapter = ?,
				last_looked_at = ?, updated_at = ?
			WHERE id = ?`,
			text, kind, increment, status, nullableID(source.BookFileID), string(source.Locator),
			source.Fraction, source.Chapter, stamp, stamp, id)
		if err != nil {
			return LookupOutput{}, fmt.Errorf("update dictionary word: %w", err)
		}
	}

	for _, entry := range entries {
		if err := upsertEntry(ctx, tx, id, entry, stamp); err != nil {
			return LookupOutput{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return LookupOutput{}, err
	}
	word, err := s.loadWord(ctx, userID, id)
	if err != nil {
		return LookupOutput{}, err
	}
	return LookupOutput{Word: &word, Recorded: true}, nil
}

func nullableID(value *int64) any {
	if value == nil {
		return nil
	}
	return *value
}

func entryKey(entry dictionary.Entry) string {
	payload, _ := json.Marshal([]any{
		entry.From, entry.To, entry.Source, entry.Headword, entry.Reading, entry.PartOfSpeech,
	})
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

func truncateRunes(value string, maximum int) string {
	if utf8.RuneCountInString(value) <= maximum {
		return value
	}
	return string([]rune(value)[:maximum])
}

func upsertEntry(ctx context.Context, tx *sql.Tx, wordID int64, entry dictionary.Entry, stamp int64) error {
	entry.Source = truncateRunes(strings.TrimSpace(entry.Source), 200)
	entry.Headword = truncateRunes(strings.TrimSpace(entry.Headword), 2000)
	if entry.Source == "" || entry.Headword == "" {
		return nil
	}
	entry.SourceName = truncateRunes(entry.SourceName, 1000)
	entry.Reading = truncateRunes(entry.Reading, 2000)
	entry.PartOfSpeech = truncateRunes(entry.PartOfSpeech, 1000)
	entry.AudioURL = truncateRunes(entry.AudioURL, 2000)
	match := string(entry.Match)
	if match == "" {
		match = string(dictionary.MatchExact)
	}
	definitions, err := json.Marshal(entry.Definitions)
	if err != nil {
		return err
	}
	hidden, err := json.Marshal(entry.HiddenDefinitions)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO dictionary_word_entries(
			word_id, entry_key, from_lang, to_lang, source, source_name, headword, reading,
			part_of_speech, definitions, hidden_definitions, audio_url, match_kind, last_seen_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(word_id, entry_key) DO UPDATE SET
			source_name = excluded.source_name,
			definitions = excluded.definitions,
			hidden_definitions = excluded.hidden_definitions,
			audio_url = excluded.audio_url,
			match_kind = excluded.match_kind,
			last_seen_at = excluded.last_seen_at`,
		wordID, entryKey(entry), string(entry.From), string(entry.To), entry.Source, entry.SourceName,
		entry.Headword, entry.Reading, entry.PartOfSpeech, string(definitions), string(hidden),
		entry.AudioURL, match, stamp)
	if err != nil {
		return fmt.Errorf("upsert dictionary entry: %w", err)
	}
	return nil
}

const wordColumns = `id, book_id, text, text_key, kind, lookup_count, status, book_file_id,
	locator, fraction, chapter, first_looked_at, last_looked_at`

func scanWord(row interface{ Scan(...any) error }) (word Word, key string, err error) {
	var fileID sql.NullInt64
	var locator string
	var first, last int64
	err = row.Scan(&word.ID, &word.BookID, &word.Text, &key, &word.Kind, &word.LookupCount,
		&word.Status, &fileID, &locator, &word.Source.Fraction, &word.Source.Chapter, &first, &last)
	if errors.Is(err, sql.ErrNoRows) {
		return Word{}, "", catalog.ErrNotFound
	}
	if err != nil {
		return Word{}, "", err
	}
	if fileID.Valid {
		word.Source.BookFileID = &fileID.Int64
	}
	word.Source.Locator = json.RawMessage(locator)
	word.FirstLookedAt = formatMillis(first)
	word.LastLookedAt = formatMillis(last)
	word.Entries = []Entry{}
	word.Wordbooks = []Wordbook{}
	return word, key, nil
}

func (s *Service) loadWord(ctx context.Context, userID, id int64) (Word, error) {
	word, key, err := scanWord(s.writer.QueryRowContext(ctx,
		"SELECT "+wordColumns+" FROM dictionary_words WHERE id = ? AND user_id = ?", id, userID))
	if err != nil {
		return Word{}, err
	}
	entries, err := loadEntries(ctx, s.writer, []int64{id})
	if err != nil {
		return Word{}, err
	}
	word.Entries = entries[id]
	if word.Entries == nil {
		word.Entries = []Entry{}
	}
	books, err := s.wordbookRefs(ctx, userID, []string{key})
	if err != nil {
		return Word{}, err
	}
	word.Wordbooks = books[key]
	if word.Wordbooks == nil {
		word.Wordbooks = []Wordbook{}
	}
	return word, nil
}

func loadEntries(ctx context.Context, database *sql.DB, ids []int64) (map[int64][]Entry, error) {
	result := make(map[int64][]Entry, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	// #nosec G202 -- placeholders emits only ? characters; all word IDs are bound through args
	rows, err := database.QueryContext(ctx, `
		SELECT word_id, from_lang, to_lang, source, source_name, headword, reading, part_of_speech,
			definitions, hidden_definitions, audio_url, match_kind, last_seen_at
		FROM dictionary_word_entries
		WHERE word_id IN (`+placeholders+`)
		ORDER BY word_id, from_lang, to_lang, source, headword, id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var wordID, seen int64
		var entry dictionary.Entry
		var from, to, definitions, hidden, match string
		if err := rows.Scan(&wordID, &from, &to, &entry.Source, &entry.SourceName, &entry.Headword,
			&entry.Reading, &entry.PartOfSpeech, &definitions, &hidden, &entry.AudioURL, &match, &seen); err != nil {
			return nil, err
		}
		entry.From, entry.To = dictionary.Lang(from), dictionary.Lang(to)
		entry.Match = dictionary.MatchKind(match)
		if err := json.Unmarshal([]byte(definitions), &entry.Definitions); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(hidden), &entry.HiddenDefinitions); err != nil {
			return nil, err
		}
		if entry.Definitions == nil {
			entry.Definitions = []string{}
		}
		result[wordID] = append(result[wordID], Entry{Entry: entry, LastSeenAt: formatMillis(seen)})
	}
	return result, rows.Err()
}

// wordbookRefs reports account-wide wordbook membership for looked-up text.
// The source book is metadata; a word saved manually or from another book still counts.
func (s *Service) wordbookRefs(ctx context.Context, userID int64, keys []string) (map[string][]Wordbook, error) {
	wanted := make(map[string]bool, len(keys))
	for _, key := range keys {
		wanted[key] = true
	}
	result := make(map[string][]Wordbook, len(keys))
	rows, err := s.reader.QueryContext(ctx, `
		SELECT w.id, w.name, w.archived, e.text
		FROM wordbook_entries e
		JOIN wordbooks w ON w.id = e.wordbook_id
		WHERE w.user_id = ? AND w.deleted_at IS NULL AND e.deleted_at IS NULL AND e.kind IN ('word', 'phrase')
		ORDER BY w.is_default DESC, w.id, e.id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seen := make(map[string]map[int64]bool)
	for rows.Next() {
		var book Wordbook
		var text string
		if err := rows.Scan(&book.ID, &book.Name, &book.Archived, &text); err != nil {
			return nil, err
		}
		key := keyForText(text)
		if !wanted[key] {
			continue
		}
		if seen[key] == nil {
			seen[key] = make(map[int64]bool)
		}
		if seen[key][book.ID] {
			continue
		}
		seen[key][book.ID] = true
		result[key] = append(result[key], book)
	}
	return result, rows.Err()
}

// List returns the viewer's lookup history for one visible book, newest first.
func (s *Service) List(ctx context.Context, viewer catalog.Viewer, bookID int64, options ListOptions) (Page, error) {
	if _, err := s.catalog.GetBook(ctx, viewer, bookID); err != nil {
		return Page{}, err
	}
	search := strings.TrimSpace(options.Query)
	queryKey := ""
	if search != "" {
		if utf8.RuneCountInString(search) > 200 {
			return Page{}, invalid("search query is too long")
		}
		queryKey = keyForText(search)
	}
	limit, after, err := parsePage(options.PageOptions, viewer.UserID, bookID, queryKey)
	if err != nil {
		return Page{}, err
	}
	filters := "user_id = ? AND book_id = ?"
	filterArgs := []any{viewer.UserID, bookID}
	if queryKey != "" {
		filters += " AND (instr(text_key, ?) > 0 OR instr(lower(chapter), lower(?)) > 0)"
		filterArgs = append(filterArgs, queryKey, search)
	}
	query := "SELECT " + wordColumns + " FROM dictionary_words WHERE " + filters
	args := append([]any{}, filterArgs...)
	if after != nil {
		query += " AND (last_looked_at < ? OR (last_looked_at = ? AND id < ?))"
		args = append(args, after.Time, after.Time, after.ID)
	}
	query += " ORDER BY last_looked_at DESC, id DESC LIMIT ?"
	args = append(args, limit+1)

	rows, err := s.reader.QueryContext(ctx, query, args...)
	if err != nil {
		return Page{}, err
	}
	items := []Word{}
	keys := []string{}
	for rows.Next() {
		word, key, err := scanWord(rows)
		if err != nil {
			_ = rows.Close()
			return Page{}, err
		}
		items = append(items, word)
		keys = append(keys, key)
	}
	if err := rows.Close(); err != nil {
		return Page{}, err
	}
	var next *string
	if len(items) > limit {
		token, err := encodeCursor(cursor{
			Version: 1, Kind: cursorKind,
			Scope: scope(viewer.UserID, bookID),
			Query: queryKey,
			Time:  timeFromMillis(items[limit-1].LastLookedAt),
			ID:    items[limit-1].ID,
		})
		if err != nil {
			return Page{}, err
		}
		items = items[:limit]
		keys = keys[:limit]
		next = &token
	}
	ids := make([]int64, len(items))
	for i := range items {
		ids[i] = items[i].ID
	}
	entries, err := loadEntries(ctx, s.reader, ids)
	if err != nil {
		return Page{}, err
	}
	books, err := s.wordbookRefs(ctx, viewer.UserID, keys)
	if err != nil {
		return Page{}, err
	}
	for i := range items {
		if entries[items[i].ID] != nil {
			items[i].Entries = entries[items[i].ID]
		}
		if books[keys[i]] != nil {
			items[i].Wordbooks = books[keys[i]]
		}
	}
	var total int
	if err := s.reader.QueryRowContext(ctx,
		`SELECT count(*) FROM dictionary_words WHERE `+filters, filterArgs...).Scan(&total); err != nil {
		return Page{}, err
	}
	return Page{Items: items, NextCursor: next, Total: total, MaxWords: MaxWordsPerBook}, nil
}

// Delete removes one lookup history row. Dictionary snapshots cascade; wordbook entries stay.
func (s *Service) Delete(ctx context.Context, viewer catalog.Viewer, bookID, wordID int64) error {
	if bookID < 1 || wordID < 1 {
		return invalid("word ID is invalid")
	}
	if _, err := s.catalog.GetBook(ctx, viewer, bookID); err != nil {
		return err
	}
	result, err := s.writer.ExecContext(ctx,
		`DELETE FROM dictionary_words WHERE id = ? AND user_id = ? AND book_id = ?`,
		wordID, viewer.UserID, bookID)
	if err != nil {
		return err
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if deleted == 0 {
		return catalog.ErrNotFound
	}
	return nil
}

type cursor struct {
	Version int    `json:"v"`
	Kind    string `json:"k"`
	Scope   string `json:"s"`
	Query   string `json:"q,omitempty"`
	Time    int64  `json:"t"`
	ID      int64  `json:"i"`
}

func scope(userID, bookID int64) string { return fmt.Sprintf("%d:%d", userID, bookID) }

func parsePage(options catalog.PageOptions, userID, bookID int64, query string) (int, *cursor, error) {
	limit := options.Limit
	if limit == 0 {
		limit = defaultPageSize
	}
	if limit < 1 || limit > maxPageSize {
		return 0, nil, invalid("limit must be between 1 and 100")
	}
	if options.Cursor == "" {
		return limit, nil, nil
	}
	if len(options.Cursor) > maxCursorBytes {
		return 0, nil, invalid("cursor is invalid")
	}
	raw, err := base64.RawURLEncoding.DecodeString(options.Cursor)
	if err != nil || len(raw) > maxCursorBytes {
		return 0, nil, invalid("cursor is invalid")
	}
	var result cursor
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil {
		return 0, nil, invalid("cursor is invalid")
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF || result.Version != 1 || result.Kind != cursorKind ||
		result.Scope != scope(userID, bookID) || result.Query != query || result.Time < 0 || result.ID < 1 {
		return 0, nil, invalid("cursor does not match this list")
	}
	return limit, &result, nil
}

func encodeCursor(value cursor) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}
