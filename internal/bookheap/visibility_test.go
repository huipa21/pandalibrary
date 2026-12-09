package bookheap

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"testing"

	"pandalibrary/internal/catalog"
)

func TestAssignmentStoresSharedLibraryBooks(t *testing.T) {
	f := newAssignFixture(t)
	ctx := context.Background()
	pending, err := f.service.Receive(ctx, admin, ScopePublic, "shared.epub", bytes.NewReader(testEPUB(t, "shared")))
	if err != nil {
		t.Fatal(err)
	}
	item, err := f.service.Commit(ctx, admin, ScopePublic, pending)
	if err != nil {
		t.Fatal(err)
	}
	var uploaded string
	if err := f.db.Reader.QueryRow(`SELECT visibility FROM bookheap_items WHERE id=?`, item.ID).Scan(&uploaded); err != nil || uploaded != "library" {
		t.Fatalf("upload visibility=%q err=%v", uploaded, err)
	}
	if _, err := f.service.Assign(ctx, admin, ScopePublic, []int64{item.ID}, 1, nil, "private"); !errors.Is(err, catalog.ErrInvalid) {
		t.Fatalf("private assignment: %v", err)
	}
	result, err := f.service.Assign(ctx, admin, ScopePublic, []int64{item.ID}, 1, nil, "")
	if err != nil || !result[0].OK {
		t.Fatalf("assign result=%+v err=%v", result, err)
	}
	var queued string
	if err := f.db.Reader.QueryRow(`SELECT visibility FROM bookheap_items WHERE id=?`, item.ID).Scan(&queued); err != nil || queued != "library" {
		t.Fatalf("queued visibility=%q err=%v", queued, err)
	}
	f.start(t)
	eventually(t, "assignment imported", func() bool { return f.count(t, `SELECT count(*) FROM books`) == 1 })
	var owner sql.NullInt64
	var visibility string
	if err := f.db.Reader.QueryRow(`SELECT owner_id, visibility FROM books`).Scan(&owner, &visibility); err != nil || owner.Valid || visibility != "library" {
		t.Fatalf("book owner=%+v visibility=%q err=%v", owner, visibility, err)
	}
}
