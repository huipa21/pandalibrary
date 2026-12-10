package reading

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pandalibrary/internal/db"
	"pandalibrary/internal/db/migrations"
	"pandalibrary/internal/testutil"
)

type readingFixture struct {
	service *Service
	db      *db.DB
}

func newReadingFixture(t *testing.T) readingFixture {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "reading.db")
	databases, err := db.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := databases.Close(); err != nil {
			t.Errorf("close databases: %v", err)
		}
	})
	runner, err := migrations.NewRunner(
		databases.Writer, path, migrations.Files(), migrations.Options{AutoMigrate: true},
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := runner.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if err := testutil.RelaxSinglePublicLibrary(ctx, databases.Writer); err != nil {
		t.Fatal(err)
	}
	service, err := NewService(databases.Writer, databases.Reader)
	if err != nil {
		t.Fatal(err)
	}
	service.now = func() time.Time { return time.UnixMilli(2000).UTC() }
	statements := []string{
		`INSERT INTO users (id, username, password_hash, role, created_at, updated_at) VALUES
			(1, 'admin', 'x', 'admin', 1, 1),
			(2, 'reader', 'x', 'user', 1, 1),
			(3, 'other', 'x', 'user', 1, 1)`,
		`INSERT INTO libraries (id, name, slug, kind, personal_owner_id, created_at, updated_at) VALUES
			(10, 'Main', 'main', 'public', NULL, 1, 1),
			(20, 'Private', 'private', 'public', NULL, 1, 1),
			(30, 'Private Shelf', 'personal-2', 'personal', 2, 1, 1)`,
		// Hidden rows are only valid for a user's own private book in their personal
		// library (migration 00042), so book 102 lives on user 2's private shelf.
		`INSERT INTO books (id, library_id, title, sort_title, owner_id, visibility, created_at, updated_at) VALUES
			(101, 10, 'Visible', 'visible', NULL, 'library', 1, 1),
			(102, 30, 'Hidden', 'hidden', 2, 'private', 1, 1),
			(103, 20, 'Private', 'private', NULL, 'library', 1, 1)`,
		`INSERT INTO book_hidden (user_id, book_id, hidden_by, created_at) VALUES (2, 102, 2, 1)`,
		`INSERT INTO book_files (id, book_id, sha256, format, size_bytes, original_filename, created_at)
			VALUES (201, 101, 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
			        'epub', 1, 'book.epub', 1)`,
	}
	for _, statement := range statements {
		if _, err := databases.Writer.ExecContext(ctx, statement); err != nil {
			t.Fatalf("seed reading fixture: %v", err)
		}
	}
	return readingFixture{service: service, db: databases}
}

func mutation(entity, id, key, op, data string, updatedAt int64) Mutation {
	return Mutation{
		Entity: entity, ID: id, Key: key, Op: op, Data: json.RawMessage(data), UpdatedAt: &updatedAt,
	}
}

func TestReadingVisibilityOwnershipAndEmptyState(t *testing.T) {
	fixture := newReadingFixture(t)
	ctx := context.Background()
	visible, err := fixture.service.GetBookState(ctx, Viewer{UserID: 2}, 101)
	if err != nil || visible.UserBook != nil || visible.Progress != nil ||
		visible.Highlights == nil {
		t.Fatalf("empty visible state = %+v, %v", visible, err)
	}
	for _, bookID := range []int64{102, 999} {
		if _, err := fixture.service.GetBookState(ctx, Viewer{UserID: 2}, bookID); !errors.Is(err, ErrNotFound) {
			t.Errorf("GetBookState(%d) error = %v, want not found", bookID, err)
		}
	}
	// Book 103 lives in another public library and is readable by every signed-in user.
	if state, err := fixture.service.GetBookState(ctx, Viewer{UserID: 2}, 103); err != nil ||
		state.UserBook != nil || state.Progress != nil || state.Highlights == nil {
		t.Fatalf("cross-library state = %+v, %v", state, err)
	}
	response, err := fixture.service.Push(ctx, Viewer{UserID: 2}, PushRequest{Mutations: []Mutation{
		mutation("user_books", "", "103", "upsert",
			`{"status":"reading","book_id":103}`, 1000),
	}})
	if err != nil || response.Results[0].Status != "applied" {
		t.Fatalf("write to cross-library book = %+v, %v", response, err)
	}
}

