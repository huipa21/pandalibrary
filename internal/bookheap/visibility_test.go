package bookheap

import (
	"bytes"
	"context"
	"testing"

	"pandalibrary/internal/catalog"
)

func TestAssignmentSetsImportedBookVisibility(t *testing.T) {
	f := newAssignFixture(t)
	ctx := context.Background()
	if _, err := f.db.Writer.Exec(`UPDATE users SET role='admin' WHERE id=2`); err != nil {
		t.Fatal(err)
	}
	ids := make(map[string]int64, 2)
	for _, name := range []string{"keeps", "private"} {
		pending, err := f.service.Receive(ctx, admin, name+".epub", bytes.NewReader(testEPUB(t, name)))
		if err != nil {
			t.Fatal(err)
		}
		item, err := f.service.Commit(ctx, admin, pending)
		if err != nil {
			t.Fatal(err)
		}
		ids[name] = item.ID
		var uploaded string
		if err := f.db.Reader.QueryRow(`SELECT visibility FROM bookheap_items WHERE id=?`, item.ID).Scan(&uploaded); err != nil || uploaded != "public" {
			t.Fatalf("%s upload visibility=%q err=%v", name, uploaded, err)
		}
	}
	for name, visibility := range map[string]string{"keeps": "", "private": "private"} {
		result, err := f.service.Assign(ctx, catalog.Viewer{UserID: 2, IsAdmin: true}, []int64{ids[name]}, 1, nil, visibility)
		if err != nil || !result[0].OK {
			t.Fatalf("assign %s=%+v err=%v", name, result, err)
		}
		want := "public"
		if visibility != "" {
			want = visibility
		}
		var queued string
		if err := f.db.Reader.QueryRow(`SELECT visibility FROM bookheap_items WHERE id=?`, ids[name]).Scan(&queued); err != nil || queued != want {
			t.Fatalf("%s queued visibility=%q want %q err=%v", name, queued, want, err)
		}
	}
	f.start(t)
	eventually(t, "both assignments imported", func() bool { return f.count(t, `SELECT count(*) FROM books`) == 2 })
	for visibility, wantOwner := range map[string]int64{"public": 1, "private": 1} {
		var owner int64
		if err := f.db.Reader.QueryRow(`SELECT owner_id FROM books WHERE visibility=?`, visibility).Scan(&owner); err != nil || owner != wantOwner {
			t.Fatalf("%s owner=%d err=%v", visibility, owner, err)
		}
	}
}
