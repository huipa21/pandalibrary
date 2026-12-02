package catalog

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestListPersonalActivityNewestFirstAndPaginated(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	const highlightID = "00000000-0000-7000-8000-000000000001"
	if _, err := fixture.db.Writer.ExecContext(ctx, `UPDATE books SET cover_sha256 = ? WHERE id = 101`, strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.db.Writer.ExecContext(ctx, `INSERT INTO highlights
		(id, user_id, book_id, book_file_id, locator, position, text, created_at, updated_at, rev)
		VALUES (?, 2, 101, 201, '{}', 0.2, 'Passage text', 150, 150, 1)`, highlightID); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.db.Writer.ExecContext(ctx, `INSERT INTO notes
		(id, user_id, book_id, highlight_id, body_md, created_at, updated_at, rev)
		VALUES ('00000000-0000-7000-8000-000000000002', 2, 101, ?, 'A passage comment', 300, 300, 1)`, highlightID); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.db.Writer.ExecContext(ctx, `INSERT INTO notes
		(id, user_id, book_id, body_md, created_at, updated_at, rev)
		VALUES ('00000000-0000-7000-8000-000000000003', 2, 101, 'A private book note', 200, 200, 1),
		('00000000-0000-7000-8000-000000000004', 2, 101, 'Deleted note', 500, 500, 1),
		('00000000-0000-7000-8000-000000000005', 2, 103, 'Inaccessible note', 600, 600, 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.db.Writer.ExecContext(ctx, `UPDATE notes SET deleted_at = 1 WHERE id = '00000000-0000-7000-8000-000000000004'`); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.db.Writer.ExecContext(ctx, `INSERT INTO book_reviews (id, book_id, user_id, body, created_at, updated_at)
		VALUES (7, 101, 2, 'A public review', 400, 400)`); err != nil {
		t.Fatal(err)
	}
	viewer := Viewer{UserID: 2}
	var got []PersonalActivity
	cursor := ""
	for pageNumber := 0; ; pageNumber++ {
		if pageNumber > 5 {
			t.Fatal("pagination did not terminate")
		}
		page, err := fixture.service.ListPersonalActivity(ctx, viewer, PersonalActivityOptions{Limit: 2, Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		if page.Total != 2 {
			t.Fatalf("total = %d, want 2 across all pages", page.Total)
		}
		got = append(got, page.Items...)
		if page.NextCursor == nil {
			break
		}
		cursor = *page.NextCursor
	}
	if len(got) != 2 {
		t.Fatalf("got %d activities, want 2", len(got))
	}
	if kinds := []string{got[0].Kind, got[1].Kind}; !reflect.DeepEqual(kinds, []string{"review", "comment"}) {
		t.Fatalf("kinds newest first = %v", kinds)
	}
	if got[1].Anchor != "Passage text" || got[0].Content != "A public review" {
		t.Fatalf("activities = %+v", got)
	}
	// The commented highlight is listed once, as its comment row.
	if got[1].HighlightID == nil || *got[1].HighlightID != highlightID {
		t.Fatalf("activity passage target = %+v", got[1])
	}
	if got[1].BookFileID == nil || *got[1].BookFileID != 201 {
		t.Fatalf("activity file target = %+v", got[1])
	}
	if got[0].CoverURL == nil || *got[0].CoverURL != "/api/v1/books/101/cover" {
		t.Fatalf("cover URL = %v", got[0].CoverURL)
	}
	for _, kind := range []string{"review", "comment", "highlight", "underline", "strikeout", "text", "ink", "image"} {
		page, err := fixture.service.ListPersonalActivity(ctx, viewer, PersonalActivityOptions{Limit: 1, Kind: kind})
		if err != nil {
			t.Fatal(err)
		}
		want := int64(0)
		if kind == "review" || kind == "comment" {
			want = 1
		}
		if page.Total != want || int64(len(page.Items)) != want || page.NextCursor != nil {
			t.Fatalf("filtered %s = %+v, want total %d", kind, page, want)
		}
		if want > 0 && page.Items[0].Kind != kind {
			t.Fatalf("filter %s returned %s", kind, page.Items[0].Kind)
		}
	}
	first, err := fixture.service.ListPersonalActivity(ctx, viewer, PersonalActivityOptions{Limit: 1})
	if err != nil || first.NextCursor == nil {
		t.Fatalf("expected activity cursor: %+v, %v", first, err)
	}
	if _, err := fixture.service.ListPersonalActivity(ctx, viewer, PersonalActivityOptions{Limit: 1, Kind: "comment", Cursor: *first.NextCursor}); err == nil {
		t.Fatal("cursor from All must not be accepted by a type filter")
	}
}

func TestListPersonalActivityListsCommentedHighlightOnce(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	const (
		commentedHighlight = "00000000-0000-7000-8000-000000000011"
		plainHighlight     = "00000000-0000-7000-8000-000000000012"
		trashedNoteTarget  = "00000000-0000-7000-8000-000000000013"
		commentNote        = "00000000-0000-7000-8000-000000000021"
		trashedNote        = "00000000-0000-7000-8000-000000000022"
	)
	if _, err := fixture.db.Writer.ExecContext(ctx, `INSERT INTO highlights
		(id, user_id, book_id, book_file_id, locator, position, text, style, created_at, updated_at, rev)
		VALUES (?, 2, 101, 201, '{}', 0.2, 'Passage text', 'highlight', 150, 150, 1),
		(?, 2, 101, 201, '{}', 0.4, 'Underlined text', 'underline', 350, 350, 1),
		(?, 2, 101, 201, '{}', 0.3, 'Crossed text', 'strikeout', 250, 250, 1)`,
		commentedHighlight, plainHighlight, trashedNoteTarget); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.db.Writer.ExecContext(ctx, `INSERT INTO notes
		(id, user_id, book_id, highlight_id, body_md, created_at, updated_at, rev)
		VALUES (?, 2, 101, ?, 'A passage comment', 300, 300, 1),
		(?, 2, 101, ?, 'A trashed comment', 200, 200, 1)`,
		commentNote, commentedHighlight, trashedNote, trashedNoteTarget); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.db.Writer.ExecContext(ctx, `UPDATE notes SET deleted_at = 1 WHERE id = ?`, trashedNote); err != nil {
		t.Fatal(err)
	}

	viewer := Viewer{UserID: 2}
	var got []PersonalActivity
	cursor := ""
	for pageNumber := 0; ; pageNumber++ {
		if pageNumber > 5 {
			t.Fatal("pagination did not terminate")
		}
		page, err := fixture.service.ListPersonalActivity(ctx, viewer, PersonalActivityOptions{Limit: 2, Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		if page.Total != 3 {
			t.Fatalf("total = %d, want 3 with no duplicated comment", page.Total)
		}
		got = append(got, page.Items...)
		if page.NextCursor == nil {
			break
		}
		cursor = *page.NextCursor
	}
	if len(got) != 3 {
		t.Fatalf("paged items = %d, want 3: %+v", len(got), got)
	}
	seen := map[string]bool{}
	for _, item := range got {
		key := item.Kind + ":" + item.ID
		if seen[key] {
			t.Fatalf("activity %s returned twice: %+v", key, got)
		}
		seen[key] = true
	}
	kinds := []string{got[0].Kind, got[1].Kind, got[2].Kind}
	ids := []string{got[0].ID, got[1].ID, got[2].ID}
	if !reflect.DeepEqual(kinds, []string{"underline", "comment", "strikeout"}) ||
		!reflect.DeepEqual(ids, []string{plainHighlight, commentNote, trashedNoteTarget}) {
		t.Fatalf("activity order = %v %v", kinds, ids)
	}
	comment := got[1]
	if comment.Anchor != "Passage text" || comment.Content != "A passage comment" ||
		comment.HighlightID == nil || *comment.HighlightID != commentedHighlight ||
		comment.BookFileID == nil || *comment.BookFileID != 201 ||
		comment.CreatedAt.UnixMilli() != 300 {
		t.Fatalf("canonical comment row = %+v", comment)
	}

	for _, test := range []struct {
		kind string
		want []string
	}{
		{kind: "comment", want: []string{commentNote}},
		{kind: "highlight", want: nil},
		{kind: "underline", want: []string{plainHighlight}},
		{kind: "strikeout", want: []string{trashedNoteTarget}},
	} {
		page, err := fixture.service.ListPersonalActivity(ctx, viewer, PersonalActivityOptions{Limit: 10, Kind: test.kind})
		if err != nil {
			t.Fatal(err)
		}
		if page.Total != int64(len(test.want)) || len(page.Items) != len(test.want) {
			t.Fatalf("filter %s = %+v, want %d items", test.kind, page, len(test.want))
		}
		for index, id := range test.want {
			if page.Items[index].Kind != test.kind || page.Items[index].ID != id {
				t.Fatalf("filter %s item %d = %+v, want %s", test.kind, index, page.Items[index], id)
			}
		}
	}
}

func TestListPersonalActivityCollapsesGroupedPDFCommentParts(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	const (
		groupedFirstPart  = "00000000-0000-7000-8000-000000000031"
		groupedSecondPart = "00000000-0000-7000-8000-000000000032"
		plainHighlight    = "00000000-0000-7000-8000-000000000033"
		trashedFirstPart  = "00000000-0000-7000-8000-000000000034"
		trashedSecondPart = "00000000-0000-7000-8000-000000000035"
		groupedNote       = "00000000-0000-7000-8000-000000000041"
		trashedNote       = "00000000-0000-7000-8000-000000000042"
	)
	if _, err := fixture.db.Writer.ExecContext(ctx, `INSERT INTO highlights
		(id, user_id, book_id, book_file_id, locator, position, text, style, created_at, updated_at, rev)
		VALUES
		(?, 2, 101, 201, '{"type":"pdf","page":3,"rects":[],"group":"comment-1"}', 0.2, 'First page', 'highlight', 150, 150, 1),
		(?, 2, 101, 201, '{"type":"pdf","page":4,"rects":[],"group":"comment-1"}', 0.3, 'Second page', 'highlight', 150, 150, 1),
		(?, 2, 101, 201, '{"type":"pdf","page":7,"rects":[]}', 0.5, 'Plain page', 'highlight', 400, 400, 1),
		(?, 2, 101, 201, '{"type":"pdf","page":9,"rects":[],"group":"comment-2"}', 0.6, 'Trashed first page', 'underline', 500, 500, 1),
		(?, 2, 101, 201, '{"type":"pdf","page":10,"rects":[],"group":"comment-2"}', 0.7, 'Trashed second page', 'underline', 500, 500, 1)`,
		groupedFirstPart, groupedSecondPart, plainHighlight, trashedFirstPart, trashedSecondPart); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.db.Writer.ExecContext(ctx, `INSERT INTO notes
		(id, user_id, book_id, highlight_id, body_md, created_at, updated_at, rev)
		VALUES (?, 2, 101, ?, 'A multi-page comment', 300, 300, 1),
		(?, 2, 101, ?, 'A trashed multi-page comment', 200, 200, 1)`,
		groupedNote, groupedFirstPart, trashedNote, trashedFirstPart); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.db.Writer.ExecContext(ctx, `UPDATE notes SET deleted_at = 1 WHERE id = ?`, trashedNote); err != nil {
		t.Fatal(err)
	}

	viewer := Viewer{UserID: 2}
	all, err := fixture.service.ListPersonalActivity(ctx, viewer, PersonalActivityOptions{Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	// One comment row for the grouped note, one plain highlight and both parts of the
	// comment whose note is soft-deleted.
	if all.Total != 4 || len(all.Items) != 4 {
		t.Fatalf("activity = %+v, want 4 rows", all)
	}
	ids := map[string]string{}
	for _, item := range all.Items {
		ids[item.ID] = item.Kind
	}
	if ids[groupedFirstPart] != "" || ids[groupedSecondPart] != "" {
		t.Fatalf("grouped comment parts leaked as style rows: %+v", all.Items)
	}
	if ids[plainHighlight] != "highlight" || ids[trashedFirstPart] != "underline" || ids[trashedSecondPart] != "underline" {
		t.Fatalf("activity rows = %+v", all.Items)
	}

	for _, test := range []struct {
		kind string
		want []string
	}{
		{kind: "comment", want: []string{groupedNote}},
		{kind: "highlight", want: []string{plainHighlight}},
		{kind: "underline", want: []string{trashedFirstPart, trashedSecondPart}},
	} {
		page, err := fixture.service.ListPersonalActivity(ctx, viewer, PersonalActivityOptions{Limit: 10, Kind: test.kind})
		if err != nil {
			t.Fatal(err)
		}
		if page.Total != int64(len(test.want)) || len(page.Items) != len(test.want) {
			t.Fatalf("filter %s = %+v, want %v", test.kind, page, test.want)
		}
		seen := map[string]bool{}
		for _, item := range page.Items {
			if item.Kind != test.kind {
				t.Fatalf("filter %s returned %s", test.kind, item.Kind)
			}
			seen[item.ID] = true
		}
		for _, id := range test.want {
			if !seen[id] {
				t.Fatalf("filter %s missing %s: %+v", test.kind, id, page.Items)
			}
		}
	}
	comment, err := fixture.service.ListPersonalActivity(ctx, viewer, PersonalActivityOptions{Limit: 10, Kind: "comment"})
	if err != nil {
		t.Fatal(err)
	}
	if comment.Items[0].Anchor != "First page" || comment.Items[0].HighlightID == nil ||
		*comment.Items[0].HighlightID != groupedFirstPart {
		t.Fatalf("comment row = %+v", comment.Items[0])
	}
}

func TestPersonalActivityIncludesInsertedTextAndDrawingsWithVisibilityAndTies(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	for index, row := range []struct {
		user, book int
		kind, data string
		deleted    any
	}{
		{2, 101, "text", `{"text":"扣子已经关闭了","color":"#000000","size":0.02}`, nil},
		{2, 101, "ink", `{"color":"#000000","width":0.01,"strokes":[[0.1,0.2,0.3,0.4]]}`, nil},
		{2, 102, "text", `{"text":"hidden"}`, nil},
		{2, 103, "text", `{"text":"inaccessible"}`, nil},
		{1, 101, "text", `{"text":"someone else's"}`, nil},
		{2, 101, "text", `{"text":"deleted"}`, 1},
	} {
		_, err := fixture.db.Writer.ExecContext(ctx, `INSERT INTO page_annotations
			(id, user_id, book_id, kind, locator, position, data, created_at, updated_at, deleted_at, rev)
			VALUES (?, ?, ?, ?, '{"type":"pdf","page":5,"rect":{"x":0.1,"y":0.2,"width":0.3,"height":0.4}}',
				0.5, ?, 500, 500, ?, 1)`, fmt.Sprintf("018f0f7e-7b00-7000-8000-%012d", index+1),
			row.user, row.book, row.kind, row.data, row.deleted)
		if err != nil {
			t.Fatal(err)
		}
	}
	first, err := fixture.service.ListPersonalActivity(ctx, Viewer{UserID: 2}, PersonalActivityOptions{Limit: 1})
	if err != nil || len(first.Items) != 1 || first.Items[0].Kind != "text" || first.NextCursor == nil {
		t.Fatalf("first page = %+v, %v", first, err)
	}
	if first.Items[0].Content != "扣子已经关闭了" || !strings.Contains(string(first.Items[0].Locator), `"page":5`) {
		t.Fatalf("inserted text = %+v", first.Items[0])
	}
	second, err := fixture.service.ListPersonalActivity(ctx, Viewer{UserID: 2}, PersonalActivityOptions{Limit: 1, Cursor: *first.NextCursor})
	if err != nil || len(second.Items) != 1 || second.Items[0].Kind != "ink" || second.NextCursor != nil ||
		!strings.Contains(string(second.Items[0].Data), `"strokes"`) {
		t.Fatalf("drawing page = %+v, %v", second, err)
	}
	// Admin access still never includes other users' annotations.
	admin, err := fixture.service.ListPersonalActivity(ctx, Viewer{UserID: 1, IsAdmin: true}, PersonalActivityOptions{})
	if err != nil || len(admin.Items) != 1 || admin.Items[0].Content != "someone else's" {
		t.Fatalf("admin activity = %+v, %v", admin, err)
	}
}

func TestListPersonalActivityRejectsInvalidViewerAndCursor(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	for _, test := range []struct {
		name   string
		viewer Viewer
		page   PersonalActivityOptions
	}{
		{name: "viewer", page: PersonalActivityOptions{}},
		{name: "kind", viewer: Viewer{UserID: 2}, page: PersonalActivityOptions{Kind: "invalid"}},
		{name: "removed kind", viewer: Viewer{UserID: 2}, page: PersonalActivityOptions{Kind: "book_note"}},
		{name: "cursor", viewer: Viewer{UserID: 2}, page: PersonalActivityOptions{Cursor: "eyJ2IjoxLCJrIjoicGVyc29uYWxfYWN0aXZpdHkiLCJzIjoiMjpmYWxzZSIsIm8iOiJjcmVhdGVkIiwiaSI6MSwidCI6ImJhZDogMSIsImQiOjF9"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := fixture.service.ListPersonalActivity(ctx, test.viewer, test.page); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}