func TestNotesEntityIsRejectedAsMerged(t *testing.T) {
	fixture := newReadingFixture(t)
	ctx := context.Background()
	viewer := Viewer{UserID: 2}
	const noteID = "018f0f7e-7b00-7000-8000-000000000002"
	result, err := fixture.service.Push(ctx, viewer, PushRequest{Mutations: []Mutation{
		mutation("notes", noteID, "", "upsert",
			`{"book_id":101,"highlight_id":"018f0f7e-7b00-7000-8000-000000000004","body_md":"merged"}`, 1000),
		mutation("notes", noteID, "", "delete", `{}`, 1000),
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Results) != 2 {
		t.Fatalf("expected two mutation results, got %+v", result.Results)
	}
	for _, row := range result.Results {
		if row.Status != "rejected" || row.Reason != "notes are merged into highlights" {
			t.Fatalf("note mutation = %+v", row)
		}
	}
	// The rejection precedes the purged-row lookup, so the dropped notes table is never queried.
	var tables int
	if err := fixture.db.Reader.QueryRowContext(ctx,
		`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'notes'`).Scan(&tables); err != nil || tables != 0 {
		t.Fatalf("notes table = %d, %v", tables, err)
	}
}

func TestPushLWWClockClampPullAndAnnotationCascade(t *testing.T) {
	fixture := newReadingFixture(t)
	ctx := context.Background()
	viewer := Viewer{UserID: 2}
	highlightID := "018f0f7e-7b00-7000-8000-000000000001"
	push, err := fixture.service.Push(ctx, viewer, PushRequest{Mutations: []Mutation{
		mutation("user_books", "", "101", "upsert",
			`{"status":"reading","rating":8,"book_id":101}`, 9000),
		mutation("reading_progress", "", "101", "upsert",
			`{"book_id":101,"source":"web","locator":{"cfi":"a"},"percentage":0.4}`, 1200),
		mutation("highlights", highlightID, "", "upsert",
			`{"book_id":101,"locator":{"cfi":"b"},"position":0.4,"text":"alpha highlight","color":"yellow","body_md":"alpha comment"}`, 1800),
	}})
	if err != nil {
		t.Fatal(err)
	}
	for i, result := range push.Results {
		if result.Status != "applied" {
			t.Fatalf("initial mutation %d = %+v", i, result)
		}
	}
	state, err := fixture.service.GetBookState(ctx, viewer, 101)
	if err != nil || state.UserBook == nil || state.Progress == nil ||
		state.UserBook.UpdatedAt.UnixMilli() != 2000 || state.Progress.UpdatedAt.UnixMilli() != 1200 ||
		len(state.Highlights) != 1 || state.Highlights[0].BodyMD != "alpha comment" {
		t.Fatalf("book state after push = %+v, %v", state, err)
	}
	tied, err := fixture.service.Push(ctx, viewer, PushRequest{Mutations: []Mutation{
		mutation("user_books", "", "101", "upsert", `{"status":"finished","book_id":101}`, 2000),
	}})
	if err != nil || tied.Results[0].Status != "stale" {
		t.Fatalf("timestamp tie = %+v, %v", tied, err)
	}
	future, err := fixture.service.Push(ctx, viewer, PushRequest{Mutations: []Mutation{
		mutation("reading_progress", "", "101", "upsert",
			`{"book_id":101,"source":"web","percentage":0.8}`, 9000),
	}})
	if err != nil || future.Results[0].Status != "applied" {
		t.Fatalf("future timestamp mutation = %+v, %v", future, err)
	}
	state, err = fixture.service.GetBookState(ctx, viewer, 101)
	if err != nil || state.Progress == nil || state.Progress.UpdatedAt.UnixMilli() != 2000 ||
		state.Progress.Percentage != 0.8 {
		t.Fatalf("clamped progress = %+v, %v", state.Progress, err)
	}
	duplicateSessionID := "018f0f7e-7b00-7000-8000-000000000003"
	session := mutation("reading_sessions", duplicateSessionID, "", "upsert",
		`{"book_id":101,"source":"web","started_at":1900,"ended_at":3000,"active_seconds":90}`, 1500)
	first, err := fixture.service.Push(ctx, viewer, PushRequest{Mutations: []Mutation{session}})
	if err != nil || first.Results[0].Status != "applied" {
		t.Fatalf("session insert = %+v, %v", first, err)
	}
	second, err := fixture.service.Push(ctx, viewer, PushRequest{Mutations: []Mutation{session}})
	if err != nil || second.Results[0].Status != "stale" {
		t.Fatalf("session duplicate = %+v, %v", second, err)
	}
	var sessionStart, sessionEnd int64
	if err := fixture.db.Reader.QueryRowContext(ctx,
		`SELECT started_at, ended_at FROM reading_sessions WHERE id = ?`, duplicateSessionID,
	).Scan(&sessionStart, &sessionEnd); err != nil || sessionStart != 1900 || sessionEnd != 2000 {
		t.Fatalf("clamped session times = (%d, %d), %v", sessionStart, sessionEnd, err)
	}
	search, err := fixture.service.SearchAnnotations(ctx, viewer, "alpha", "")
	if err != nil || len(search) != 1 || search[0].Kind != "comment" || search[0].Content != "alpha comment" ||
		search[0].Anchor != "alpha highlight" || search[0].HighlightID == nil || *search[0].HighlightID != highlightID {
		t.Fatalf("annotation FTS results = %+v, %v", search, err)
	}
	cursor, err := fixture.service.Pull(ctx, viewer, 0)
	if err != nil || cursor.Cursor == 0 || len(cursor.UserBooks) != 1 ||
		len(cursor.Progress) != 1 || len(cursor.Highlights) != 1 ||
		cursor.UserBooks[0].UpdatedAt.UnixMilli() != 2000 {
		t.Fatalf("pull snapshot = %+v, %v", cursor, err)
	}
	deleteResult, err := fixture.service.Push(ctx, viewer, PushRequest{Mutations: []Mutation{
		mutation("highlights", highlightID, "", "delete", `{}`, 1900),
	}})
	if err != nil || deleteResult.Results[0].Status != "applied" {
		t.Fatalf("highlight deletion = %+v, %v", deleteResult, err)
	}
	state, err = fixture.service.GetBookState(ctx, viewer, 101)
	if err != nil || len(state.Highlights) != 0 {
		t.Fatalf("state after highlight tombstone = %+v, %v", state, err)
	}
	search, err = fixture.service.SearchAnnotations(ctx, viewer, "alpha", "")
	if err != nil || len(search) != 0 {
		t.Fatalf("search after tombstone = %+v, %v", search, err)
	}
	olderEdit, err := fixture.service.Push(ctx, viewer, PushRequest{Mutations: []Mutation{
		mutation("highlights", highlightID, "", "upsert",
			`{"book_id":101,"locator":{"cfi":"b"},"position":0.4,"text":"alpha highlight","color":"yellow","body_md":"an older comment edit"}`, 1700),
	}})
	if err != nil || olderEdit.Results[0].Status != "stale" {
		t.Fatalf("older edit after tombstone = %+v, %v", olderEdit, err)
	}
	after, err := fixture.service.Pull(ctx, viewer, cursor.Cursor)
	if err != nil || len(after.Highlights) != 1 || after.Highlights[0].DeletedAt == nil {
		t.Fatalf("pull tombstones = %+v, %v", after, err)
	}
}

func TestPushRejectsForeignRowsAndFiltersSyncVisibility(t *testing.T) {
	fixture := newReadingFixture(t)
	ctx := context.Background()
	highlightIDs := []struct {
		id     string
		userID int64
		bookID int64
		text   string
		body   string
	}{
		{"018f0f7e-7b00-7000-8000-000000000004", 3, 101, "alpha foreign user", "alpha foreign comment"},
		{"018f0f7e-7b00-7000-8000-000000000005", 2, 102, "alpha hidden book", "alpha hidden comment"},
		{"018f0f7e-7b00-7000-8000-000000000006", 2, 103, "alpha inaccessible book", ""},
		{"018f0f7e-7b00-7000-8000-000000000007", 2, 101, "alpha visible", "alpha visible comment"},
		{"018f0f7e-7b00-7000-8000-00000000000c", 2, 101, "100% literal", ""},
	}
	for _, row := range highlightIDs {
		if _, err := fixture.db.Writer.ExecContext(ctx, `
			INSERT INTO highlights (id, user_id, book_id, locator, position, text, color, body_md, created_at, updated_at, rev)
			VALUES (?, ?, ?, '{"page":1}', 0.2, ?, 'yellow', ?, 10, 10, 1)
		`, row.id, row.userID, row.bookID, row.text, row.body); err != nil {
			t.Fatal(err)
		}
		if _, err := fixture.db.Writer.ExecContext(ctx, `
			INSERT INTO highlights_fts (rowid, text, body, user_id, book_id)
			SELECT seq, text, body_md, user_id, book_id FROM highlights WHERE id = ?
		`, row.id); err != nil {
			t.Fatal(err)
		}
	}
	result, err := fixture.service.Push(ctx, Viewer{UserID: 2}, PushRequest{Mutations: []Mutation{
		mutation("highlights", highlightIDs[0].id, "", "delete", `{}`, 100),
		mutation("notes", "018f0f7e-7b00-7000-8000-00000000000b", "", "delete", `{}`, 100),
		mutation("highlights", "018f0f7e-7b00-7000-8000-00000000000a", "", "upsert",
			`{"book_id":103,"locator":{"page":2},"position":0.1,"text":"private","color":"yellow"}`, 100),
		mutation("user_books", "", "102", "upsert",
			`{"status":"reading","book_id":102}`, 100),
	}})
	if err != nil || result.Results[0].Status != "rejected" ||
		result.Results[1].Reason != "notes are merged into highlights" ||
		result.Results[2].Status != "applied" || result.Results[3].Status != "rejected" {
		t.Fatalf("rejected hidden/foreign writes = %+v, %v", result, err)
	}
	// A private book on another user's personal shelf is invisible to admin even
	// with the admin flag, so the hidden-by-user-2 book cannot be written by admin.
	adminHidden, err := fixture.service.Push(ctx, Viewer{UserID: 1, IsAdmin: true}, PushRequest{Mutations: []Mutation{
		mutation("user_books", "", "102", "upsert", `{"status":"reading","book_id":102}`, 100),
	}})
	if err != nil || adminHidden.Results[0].Status != "rejected" {
		t.Fatalf("admin write to another user's private book = %+v, %v", adminHidden, err)
	}
	// Cross-user visibility still applies to shared-library books.
	adminRows, err := fixture.service.Push(ctx, Viewer{UserID: 1, IsAdmin: true}, PushRequest{Mutations: []Mutation{
		mutation("user_books", "", "101", "upsert", `{"status":"reading","book_id":101}`, 100),
	}})
	if err != nil || adminRows.Results[0].Status != "applied" {
		t.Fatalf("admin write to shared library book = %+v, %v", adminRows, err)
	}
	userPull, err := fixture.service.Pull(ctx, Viewer{UserID: 2}, 0)
	if err != nil || len(userPull.UserBooks) != 0 {
		t.Fatalf("user pull exposed hidden book = %+v, %v", userPull, err)
	}
	for _, test := range []struct {
		query string
		count int
	}{{"alpha", 2}, {"al", 3}} {
		results, err := fixture.service.SearchAnnotations(ctx, Viewer{UserID: 2}, test.query, "")
		if err != nil || len(results) != test.count {
			t.Fatalf("visible-only search %q = %+v, %v", test.query, results, err)
		}
		for _, row := range results {
			if row.BookID != 101 && row.BookID != 103 || row.Kind == "" {
				t.Errorf("search %q exposed an annotation: %+v", test.query, row)
			}
		}
		wildcardResults, err := fixture.service.SearchAnnotations(ctx, Viewer{UserID: 2}, "%", "")
		if err != nil || len(wildcardResults) != 1 || wildcardResults[0].Content != "100% literal" {
			t.Fatalf("escaped LIKE wildcard search = %+v, %v", wildcardResults, err)
		}
	}
	adminPull, err := fixture.service.Pull(ctx, Viewer{UserID: 1, IsAdmin: true}, 0)
	if err != nil || len(adminPull.UserBooks) != 1 || adminPull.UserBooks[0].BookID != 101 {
		t.Fatalf("admin pull shared-library book = %+v, %v", adminPull, err)
	}
}

func TestPushBatchRollsBackOnDatabaseFailure(t *testing.T) {
	fixture := newReadingFixture(t)
	ctx := context.Background()
	if _, err := fixture.db.Writer.ExecContext(ctx, `
		CREATE TRIGGER fail_setting BEFORE INSERT ON user_settings
		WHEN NEW.key = 'fail' BEGIN SELECT RAISE(ABORT, 'forced failure'); END
	`); err != nil {
		t.Fatal(err)
	}
	_, err := fixture.service.Push(ctx, Viewer{UserID: 2}, PushRequest{Mutations: []Mutation{
		mutation("user_settings", "", "first", "upsert", `{"value":{"ok":true}}`, 100),
		mutation("user_settings", "", "fail", "upsert", `{"value":{"ok":false}}`, 100),
	}})
	if err == nil {
		t.Fatal("push with a database failure succeeded")
	}
	var count, revision int64
	if err := fixture.db.Reader.QueryRowContext(ctx,
		`SELECT count(*) FROM user_settings WHERE user_id = 2`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if err := fixture.db.Reader.QueryRowContext(ctx,
		`SELECT value FROM sync_counter WHERE id = 1`).Scan(&revision); err != nil {
		t.Fatal(err)
	}
	if count != 0 || revision != 0 {
		t.Fatalf("failed batch left rows=%d revision=%d", count, revision)
	}
}

func TestSettingsAndCursorValidation(t *testing.T) {
	fixture := newReadingFixture(t)
	ctx := context.Background()
	viewer := Viewer{UserID: 2}
	set, err := fixture.service.Push(ctx, viewer, PushRequest{Mutations: []Mutation{
		mutation("user_settings", "", "reader.epub", "upsert", `{"value":{"font_size":18}}`, 100),
	}})
	if err != nil || set.Results[0].Status != "applied" {
		t.Fatalf("setting push = %+v, %v", set, err)
	}
	if _, err := fixture.db.Writer.ExecContext(ctx, `
		INSERT INTO user_settings (user_id, key, value, updated_at, rev)
		VALUES (3, 'private', '{"user":3}', 100, 1)
	`); err != nil {
		t.Fatal(err)
	}
	settings, err := fixture.service.ListSettings(ctx, viewer)
	if err != nil || len(settings) != 1 || settings[0].Key != "reader.epub" ||
		string(settings[0].Value) != `{"font_size":18}` {
		t.Fatalf("settings list = %+v, %v", settings, err)
	}
	if _, err := fixture.service.Pull(ctx, viewer, -1); !errors.Is(err, ErrInvalid) {
		t.Fatalf("negative cursor error = %v", err)
	}
	if _, err := fixture.service.Pull(ctx, viewer, 2); !errors.Is(err, ErrInvalid) {
		t.Fatalf("cursor ahead of server error = %v", err)
	}
	if _, err := fixture.service.Push(ctx, viewer, PushRequest{Mutations: make([]Mutation, maxPushMutations+1)}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("oversized push error = %v", err)
	}
}

func TestIdenticalSettingReplayAcknowledgesWithoutNewRevision(t *testing.T) {
	fixture := newReadingFixture(t)
	ctx := context.Background()
	viewer := Viewer{UserID: 2}
	key := "reader.book.101"
	value := `{"value":{"pdfLayout":"single","theme":"light"}}`
	original := mutation("user_settings", "", key, "upsert", value, 1000)
	push := func(item Mutation, want string) {
		t.Helper()
		result, err := fixture.service.Push(ctx, viewer, PushRequest{Mutations: []Mutation{item}})
		if err != nil || len(result.Results) != 1 || result.Results[0].Status != want {
			t.Fatalf("setting push = %+v, %v; want %s", result, err, want)
		}
	}

	push(original, "applied")
	before, err := fixture.service.Pull(ctx, viewer, 0)
	if err != nil {
		t.Fatal(err)
	}
	push(original, "applied")
	push(mutation("user_settings", "", key, "upsert", `{"value":{"pdfLayout":"split"}}`, 1000), "stale")
	push(mutation("user_settings", "", key, "upsert", `{"value":{"theme":"light","pdfLayout":"single"}}`, 1000), "stale")
	push(mutation("user_settings", "", key, "upsert", value, 999), "stale")
	after, err := fixture.service.Pull(ctx, viewer, before.Cursor)
	if err != nil || after.Cursor != before.Cursor || len(after.Settings) != 0 {
		t.Fatalf("replayed setting advanced the cursor: before=%d after=%+v err=%v", before.Cursor, after, err)
	}
	settings, err := fixture.service.ListSettings(ctx, viewer)
	if err != nil || len(settings) != 1 || string(settings[0].Value) != `{"pdfLayout":"single","theme":"light"}` {
		t.Fatalf("setting after replay = %+v, %v", settings, err)
	}
	push(mutation("user_settings", "", key, "upsert", `{"value":{"pdfLayout":"split"}}`, 1001), "applied")

	other := Viewer{UserID: 3}
	for i := 0; i < 2; i++ {
		result, err := fixture.service.Push(ctx, other, PushRequest{Mutations: []Mutation{original}})
		if err != nil || len(result.Results) != 1 || result.Results[0].Status != "applied" {
			t.Fatalf("other user's setting push %d = %+v, %v", i, result, err)
		}
	}
	otherSettings, err := fixture.service.ListSettings(ctx, other)
	if err != nil || len(otherSettings) != 1 || string(otherSettings[0].Value) != `{"pdfLayout":"single","theme":"light"}` {
		t.Fatalf("other user's setting = %+v, %v", otherSettings, err)
	}
}

func TestCommentBodyDefaultsUpdatesAndValidation(t *testing.T) {
	fixture := newReadingFixture(t)
	ctx := context.Background()
	viewer := Viewer{UserID: 2}
	highlightID := "018f0f7e-7b00-7000-8000-0000000000c1"
	clock := int64(1300)
	push := func(data string, want string) Highlight {
		t.Helper()
		clock += 10
		result, err := fixture.service.Push(ctx, viewer, PushRequest{Mutations: []Mutation{
			mutation("highlights", highlightID, "", "upsert", data, clock),
		}})
		if err != nil || result.Results[0].Status != want {
			t.Fatalf("highlight push %q = %+v, %v", data, result, err)
		}
		if want != "applied" {
			return Highlight{}
		}
		state, err := fixture.service.GetBookState(ctx, viewer, 101)
		if err != nil || len(state.Highlights) != 1 {
			t.Fatalf("book state = %+v, %v", state, err)
		}
		return state.Highlights[0]
	}
	base := `"book_id":101,"locator":{"cfi":"c"},"position":0.5,"text":"commented passage","color":"green"`
	created := push(`{`+base+`,"body_md":"first comment"}`, "applied")
	if created.BodyMD != "first comment" || created.Color != "green" {
		t.Fatalf("created comment = %+v", created)
	}
	// A payload without body_md keeps the stored comment, as an older client sends.
	kept := push(`{`+base+`}`, "applied")
	if kept.BodyMD != "first comment" || kept.Color != "green" {
		t.Fatalf("comment after bodyless edit = %+v", kept)
	}
	cleared := push(`{`+base+`,"body_md":""}`, "applied")
	if cleared.BodyMD != "" {
		t.Fatalf("comment after explicit clear = %+v", cleared)
	}
	restored := push(`{`+base+`,"body_md":"second comment"}`, "applied")
	if restored.BodyMD != "second comment" {
		t.Fatalf("comment after rewrite = %+v", restored)
	}
	push(`{`+base+`,"body_md":"`+strings.Repeat("b", maxNoteBytes+1)+`"}`, "rejected")
}

func TestHighlightAssetOwnershipAndValidation(t *testing.T) {
	fixture := newReadingFixture(t)
	ctx := context.Background()
	viewer := Viewer{UserID: 2}
	const highlightID = "018f0f7e-7b00-7000-8000-0000000000d1"
	owned := strings.Repeat("a", 64)
	foreign := strings.Repeat("b", 64)
	if _, err := fixture.db.Writer.ExecContext(ctx, `INSERT INTO annotation_assets
		(user_id, sha256, media_type, size, width, height, created_at) VALUES
		(2, ?, 'image/png', 1, 1, 1, 1),
		(3, ?, 'image/png', 1, 1, 1, 1)`, owned, foreign); err != nil {
		t.Fatal(err)
	}
	clock := int64(1400)
	push := func(data, want string) Highlight {
		t.Helper()
		clock += 10
		result, err := fixture.service.Push(ctx, viewer, PushRequest{Mutations: []Mutation{
			mutation("highlights", highlightID, "", "upsert", data, clock),
		}})
		if err != nil || result.Results[0].Status != want {
			t.Fatalf("asset push %q = %+v, %v", data, result, err)
		}
		if want != "applied" {
			return Highlight{}
		}
		state, err := fixture.service.GetBookState(ctx, viewer, 101)
		if err != nil || len(state.Highlights) != 1 {
			t.Fatalf("book state = %+v, %v", state, err)
		}
		return state.Highlights[0]
	}
	base := `"book_id":101,"locator":{"cfi":"c"},"position":0.5,"text":"image comment","color":"green"`
	// An image-only comment needs no body and keeps the owned hash through state and pull.
	created := push(`{`+base+`,"body_md":"","asset_sha256":"`+owned+`"}`, "applied")
	if created.AssetSHA256 == nil || *created.AssetSHA256 != owned || created.BodyMD != "" {
		t.Fatalf("created image comment = %+v", created)
	}
	pull, err := fixture.service.Pull(ctx, viewer, 0)
	if err != nil || len(pull.Highlights) != 1 || pull.Highlights[0].AssetSHA256 == nil ||
		*pull.Highlights[0].AssetSHA256 != owned {
		t.Fatalf("pull image comment = %+v, %v", pull.Highlights, err)
	}
	// Missing, foreign, and malformed hashes are rejected.
	push(`{`+base+`,"asset_sha256":"`+strings.Repeat("c", 64)+`"}`, "rejected")
	push(`{`+base+`,"asset_sha256":"`+foreign+`"}`, "rejected")
	push(`{`+base+`,"asset_sha256":"not-a-hash"}`, "rejected")
	// A payload without the field keeps the image, and an explicit empty string clears it.
	kept := push(`{`+base+`,"color":"blue"}`, "applied")
	if kept.AssetSHA256 == nil || *kept.AssetSHA256 != owned {
		t.Fatalf("image after bodyless edit = %+v", kept)
	}
	cleared := push(`{`+base+`,"asset_sha256":""}`, "applied")
	if cleared.AssetSHA256 != nil {
		t.Fatalf("image after explicit clear = %+v", cleared)
	}
}
