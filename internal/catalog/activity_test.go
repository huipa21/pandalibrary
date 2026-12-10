package catalog

import (
	"context"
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
	// A private book on another user's personal library is invisible to viewer 2.
	if _, err := fixture.db.Writer.ExecContext(ctx, `
		INSERT INTO libraries (id, name, slug, kind, personal_owner_id, created_at, updated_at)
		VALUES (50, 'Other Private', 'personal-3', 'personal', 3, 1, 1);
		INSERT INTO books (id, library_id, title, sort_title, owner_id, visibility, created_at, updated_at)
		VALUES (190, 50, 'Other Secret', 'other secret', 3, 'private', 1, 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.db.Writer.ExecContext(ctx, `INSERT INTO highlights
		(id, user_id, book_id, book_file_id, locator, position, text, body_md, created_at, updated_at, rev)
		VALUES (?, 2, 101, 201, '{}', 0.2, 'Passage text', 'A passage comment', 300, 300, 1)`, highlightID); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.db.Writer.ExecContext(ctx, `INSERT INTO highlights
		(id, user_id, book_id, locator, position, text, body_md, created_at, updated_at, deleted_at, rev)
		VALUES ('00000000-0000-7000-8000-000000000004', 2, 101, '{}', 0.6, 'Deleted passage', 'Deleted comment', 500, 500, 1, 1),
		('00000000-0000-7000-8000-000000000005', 2, 190, '{}', 0.6, 'Inaccessible passage', 'Inaccessible comment', 600, 600, NULL, 1)`); err != nil {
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
		page, err := fixture.service.ListPersonalActivity(ctx, viewer, PersonalActivityOptions{Limit: 1, Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		if page.Total != 2 {
			t.Fatalf("total = %d, want 2 across all pages", page.Total)
		}
		if !reflect.DeepEqual(page.Counts, map[string]int64{"review": 1, "comment": 1}) {
			t.Fatalf("counts = %v, want review 1 and comment 1", page.Counts)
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
	if got[1].HighlightID == nil || *got[1].HighlightID != highlightID {
		t.Fatalf("activity passage target = %+v", got[1])
	}
	if got[1].BookFileID == nil || *got[1].BookFileID != 201 {
		t.Fatalf("activity file target = %+v", got[1])
	}
	if got[0].CoverURL == nil || *got[0].CoverURL != "/api/v1/books/101/cover?v="+strings.Repeat("a", 64) {
		t.Fatalf("cover URL = %v", got[0].CoverURL)
	}
	for _, kind := range []string{"review", "comment", "highlight", "underline", "strikeout"} {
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
		underlineHighlight = "00000000-0000-7000-8000-000000000012"
		strikeoutHighlight = "00000000-0000-7000-8000-000000000013"
		trashedHighlight   = "00000000-0000-7000-8000-000000000014"
	)
	if _, err := fixture.db.Writer.ExecContext(ctx, `INSERT INTO highlights
		(id, user_id, book_id, book_file_id, locator, position, text, style, body_md, created_at, updated_at, rev)
		VALUES (?, 2, 101, 201, '{}', 0.2, 'Passage text', 'highlight', 'A passage comment', 300, 300, 1),
		(?, 2, 101, 201, '{}', 0.4, 'Underlined text', 'underline', '', 350, 350, 1),
		(?, 2, 101, 201, '{}', 0.3, 'Crossed text', 'strikeout', '', 250, 250, 1)`,
		commentedHighlight, underlineHighlight, strikeoutHighlight); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.db.Writer.ExecContext(ctx, `INSERT INTO highlights
		(id, user_id, book_id, locator, position, text, style, body_md, created_at, updated_at, deleted_at, rev)
		VALUES (?, 2, 101, '{}', 0.5, 'Trashed text', 'strikeout', 'A trashed comment', 200, 200, 1, 1)`,
		trashedHighlight); err != nil {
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
		if !reflect.DeepEqual(page.Counts, map[string]int64{"underline": 1, "comment": 1, "strikeout": 1}) {
			t.Fatalf("counts = %v, want one underline, comment and strikeout", page.Counts)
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
	kinds := []string{got[0].Kind, got[1].Kind, got[2].Kind}
	ids := []string{got[0].ID, got[1].ID, got[2].ID}
	if !reflect.DeepEqual(kinds, []string{"underline", "comment", "strikeout"}) ||
		!reflect.DeepEqual(ids, []string{underlineHighlight, commentedHighlight, strikeoutHighlight}) {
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
		{kind: "comment", want: []string{commentedHighlight}},
		{kind: "highlight", want: nil},
		{kind: "underline", want: []string{underlineHighlight}},
		{kind: "strikeout", want: []string{strikeoutHighlight}},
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
		firstGroupPart  = "00000000-0000-7000-8000-000000000031"
		commentedPart   = "00000000-0000-7000-8000-000000000032"
		plainHighlight  = "00000000-0000-7000-8000-000000000033"
		firstPlainPart  = "00000000-0000-7000-8000-000000000034"
		secondPlainPart = "00000000-0000-7000-8000-000000000035"
	)
	if _, err := fixture.db.Writer.ExecContext(ctx, `INSERT INTO highlights
		(id, user_id, book_id, book_file_id, locator, position, text, style, body_md, created_at, updated_at, rev)
		VALUES
		(?, 2, 101, 201, '{"type":"pdf","page":3,"rects":[],"group":"comment-1"}', 0.2, 'First page', 'highlight', '', 300, 300, 1),
		(?, 2, 101, 201, '{"type":"pdf","page":4,"rects":[],"group":"comment-1"}', 0.3, 'Second page', 'highlight', 'A multi-page comment', 300, 300, 1),
		(?, 2, 101, 201, '{"type":"pdf","page":7,"rects":[]}', 0.5, 'Plain page', 'highlight', '', 400, 400, 1),
		(?, 2, 101, 201, '{"type":"pdf","page":9,"rects":[],"group":"comment-2"}', 0.6, 'Trashed first page', 'underline', '', 500, 500, 1),
		(?, 2, 101, 201, '{"type":"pdf","page":10,"rects":[],"group":"comment-2"}', 0.7, 'Trashed second page', 'underline', '', 500, 500, 1)`,
		firstGroupPart, commentedPart, plainHighlight, firstPlainPart, secondPlainPart); err != nil {
		t.Fatal(err)
	}

	viewer := Viewer{UserID: 2}
	all, err := fixture.service.ListPersonalActivity(ctx, viewer, PersonalActivityOptions{Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	// One comment row for the commented group, one plain highlight and one row for the
	// uncommented group.
	if all.Total != 3 || len(all.Items) != 3 {
		t.Fatalf("activity = %+v, want 3 rows", all)
	}
	ids := map[string]string{}
	for _, item := range all.Items {
		ids[item.ID] = item.Kind
	}
	if ids[commentedPart] != "comment" || ids[firstGroupPart] != "" {
		t.Fatalf("grouped comment parts = %+v", all.Items)
	}
	if ids[plainHighlight] != "highlight" || ids[firstPlainPart] != "underline" || ids[secondPlainPart] != "" {
		t.Fatalf("grouped rows = %+v", all.Items)
	}

	for _, test := range []struct {
		kind string
		want []string
	}{
		{kind: "comment", want: []string{commentedPart}},
		{kind: "highlight", want: []string{plainHighlight}},
		{kind: "underline", want: []string{firstPlainPart}},
	} {
		page, err := fixture.service.ListPersonalActivity(ctx, viewer, PersonalActivityOptions{Limit: 10, Kind: test.kind})
		if err != nil {
			t.Fatal(err)
		}
		if page.Total != int64(len(test.want)) || len(page.Items) != len(test.want) {
			t.Fatalf("filter %s = %+v, want %v", test.kind, page, test.want)
		}
		for index, id := range test.want {
			if page.Items[index].Kind != test.kind || page.Items[index].ID != id {
				t.Fatalf("filter %s item %d = %+v, want %s", test.kind, index, page.Items[index], id)
			}
		}
	}
	comment, err := fixture.service.ListPersonalActivity(ctx, viewer, PersonalActivityOptions{Limit: 10, Kind: "comment"})
	if err != nil {
		t.Fatal(err)
	}
	if comment.Items[0].Anchor != "Second page" || comment.Items[0].Content != "A multi-page comment" ||
		comment.Items[0].HighlightID == nil || *comment.Items[0].HighlightID != commentedPart {
		t.Fatalf("comment row = %+v", comment.Items[0])
	}
}

func TestPersonalActivityIncludesImageCommentWithVisibilityAndTies(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	if _, err := fixture.db.Writer.ExecContext(ctx, `
		INSERT INTO libraries (id, name, slug, kind, personal_owner_id, created_at, updated_at)
		VALUES (50, 'Other Private', 'personal-3', 'personal', 3, 1, 1);
		INSERT INTO books (id, library_id, title, sort_title, owner_id, visibility, created_at, updated_at)
		VALUES (190, 50, 'Other Secret', 'other secret', 3, 'private', 1, 1)`); err != nil {
		t.Fatal(err)
	}
	asset := strings.Repeat("a", 64)
	const (
		imageComment   = "018f0f7e-7b00-7000-8000-000000000001"
		plainHighlight = "018f0f7e-7b00-7000-8000-000000000002"
	)
	for _, row := range []struct {
		id         string
		user, book int
		text, body string
		asset      any
		created    int64
		deleted    any
	}{
		{imageComment, 2, 101, "", "", asset, 500, nil},
		{plainHighlight, 2, 101, "扣子已经关闭了", "", nil, 400, nil},
		{"018f0f7e-7b00-7000-8000-000000000003", 2, 102, "hidden", "hidden comment", nil, 400, nil},
		{"018f0f7e-7b00-7000-8000-000000000004", 2, 190, "inaccessible", "inaccessible comment", nil, 300, nil},
		{"018f0f7e-7b00-7000-8000-000000000005", 1, 101, "someone else's", "someone else's comment", nil, 200, nil},
		{"018f0f7e-7b00-7000-8000-000000000006", 2, 101, "deleted", "deleted comment", nil, 600, 1},
	} {
		if _, err := fixture.db.Writer.ExecContext(ctx, `INSERT INTO highlights
			(id, user_id, book_id, locator, position, text, style, body_md, asset_sha256, created_at, updated_at, deleted_at, rev)
			VALUES (?, ?, ?, '{}', 0.5, ?, 'highlight', ?, ?, ?, ?, ?, 1)`,
			row.id, row.user, row.book, row.text, row.body, row.asset, row.created, row.created, row.deleted); err != nil {
			t.Fatal(err)
		}
	}
	first, err := fixture.service.ListPersonalActivity(ctx, Viewer{UserID: 2}, PersonalActivityOptions{Limit: 1})
	if err != nil || len(first.Items) != 1 || first.Items[0].Kind != "comment" || first.NextCursor == nil {
		t.Fatalf("first page = %+v, %v", first, err)
	}
	if first.Items[0].ID != imageComment || first.Items[0].AssetSHA256 == nil || *first.Items[0].AssetSHA256 != asset {
		t.Fatalf("image comment = %+v", first.Items[0])
	}
	second, err := fixture.service.ListPersonalActivity(ctx, Viewer{UserID: 2}, PersonalActivityOptions{Limit: 1, Cursor: *first.NextCursor})
	if err != nil || len(second.Items) != 1 || second.Items[0].Kind != "highlight" || second.NextCursor != nil {
		t.Fatalf("second page = %+v, %v", second, err)
	}
	if second.Items[0].Content != "扣子已经关闭了" || second.Items[0].AssetSHA256 != nil {
		t.Fatalf("plain highlight = %+v", second.Items[0])
	}
	// Admin access still never includes other users' annotations.
	admin, err := fixture.service.ListPersonalActivity(ctx, Viewer{UserID: 1, IsAdmin: true}, PersonalActivityOptions{})
	if err != nil || len(admin.Items) != 1 || admin.Items[0].Content != "someone else's comment" {
		t.Fatalf("admin activity = %+v, %v", admin, err)
	}
}

func TestPersonalActivityHonorsPrivateShelfUnlock(t *testing.T) {
	fixture := newCatalogFixture(t)
	ctx := context.Background()
	locked := Viewer{UserID: 2}
	unlocked := Viewer{UserID: 2, PrivateShelfUnlocked: true}
	personal, err := fixture.service.EnsurePersonalLibrary(ctx, locked.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.db.Writer.ExecContext(ctx, `
		INSERT INTO books (id, library_id, title, sort_title, owner_id, visibility, created_at, updated_at)
		VALUES (270, ?, 'Hidden Activity', 'hidden activity', 2, 'private', 1, 1)`, personal); err != nil {
		t.Fatal(err)
	}
	const highlightID = "00000000-0000-7000-8000-000000000270"
	if _, err := fixture.db.Writer.ExecContext(ctx, `INSERT INTO highlights
		(id, user_id, book_id, locator, position, text, body_md, created_at, updated_at, rev)
		VALUES (?, 2, 270, '{}', 0.2, 'Hidden passage', 'Hidden comment', 400, 400, 1)`, highlightID); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.db.Writer.ExecContext(ctx, `INSERT INTO book_reviews (id, book_id, user_id, body, created_at, updated_at)
		VALUES (27, 270, 2, 'Hidden review', 500, 500)`); err != nil {
		t.Fatal(err)
	}
	hideBook(t, fixture, locked.UserID, 270, 1)

	lockedPage, err := fixture.service.ListPersonalActivity(ctx, locked, PersonalActivityOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if lockedPage.Total != 0 || len(lockedPage.Items) != 0 {
		t.Fatalf("locked activity = %+v, want empty", lockedPage)
	}

	unlockedPage, err := fixture.service.ListPersonalActivity(ctx, unlocked, PersonalActivityOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if unlockedPage.Total != 2 || len(unlockedPage.Items) != 2 {
		t.Fatalf("unlocked activity = %+v, want 2 items", unlockedPage)
	}
	if !reflect.DeepEqual(unlockedPage.Counts, map[string]int64{"review": 1, "comment": 1}) {
		t.Fatalf("unlocked counts = %v", unlockedPage.Counts)
	}
	kinds := []string{unlockedPage.Items[0].Kind, unlockedPage.Items[1].Kind}
	if !reflect.DeepEqual(kinds, []string{"review", "comment"}) {
		t.Fatalf("unlocked kinds = %v", kinds)
	}
	for _, item := range unlockedPage.Items {
		if item.BookID != 270 {
			t.Fatalf("unlocked activity book = %+v", item)
		}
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
