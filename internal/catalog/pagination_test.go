package catalog

import (
	"context"
	"encoding/base64"
	"errors"
	"reflect"
	"testing"
)

func TestBookPaginationWithTiesAndNullSeriesIndexes(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	if _, err := fixture.db.Writer.ExecContext(ctx, `
		INSERT INTO books (id, library_id, title, sort_title, series_id, series_index, created_at, updated_at)
		VALUES (105, 10, 'Tie C', 'tie', 1, 1, 100, 100),
		       (106, 10, 'Tie D', 'tie', 1, NULL, 100, 100)`); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.db.Writer.ExecContext(ctx, `
		INSERT INTO reading_progress (user_id, book_id, source, percentage, updated_at, rev)
		VALUES (1, 101, 'web', 0.5, 300, 1), (1, 105, 'web', 0.2, 200, 1)`); err != nil {
		t.Fatal(err)
	}
	admin := Viewer{UserID: 1, IsAdmin: true}
	for _, test := range []struct {
		name    string
		filters BookFilters
		want    []int64
	}{
		// Book 102 is reader's private hidden personal-shelf book and invisible to
		// the administrator; book 103 is the visible public library-20 book.
		{"title", BookFilters{Sort: "title"}, []int64{103, 101, 104, 105, 106}},
		{"title descending", BookFilters{Sort: "title_desc"}, []int64{106, 105, 104, 101, 103}},
		{"added", BookFilters{Sort: "added"}, []int64{106, 105, 104, 103, 101}},
		{"read", BookFilters{Sort: "read"}, []int64{101, 105, 106, 104, 103}},
		{"series", BookFilters{Sort: "series", SeriesID: 1}, []int64{101, 105, 104, 106}},
	} {
		for _, limit := range []int{1, 2, 100} {
			t.Run(test.name, func(t *testing.T) {
				var got []int64
				cursor := ""
				for pageNumber := 0; ; pageNumber++ {
					if pageNumber > 10 {
						t.Fatal("pagination did not terminate")
					}
					page, err := fixture.service.ListBooks(ctx, admin, test.filters, PageOptions{Limit: limit, Cursor: cursor})
					if err != nil {
						t.Fatal(err)
					}
					for _, book := range page.Items {
						got = append(got, book.ID)
					}
					if page.NextCursor == nil {
						break
					}
					cursor = *page.NextCursor
				}
				if !reflect.DeepEqual(got, test.want) {
					t.Fatalf("limit %d IDs = %v, want %v", limit, got, test.want)
				}
			})
		}
	}
	first, err := fixture.service.ListBooks(ctx, admin, BookFilters{Sort: "title"}, PageOptions{Limit: 1})
	if err != nil || first.NextCursor == nil {
		t.Fatalf("first page = %+v, %v", first, err)
	}
	for _, test := range []struct {
		name    string
		viewer  Viewer
		filters BookFilters
		options PageOptions
	}{
		{"changed sort", admin, BookFilters{Sort: "added"}, PageOptions{Cursor: *first.NextCursor}},
		{"changed filter", admin, BookFilters{Sort: "title", LibraryID: 10}, PageOptions{Cursor: *first.NextCursor}},
		{"changed viewer", Viewer{UserID: 2}, BookFilters{Sort: "title"}, PageOptions{Cursor: *first.NextCursor}},
		{"malformed base64", admin, BookFilters{}, PageOptions{Cursor: "%%%"}},
		{"malformed JSON", admin, BookFilters{}, PageOptions{Cursor: base64.RawURLEncoding.EncodeToString([]byte("{"))}},
		{"extra JSON", admin, BookFilters{}, PageOptions{Cursor: base64.RawURLEncoding.EncodeToString([]byte(`{} {}`))}},
		{"unknown fields", admin, BookFilters{}, PageOptions{Cursor: base64.RawURLEncoding.EncodeToString([]byte(`{"v":1,"unknown":1}`))}},
		{"limit too large", admin, BookFilters{}, PageOptions{Limit: 101}},
		{"negative limit", admin, BookFilters{}, PageOptions{Limit: -1}},
		{"invalid filter", admin, BookFilters{TagID: -1}, PageOptions{}},
		{"invalid sort", admin, BookFilters{Sort: "other"}, PageOptions{}},
		{"series without filter", admin, BookFilters{Sort: "series"}, PageOptions{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := fixture.service.ListBooks(ctx, test.viewer, test.filters, test.options)
			if !errors.Is(err, ErrInvalid) {
				t.Fatalf("error = %v, want invalid", err)
			}
		})
	}
	if _, err := fixture.service.ListEntities(ctx, admin, "authors", PageOptions{Cursor: *first.NextCursor}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("cross-list cursor error = %v", err)
	}
}

