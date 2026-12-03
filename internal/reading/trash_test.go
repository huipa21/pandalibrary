package reading

import (
	"context"
	"testing"
	"time"

	"pandalibrary/internal/catalog"
	"pandalibrary/internal/trash"
)

func TestTrashHighlightRestoresAndPurgeRejectsSync(t *testing.T) {
	f := newReadingFixture(t)
	ctx := context.Background()
	viewer := Viewer{UserID: 2}
	h := "018f0f7e-7b00-7000-8000-000000000001"
	push := func(mutations ...Mutation) {
		t.Helper()
		result, err := f.service.Push(ctx, viewer, PushRequest{Mutations: mutations})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range result.Results {
			if r.Status != "applied" {
				t.Fatalf("mutation = %+v", r)
			}
		}
	}
	push(mutation("highlights", h, "", "upsert",
		`{"book_id":101,"locator":{"cfi":"b"},"position":0.4,"text":"alpha highlight","color":"yellow","body_md":"alpha comment"}`, 1400))
	push(mutation("highlights", h, "", "delete", `{}`, 1600))
	s := trash.NewService(f.db.Writer)
	v := catalog.Viewer{UserID: 2}
	items, err := s.List(ctx, v, []string{"annotation"}, "")
	if err != nil || len(items) != 1 || items[0].ID != "highlight:"+h {
		t.Fatalf("trash = %+v, %v", items, err)
	}
	ref := trash.Ref{Type: "annotation", ID: "highlight:" + h}
	if err := s.Apply(ctx, v, []trash.Ref{ref}, true); err != nil {
		t.Fatal(err)
	}
	state, err := f.service.GetBookState(ctx, viewer, 101)
	if err != nil || len(state.Highlights) != 1 || state.Highlights[0].BodyMD != "alpha comment" {
		t.Fatalf("restored state = %+v, %v", state, err)
	}
	search, err := f.service.SearchAnnotations(ctx, viewer, "alpha", "")
	if err != nil || len(search) != 1 || search[0].Kind != "comment" || search[0].Content != "alpha comment" {
		t.Fatalf("restored search = %+v, %v", search, err)
	}
	f.service.now = func() time.Time { return time.Now().Add(time.Second) }
	now := time.Now().UnixMilli() + 500
	push(mutation("highlights", h, "", "delete", `{}`, now))
	if err := s.Apply(ctx, v, []trash.Ref{ref}, false); err != nil {
		t.Fatal(err)
	}
	var body string
	var purged int
	if err := f.db.Reader.QueryRowContext(ctx, `SELECT body_md,purged FROM highlights WHERE id=?`, h).Scan(&body, &purged); err != nil || body != "" || purged != 1 {
		t.Fatalf("purged highlight = %q, %d, %v", body, purged, err)
	}
	result, err := f.service.Push(ctx, viewer, PushRequest{Mutations: []Mutation{
		mutation("highlights", h, "", "upsert", `{"book_id":101,"locator":{"cfi":"b"},"position":0.4,"text":"resurrect","color":"yellow"}`, now+1),
	}})
	if err != nil || len(result.Results) != 1 || result.Results[0].Status != "rejected" {
		t.Fatalf("purged sync replay = %+v, %v", result, err)
	}
}

