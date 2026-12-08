package reading

import (
	"context"
	"errors"
	"testing"
)

// seedHiddenPersonalBook adds a personal-library book owned by user 2 that user 2
// has hidden on their own private shelf.
func seedHiddenPersonalBook(t *testing.T, fixture readingFixture) {
	t.Helper()
	ctx := context.Background()
	for _, statement := range []string{
		`INSERT INTO libraries (id, name, slug, kind, personal_owner_id, created_at, updated_at)
			VALUES (30, 'Private Shelf', 'personal-2', 'personal', 2, 1, 1)`,
		`INSERT INTO books (id, library_id, title, sort_title, owner_id, visibility, created_at, updated_at)
			VALUES (104, 30, 'Secret', 'secret', 2, 'private', 1, 1)`,
		`INSERT INTO book_files (id, book_id, sha256, format, size_bytes, original_filename, created_at)
			VALUES (204, 104, 'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb',
			        'epub', 1, 'secret.epub', 1)`,
		`INSERT INTO book_hidden (user_id, book_id, hidden_by, created_at) VALUES (2, 104, 2, 1)`,
	} {
		if _, err := fixture.db.Writer.ExecContext(ctx, statement); err != nil {
			t.Fatalf("seed hidden personal book: %v", err)
		}
	}
}