func TestOtherCatalogListsUseKeysetPagination(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	admin := Viewer{UserID: 1, IsAdmin: true}
	personal, err := fixture.service.EnsurePersonalLibrary(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.db.Writer.ExecContext(ctx, `
		INSERT INTO authors (id, name, sort_name, created_at) VALUES
			(3, 'Another', 'Shared Author', 1), (4, 'Third', 'Shared Author', 1);
		INSERT INTO book_authors (book_id, author_id, role, position) VALUES
			(101, 3, 'editor', 2), (101, 4, 'editor', 3);
		INSERT INTO books (id, library_id, title, sort_title, owner_id, visibility, created_at, updated_at) VALUES
			(150, ?, 'Hidden A', 'hidden a', 2, 'private', 1, 1),
			(151, ?, 'Hidden B', 'hidden b', 2, 'private', 1, 1),
			(152, ?, 'Hidden C', 'hidden c', 2, 'private', 1, 1);
		INSERT INTO book_hidden (user_id, book_id, hidden_by, created_at) VALUES
			(2, 150, 2, 1), (2, 151, 2, 1), (2, 152, 2, 1)`,
		personal, personal, personal); err != nil {
		t.Fatal(err)
	}
	list := func(kind string, after string) ([]int64, *string, error) {
		options := PageOptions{Limit: 1, Cursor: after}
		switch kind {
		case "libraries":
			page, err := fixture.service.ListLibraries(ctx, admin, options)
			ids := make([]int64, 0, len(page.Items))
			for _, item := range page.Items {
				ids = append(ids, item.ID)
			}
			return ids, page.NextCursor, err
		case "authors", "series", "tags":
			page, err := fixture.service.ListEntities(ctx, admin, kind, options)
			ids := make([]int64, 0, len(page.Items))
			for _, item := range page.Items {
				ids = append(ids, item.ID)
			}
			return ids, page.NextCursor, err
		default:
			page, err := fixture.service.ListHiddenBooks(ctx, Viewer{UserID: 2, PrivateShelfUnlocked: true}, options)
			ids := make([]int64, 0, len(page.Items))
			for _, item := range page.Items {
				ids = append(ids, item.ID)
			}
			return ids, page.NextCursor, err
		}
	}
	for _, test := range []struct {
		kind string
		want []int64
	}{
		// Book 103 is now a visible public library-20 book, so its author 2, series 2
		// and tag 2 appear for the administrator; book 102 is reader's hidden personal
		// book and joins the hidden list.
		{"libraries", []int64{30, 10, 20}},
		{"authors", []int64{2, 1, 3, 4}},
		{"series", []int64{2, 1}},
		{"tags", []int64{2, 1}},
		{"hidden", []int64{102, 150, 151, 152}},
	} {
		t.Run(test.kind, func(t *testing.T) {
			var got []int64
			cursor := ""
			for n := 0; ; n++ {
				if n > 10 {
					t.Fatal("pagination did not terminate")
				}
				ids, next, err := list(test.kind, cursor)
				if err != nil {
					t.Fatal(err)
				}
				got = append(got, ids...)
				if next == nil {
					break
				}
				cursor = *next
			}
			if !reflect.DeepEqual(got, test.want) {
				t.Fatalf("IDs = %v, want %v", got, test.want)
			}
		})
	}
}

func TestReadingStatusFilterAndCursorScope(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	admin := Viewer{UserID: 1, IsAdmin: true}
	if _, err := fixture.db.Writer.ExecContext(ctx, `
		INSERT INTO user_books (user_id, book_id, status, updated_at, rev) VALUES
			(1, 101, 'finished', 1, 1), (1, 103, 'reading', 1, 2)`); err != nil {
		t.Fatal(err)
	}
	list := func(filters BookFilters, options PageOptions) ([]int64, *string, error) {
		page, err := fixture.service.ListBooks(ctx, admin, filters, options)
		ids := make([]int64, 0, len(page.Items))
		for _, book := range page.Items {
			ids = append(ids, book.ID)
		}
		return ids, page.NextCursor, err
	}
	for _, test := range []struct {
		name   string
		status []string
		want   []int64
	}{
		// Canonical order is unread…finished, and book 104 has no user_books row.
		{"multi value", []string{"reading", "finished"}, []int64{103, 101}},
		{"reversed and deduplicated", []string{"finished", "reading", "finished"}, []int64{103, 101}},
		{"single", []string{"finished"}, []int64{101}},
		{"default unread", []string{"unread"}, []int64{104}},
	} {
		t.Run(test.name, func(t *testing.T) {
			ids, _, err := list(BookFilters{ReadingStatuses: test.status}, PageOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(ids, test.want) {
				t.Fatalf("ids = %v, want %v", ids, test.want)
			}
		})
	}
	if _, _, err := list(BookFilters{ReadingStatuses: []string{"done"}}, PageOptions{}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown status = %v, want invalid", err)
	}
	ids, next, err := list(BookFilters{ReadingStatuses: []string{"finished", "reading"}, Sort: "title"}, PageOptions{Limit: 1})
	if err != nil || len(ids) != 1 || next == nil {
		t.Fatalf("first status page = %v, %v, %v", ids, next, err)
	}
	for _, statuses := range [][]string{{"reading"}, {"finished"}} {
		if _, _, err := list(BookFilters{ReadingStatuses: statuses, Sort: "title"}, PageOptions{Cursor: *next}); !errors.Is(err, ErrInvalid) {
			t.Fatalf("cursor reused with statuses %v = %v, want invalid", statuses, err)
		}
	}
	if _, _, err := list(BookFilters{ReadingStatuses: []string{"finished", "reading"}, Sort: "title"}, PageOptions{Cursor: *next}); err != nil {
		t.Fatalf("cursor reused with the same statuses = %v", err)
	}
}
