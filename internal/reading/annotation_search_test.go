package reading

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func TestSearchAnnotationsIncludesReviews(t *testing.T) {
	f := newReadingFixture(t)
	ctx := context.Background()
	for _, row := range []struct {
		user, book int
	}{
		{2, 101}, {2, 103}, {1, 101},
	} {
		if _, err := f.db.Writer.ExecContext(ctx, `INSERT INTO book_reviews
			(book_id, user_id, body, created_at, updated_at) VALUES (?, ?, '这是一个扣子的大纲 100% literal', 100, 100)`,
			row.book, row.user); err != nil {
			t.Fatal(err)
		}
	}
	for _, query := range []string{"扣子", "扣", "100%", "%", "literal"} {
		results, err := f.service.SearchAnnotations(ctx, Viewer{UserID: 2}, query, "")
		if err != nil || len(results) != 2 {
			t.Fatalf("search %q = %+v, %v", query, results, err)
		}
		for _, result := range results {
			if result.Kind != "review" || result.BookID != 101 && result.BookID != 103 {
				t.Fatalf("search result = %+v", result)
			}
		}
	}
	for _, query := range []string{"扣子已经", "一个扣子"} {
		results, err := f.service.SearchAnnotations(ctx, Viewer{UserID: 2}, query, "")
		want := 0
		if query == "一个扣子" {
			want = 2
		}
		if err != nil || len(results) != want {
			t.Fatalf("long CJK search %q = %+v, %v", query, results, err)
		}
	}
	results, err := f.service.SearchAnnotations(ctx, Viewer{UserID: 2}, "_", "")
	if err != nil || len(results) != 0 {
		t.Fatalf("literal underscore = %+v, %v", results, err)
	}
	admin, err := f.service.SearchAnnotations(ctx, Viewer{UserID: 1, IsAdmin: true}, "扣子", "")
	if err != nil || len(admin) != 1 {
		t.Fatalf("admin must search only own content = %+v, %v", admin, err)
	}
}

func TestSearchImageCommentReportsCommentKind(t *testing.T) {
	f := newReadingFixture(t)
	ctx := context.Background()
	const id = "018f0f7e-7b00-7000-8000-000000000001"
	asset := strings.Repeat("a", 64)
	if _, err := f.db.Writer.ExecContext(ctx, `INSERT INTO highlights
		(id, user_id, book_id, book_file_id, locator, position, text, style, body_md, asset_sha256, created_at, updated_at, rev)
		VALUES (?, 2, 101, 201, '{}', 0.5, 'shared image passage', 'highlight', '', ?, 100, 100, 1)`,
		id, asset); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Writer.ExecContext(ctx, `INSERT INTO highlights_fts (rowid, text, user_id, book_id)
		SELECT seq, text, user_id, book_id FROM highlights`); err != nil {
		t.Fatal(err)
	}
	results, err := f.service.SearchAnnotations(ctx, Viewer{UserID: 2}, "image", "")
	if err != nil || len(results) != 1 {
		t.Fatalf("image comment search = %+v, %v", results, err)
	}
	if results[0].Kind != "comment" || results[0].Content != "shared image passage" ||
		results[0].AssetSHA256 == nil || *results[0].AssetSHA256 != asset {
		t.Fatalf("image comment result = %+v", results[0])
	}
	if filtered, err := f.service.SearchAnnotations(ctx, Viewer{UserID: 2}, "image", "comment"); err != nil || len(filtered) != 1 {
		t.Fatalf("image comment kind filter = %+v, %v", filtered, err)
	}
}