func TestHiddenPersonalBookVisibleOnlyWhenUnlocked(t *testing.T) {
	fixture := newReadingFixture(t)
	seedHiddenPersonalBook(t, fixture)
	ctx := context.Background()
	locked := Viewer{UserID: 2}
	unlocked := Viewer{UserID: 2, PrivateShelfUnlocked: true}

	if _, err := fixture.service.GetBookState(ctx, locked, 104); !errors.Is(err, ErrNotFound) {
		t.Fatalf("locked book state error = %v, want not found", err)
	}
	if _, err := fixture.service.GetProgress(ctx, locked, 104); !errors.Is(err, ErrNotFound) {
		t.Fatalf("locked progress error = %v, want not found", err)
	}
	if items, err := fixture.service.ListBookStates(ctx, locked, []int64{104}); err != nil || len(items) != 0 {
		t.Fatalf("locked book states = %+v, %v", items, err)
	}
	lockedWrite, err := fixture.service.Push(ctx, locked, PushRequest{Mutations: []Mutation{
		mutation("user_books", "", "104", "upsert", `{"status":"reading","book_id":104}`, 1000),
	}})
	if err != nil || lockedWrite.Results[0].Status != "rejected" {
		t.Fatalf("locked write = %+v, %v", lockedWrite, err)
	}

	const (
		highlightID = "018f0f7e-7b00-7000-8000-000000000011"
		bookmarkID  = "018f0f7e-7b00-7000-8000-000000000012"
		annotation  = "018f0f7e-7b00-7000-8000-000000000013"
		sessionID   = "018f0f7e-7b00-7000-8000-000000000014"
	)
	write, err := fixture.service.Push(ctx, unlocked, PushRequest{Mutations: []Mutation{
		mutation("user_books", "", "104", "upsert", `{"status":"reading","rating":8,"book_id":104}`, 1000),
		mutation("reading_progress", "", "104", "upsert",
			`{"book_id":104,"book_file_id":204,"source":"web","locator":{"cfi":"a"},"percentage":0.4}`, 1100),
		mutation("highlights", highlightID, "", "upsert",
			`{"book_id":104,"book_file_id":204,"locator":{"cfi":"b"},"position":0.4,"text":"secret highlight","color":"yellow","body_md":"secret comment"}`, 1200),
		mutation("bookmarks", bookmarkID, "", "upsert",
			`{"book_id":104,"book_file_id":204,"locator":{"type":"cfi","value":"epubcfi(/6/2)"},"position":0.4,"label":"secret mark"}`, 1300),
		mutation("page_annotations", annotation, "", "upsert",
			pagePayload(104, "204", "text",
				`{"type":"pdf","page":1,"rect":{"x":0.1,"y":0.2,"width":0.3,"height":0.4}}`,
				`{"text":"Secret note","color":"#000000","size":0.02}`, 0.3), 1400),
		mutation("reading_sessions", sessionID, "", "upsert",
			`{"book_id":104,"source":"web","started_at":1000,"ended_at":1500,"active_seconds":1}`, 1500),
	}})
	if err != nil {
		t.Fatal(err)
	}
	for index, result := range write.Results {
		if result.Status != "applied" {
			t.Fatalf("unlocked mutation %d = %+v", index, result)
		}
	}

	state, err := fixture.service.GetBookState(ctx, unlocked, 104)
	if err != nil || state.UserBook == nil || state.Progress == nil ||
		len(state.Highlights) != 1 || len(state.Bookmarks) != 1 || len(state.PageAnnotations) != 1 {
		t.Fatalf("unlocked book state = %+v, %v", state, err)
	}
	progress, err := fixture.service.GetProgress(ctx, unlocked, 104)
	if err != nil || progress.Percentage != 0.4 {
		t.Fatalf("unlocked progress = %+v, %v", progress, err)
	}
	states, err := fixture.service.ListBookStates(ctx, unlocked, []int64{104})
	if err != nil || len(states) != 1 || states[0].BookID != 104 || states[0].Status != "reading" {
		t.Fatalf("unlocked book states = %+v, %v", states, err)
	}
	summary, err := fixture.service.GetReadingSummary(ctx, unlocked, 104, "UTC")
	if err != nil || summary.Sessions != 1 || summary.TotalSeconds != 1 {
		t.Fatalf("unlocked reading summary = %+v, %v", summary, err)
	}
	sessions, err := fixture.service.ListBookSessions(ctx, unlocked, 104, "all", "UTC", 25, "")
	if err != nil || len(sessions.Items) != 1 || sessions.Items[0].ID != sessionID {
		t.Fatalf("unlocked sessions = %+v, %v", sessions, err)
	}
	search, err := fixture.service.SearchAnnotations(ctx, unlocked, "secret", "")
	if err != nil || len(search) == 0 || search[0].BookID != 104 {
		t.Fatalf("unlocked annotation search = %+v, %v", search, err)
	}
	bookmarks, err := fixture.service.ListUserBookmarks(ctx, unlocked, BookmarkPageOptions{})
	if err != nil || len(bookmarks.Items) != 1 || bookmarks.Items[0].BookID != 104 {
		t.Fatalf("unlocked bookmarks = %+v, %v", bookmarks, err)
	}
	pulled, err := fixture.service.Pull(ctx, unlocked, 0)
	if err != nil || len(pulled.UserBooks) != 1 || len(pulled.Progress) != 1 ||
		len(pulled.Highlights) != 1 || len(pulled.Bookmarks) != 1 || len(pulled.PageAnnotations) != 1 {
		t.Fatalf("unlocked pull = %+v, %v", pulled, err)
	}

	if _, err := fixture.service.GetBookState(ctx, locked, 104); !errors.Is(err, ErrNotFound) {
		t.Fatalf("locked book state after sync error = %v", err)
	}
	if _, err := fixture.service.GetProgress(ctx, locked, 104); !errors.Is(err, ErrNotFound) {
		t.Fatalf("locked progress after sync error = %v", err)
	}
	if _, err := fixture.service.GetReadingSummary(ctx, locked, 104, "UTC"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("locked reading summary error = %v", err)
	}
	if _, err := fixture.service.ListBookSessions(ctx, locked, 104, "all", "UTC", 25, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("locked sessions error = %v", err)
	}
	if items, err := fixture.service.ListBookStates(ctx, locked, []int64{104}); err != nil || len(items) != 0 {
		t.Fatalf("locked book states after sync = %+v, %v", items, err)
	}
	if search, err := fixture.service.SearchAnnotations(ctx, locked, "secret", ""); err != nil || len(search) != 0 {
		t.Fatalf("locked annotation search = %+v, %v", search, err)
	}
	if bookmarks, err := fixture.service.ListUserBookmarks(ctx, locked, BookmarkPageOptions{}); err != nil || len(bookmarks.Items) != 0 {
		t.Fatalf("locked bookmarks = %+v, %v", bookmarks, err)
	}
	hiddenPull, err := fixture.service.Pull(ctx, locked, 0)
	if err != nil || len(hiddenPull.UserBooks) != 0 || len(hiddenPull.Progress) != 0 ||
		len(hiddenPull.Highlights) != 0 || len(hiddenPull.Bookmarks) != 0 || len(hiddenPull.PageAnnotations) != 0 {
		t.Fatalf("locked pull = %+v, %v", hiddenPull, err)
	}
}