func TestPurgingCommentScrubsBodyAndKeepsSiblings(t *testing.T) {
	f := newReadingFixture(t)
	ctx := context.Background()
	viewer := Viewer{UserID: 2}
	commented := "018f0f7e-7b00-7000-8000-000000000011"
	plain := "018f0f7e-7b00-7000-8000-000000000012"
	push := func(mutations ...Mutation) {
		t.Helper()
		result, err := f.service.Push(ctx, viewer, PushRequest{Mutations: mutations})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range result.Results {
			if r.Status != "applied" {
				t.Fatalf("mutation = %+v", r)
			}
		}
	}
	push(
		mutation("highlights", commented, "", "upsert",
			`{"book_id":101,"locator":{"cfi":"b"},"position":0.4,"text":"commented passage","color":"yellow","body_md":"private comment"}`, 1000),
		mutation("highlights", plain, "", "upsert",
			`{"book_id":101,"locator":{"cfi":"c"},"position":0.5,"text":"plain passage","color":"yellow"}`, 1000),
		mutation("highlights", commented, "", "delete", `{}`, 1200),
		mutation("highlights", plain, "", "delete", `{}`, 1200),
	)
	s := trash.NewService(f.db.Writer)
	v := catalog.Viewer{UserID: 2}
	if err := s.Apply(ctx, v, []trash.Ref{{Type: "annotation", ID: "highlight:" + commented}}, false); err != nil {
		t.Fatal(err)
	}
	var body string
	var purged int
	if err := f.db.Reader.QueryRowContext(ctx, `SELECT body_md,purged FROM highlights WHERE id=?`, commented).Scan(&body, &purged); err != nil || body != "" || purged != 1 {
		t.Fatalf("purged comment = %q, purged=%d, %v", body, purged, err)
	}
	var plainPurged int
	if err := f.db.Reader.QueryRowContext(ctx, `SELECT purged FROM highlights WHERE id=?`, plain).Scan(&plainPurged); err != nil || plainPurged != 0 {
		t.Fatalf("sibling highlight purged=%d, %v", plainPurged, err)
	}
	items, err := s.List(ctx, v, []string{"annotation"}, "")
	if err != nil || len(items) != 1 || items[0].ID != "highlight:"+plain {
		t.Fatalf("remaining trash = %+v, %v", items, err)
	}
	result, err := f.service.Push(ctx, viewer, PushRequest{Mutations: []Mutation{
		mutation("highlights", commented, "", "upsert",
			`{"book_id":101,"locator":{"cfi":"b"},"position":0.4,"text":"commented passage","color":"yellow","body_md":"private comment"}`, 1400),
	}})
	if err != nil || len(result.Results) != 1 || result.Results[0].Status != "rejected" {
		t.Fatalf("purged comment sync replay = %+v, %v", result, err)
	}
}

func TestTrashDuplicateRestoreRejectsPurgedSiblingSyncReplay(t *testing.T) {
	f := newReadingFixture(t)
	ctx := context.Background()
	viewer := Viewer{UserID: 2}
	newer := "018f0f7e-7b00-7000-8000-000000000021"
	older := "018f0f7e-7b00-7000-8000-000000000022"
	push := func(mutations ...Mutation) {
		t.Helper()
		result, err := f.service.Push(ctx, viewer, PushRequest{Mutations: mutations})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range result.Results {
			if r.Status != "applied" {
				t.Fatalf("mutation = %+v", r)
			}
		}
	}
	push(
		mutation("highlights", older, "", "upsert",
			`{"book_id":101,"locator":{"cfi":"b"},"position":0.4,"text":"shared passage","color":"yellow"}`, 1000),
		mutation("highlights", newer, "", "upsert",
			`{"book_id":101,"locator":{"cfi":"c"},"position":0.5,"text":"shared passage","color":"blue"}`, 1100),
		mutation("highlights", older, "", "delete", `{}`, 1200),
		mutation("highlights", newer, "", "delete", `{}`, 1400),
	)
	s := trash.NewService(f.db.Writer)
	v := catalog.Viewer{UserID: 2}
	items, err := s.List(ctx, v, []string{"highlight"}, "shared passage")
	if err != nil || len(items) != 1 || items[0].ID != "highlight:"+newer {
		t.Fatalf("folded trash = %+v, %v", items, err)
	}
	if err := s.Apply(ctx, v, []trash.Ref{{Type: "annotation", ID: "highlight:" + newer}}, true); err != nil {
		t.Fatal(err)
	}
	state, err := f.service.GetBookState(ctx, viewer, 101)
	if err != nil || len(state.Highlights) != 1 || state.Highlights[0].ID != newer {
		t.Fatalf("restored state = %+v, %v", state, err)
	}
	var text string
	var purged int
	if err := f.db.Reader.QueryRowContext(ctx, `SELECT text,purged FROM highlights WHERE id=?`, older).Scan(&text, &purged); err != nil || text != "" || purged != 1 {
		t.Fatalf("purged sibling = %q, %d, %v", text, purged, err)
	}
	result, err := f.service.Push(ctx, viewer, PushRequest{Mutations: []Mutation{
		mutation("highlights", older, "", "upsert",
			`{"book_id":101,"locator":{"cfi":"b"},"position":0.4,"text":"shared passage","color":"yellow"}`, 1600),
	}})
	if err != nil || len(result.Results) != 1 || result.Results[0].Status != "rejected" {
		t.Fatalf("purged sibling sync replay = %+v, %v", result, err)
	}
}