func TestSearchAnnotationPresentationAndDestinations(t *testing.T) {
	f := newReadingFixture(t)
	ctx := context.Background()
	const underlineID = "018f0f7e-7b00-7000-8000-000000000001"
	const commentID = "018f0f7e-7b00-7000-8000-000000000002"
	for _, statement := range []struct {
		query string
		args  []any
	}{
		{
			query: `UPDATE books SET cover_sha256 = ? WHERE id = 101`,
			args:  []any{strings.Repeat("b", 64)},
		},
		{
			query: `INSERT INTO book_files (id, book_id, sha256, format, size_bytes, original_filename, created_at)
			VALUES (202, 101, ?, 'pdf', 1, 'book.pdf', 1)`,
			args: []any{strings.Repeat("c", 64)},
		},
		{
			query: `INSERT INTO highlights
			(id, user_id, book_id, book_file_id, locator, position, text, style, body_md, created_at, updated_at, rev)
			VALUES (?, 2, 101, 201, '{"type":"cfi","value":"epubcfi(/6/2)"}',
				0.2, 'shared passage', 'underline', '', 100, 100, 1),
			(?, 2, 101, 201, '{"type":"cfi","value":"epubcfi(/6/4)"}',
				0.4, 'shared passage anchor', 'highlight', 'shared comment', 200, 200, 2)`,
			args: []any{underlineID, commentID},
		},
		{
			query: `INSERT INTO highlights_fts (rowid, text, body, user_id, book_id)
			SELECT seq, text, body_md, user_id, book_id FROM highlights`,
		},
	} {
		if _, err := f.db.Writer.ExecContext(ctx, statement.query, statement.args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, query := range []string{"shared", "sh"} {
		results, err := f.service.SearchAnnotations(ctx, Viewer{UserID: 2}, query, "")
		if err != nil || len(results) != 2 {
			t.Fatalf("search = %+v, %v", results, err)
		}
		for _, result := range results {
			if result.BookTitle != "Visible" || result.CoverURL == nil || *result.CoverURL != "/api/v1/books/101/cover?v="+strings.Repeat("b", 64) ||
				result.BookFileID == nil || *result.BookFileID != 201 {
				t.Fatalf("missing book metadata: %+v", result)
			}
		}
		if results[0].Kind != "comment" || results[0].HighlightID == nil || *results[0].HighlightID != commentID ||
			results[0].Content != "shared comment" || results[0].Anchor != "shared passage anchor" ||
			results[1].Kind != "underline" || results[1].HighlightID == nil || *results[1].HighlightID != underlineID ||
			results[1].Anchor != "" {
			t.Fatalf("missing annotation targets: %+v", results)
		}
		for _, kind := range []string{"comment", "underline", "review", "highlight", "strikeout"} {
			filtered, err := f.service.SearchAnnotations(ctx, Viewer{UserID: 2}, query, kind)
			if err != nil {
				t.Fatal(err)
			}
			want := 0
			if kind == "comment" || kind == "underline" {
				want = 1
			}
			if len(filtered) != want || (want == 1 && filtered[0].ID != map[string]string{
				"comment": commentID, "underline": underlineID,
			}[kind]) {
				t.Fatalf("search %q kind %q = %+v", query, kind, filtered)
			}
		}
	}
	if _, err := f.service.SearchAnnotations(ctx, Viewer{UserID: 2}, "shared", "invalid"); err == nil {
		t.Fatal("expected invalid kind to be rejected")
	}
	if _, err := f.service.SearchAnnotations(ctx, Viewer{UserID: 2}, "shared", "book_note"); err == nil {
		t.Fatal("expected removed kind to be rejected")
	}
}

func TestSearchAnnotationKindBeforeResultCap(t *testing.T) {
	f := newReadingFixture(t)
	ctx := context.Background()
	for i := 1; i <= 105; i++ {
		style := "highlight"
		if i == 105 {
			style = "underline"
		}
		if _, err := f.db.Writer.ExecContext(ctx, `INSERT INTO highlights
			(id, user_id, book_id, book_file_id, locator, position, text, style, created_at, updated_at, rev)
			VALUES (?, 2, 101, 201, '{}', ?, 'shared passage', ?, ?, ?, 1)`,
			fmt.Sprintf("018f0f7e-7b00-7000-8000-%012d", i), float64(i)/106, style, i, i); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.db.Writer.ExecContext(ctx, `INSERT INTO highlights_fts (rowid, text, user_id, book_id)
		SELECT seq, text, user_id, book_id FROM highlights`); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{"shared", "sh"} {
		results, err := f.service.SearchAnnotations(ctx, Viewer{UserID: 2}, query, "underline")
		if err != nil || len(results) != 1 || results[0].Kind != "underline" {
			t.Fatalf("filter before cap %q = %+v, %v", query, results, err)
		}
	}
}