// TestTrashNormalizedDuplicateRestoreRejectsPurgedSiblingSyncReplay restores the
// comment-carrying row of a punctuation-variant duplicate group and proves the
// purged plain sibling cannot come back through a sync replay.
func TestTrashNormalizedDuplicateRestoreRejectsPurgedSiblingSyncReplay(t *testing.T) {
	f := newReadingFixture(t)
	ctx := context.Background()
	viewer := Viewer{UserID: 2}
	note := "018f0f7e-7b00-7000-8000-000000000031"
	plain := "018f0f7e-7b00-7000-8000-000000000032"
	push := func(mutations ...Mutation) {
		t.Helper()
		result, err := f.service.Push(ctx, viewer, PushRequest{Mutations: mutations})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range result.Results {
			if r.Status != "applied" {
				t.Fatalf("mutation = %+v", r)
			}
		}
	}
	push(
		mutation("highlights", note, "", "upsert",
			`{"book_id":101,"locator":{"cfi":"b"},"position":0.4,"text":"shared passage","color":"yellow","body_md":"kept comment"}`, 1000),
		mutation("highlights", plain, "", "upsert",
			`{"book_id":101,"locator":{"cfi":"c"},"position":0.5,"text":"shared passage!","color":"blue"}`, 1100),
		mutation("highlights", note, "", "delete", `{}`, 1200),
		mutation("highlights", plain, "", "delete", `{}`, 1400),
	)
	s := trash.NewService(f.db.Writer)
	v := catalog.Viewer{UserID: 2}
	items, err := s.List(ctx, v, []string{"annotation"}, "shared passage")
	if err != nil || len(items) != 1 || items[0].ID != "highlight:"+note || items[0].Body != "kept comment" {
		t.Fatalf("folded trash = %+v, %v", items, err)
	}
	if err := s.Apply(ctx, v, []trash.Ref{{Type: "annotation", ID: "highlight:" + note}}, true); err != nil {
		t.Fatal(err)
	}
	state, err := f.service.GetBookState(ctx, viewer, 101)
	if err != nil || len(state.Highlights) != 1 || state.Highlights[0].ID != note ||
		state.Highlights[0].BodyMD != "kept comment" {
		t.Fatalf("restored state = %+v, %v", state, err)
	}
	var text string
	var purged int
	if err := f.db.Reader.QueryRowContext(ctx, `SELECT text,purged FROM highlights WHERE id=?`, plain).Scan(&text, &purged); err != nil || text != "" || purged != 1 {
		t.Fatalf("purged sibling = %q, %d, %v", text, purged, err)
	}
	result, err := f.service.Push(ctx, viewer, PushRequest{Mutations: []Mutation{
		mutation("highlights", plain, "", "upsert",
			`{"book_id":101,"locator":{"cfi":"c"},"position":0.5,"text":"shared passage!","color":"blue"}`, 1600),
	}})
	if err != nil || len(result.Results) != 1 || result.Results[0].Status != "rejected" {
		t.Fatalf("purged sibling sync replay = %+v, %v", result, err)
	}
}
