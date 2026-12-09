package bookheap

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"pandalibrary/internal/catalog"
)

func grantLibraryRole(t *testing.T, f assignFixture, libraryID, userID int64, role string) {
	t.Helper()
	if _, err := f.db.Writer.Exec(`
		INSERT INTO library_access (library_id, user_id, granted_at, role) VALUES (?, ?, 1, ?)
		ON CONFLICT (library_id, user_id) DO UPDATE SET role = excluded.role`, libraryID, userID, role); err != nil {
		t.Fatal(err)
	}
}

func TestUploaderScoping(t *testing.T) {
	f := newAssignFixture(t)
	ctx := context.Background()
	grantLibraryRole(t, f, 1, 2, "editor")
	editor := catalog.Viewer{UserID: 2}

	adminItem, err := f.service.Upload(ctx, admin, ScopePublic, "admin.epub", bytes.NewReader(testEPUB(t, "admin")))
	if err != nil {
		t.Fatal(err)
	}
	editorItem, err := f.service.Upload(ctx, editor, ScopePublic, "editor.epub", bytes.NewReader(testEPUB(t, "editor")))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Writer.Exec(`INSERT INTO bookheap_items
		(rel_path, file_name, size_bytes, mtime_ns, title, source, status, created_at, updated_at)
		VALUES ('legacy.epub', 'legacy.epub', 1, 1, 'Legacy', 'scan', 'ready', 1, 1)`); err != nil {
		t.Fatal(err)
	}

	adminPage, err := f.service.List(ctx, admin, ScopePublic, ListOptions{})
	if err != nil || adminPage.Total != 2 || len(adminPage.Items) != 2 {
		t.Fatalf("admin list total=%d items=%d err=%v", adminPage.Total, len(adminPage.Items), err)
	}
	editorPage, err := f.service.List(ctx, editor, ScopePublic, ListOptions{})
	if err != nil || editorPage.Total != 1 || len(editorPage.Items) != 1 || editorPage.Items[0].ID != editorItem.ID {
		t.Fatalf("editor list=%+v err=%v", editorPage, err)
	}
	if _, err := f.service.Get(ctx, editor, ScopePublic, adminItem.ID); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("editor read admin item: %v", err)
	}
	if _, err := f.service.Get(ctx, admin, ScopePublic, editorItem.ID); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("admin read editor item: %v", err)
	}
	if _, err := f.service.Get(ctx, editor, ScopePublic, 0); !errors.Is(err, catalog.ErrInvalid) {
		t.Fatalf("invalid item id: %v", err)
	}
	results, err := f.service.Delete(ctx, editor, ScopePublic, []int64{adminItem.ID})
	if err != nil || len(results) != 1 || results[0].Error == nil || *results[0].Error != DeleteNotFound {
		t.Fatalf("editor delete admin item: %+v %v", results, err)
	}
	if _, err := f.service.Get(ctx, admin, ScopePublic, adminItem.ID); err != nil {
		t.Fatalf("admin item was deleted: %v", err)
	}
}

func TestDuplicateIsolationAndScanOwnership(t *testing.T) {
	f := newAssignFixture(t)
	ctx := context.Background()
	grantLibraryRole(t, f, 1, 2, "editor")
	editor := catalog.Viewer{UserID: 2}

	data := testEPUB(t, "same")
	adminItem, err := f.service.Upload(ctx, admin, ScopePublic, "same.epub", bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	editorItem, err := f.service.Upload(ctx, editor, ScopePublic, "same.epub", bytes.NewReader(data))
	if err != nil {
		t.Fatalf("cross-user upload rejected as duplicate: %v", err)
	}
	var duplicate *DuplicateError
	if _, err := f.service.Upload(ctx, editor, ScopePublic, "same again.epub", bytes.NewReader(data)); !errors.As(err, &duplicate) || duplicate.ItemID != editorItem.ID {
		t.Fatalf("editor duplicate = %+v, %v", duplicate, err)
	}
	if _, err := f.service.Upload(ctx, admin, ScopePublic, "same again.epub", bytes.NewReader(data)); !errors.As(err, &duplicate) || duplicate.ItemID != adminItem.ID {
		t.Fatalf("admin duplicate = %+v, %v", duplicate, err)
	}

	f.write(t, "scanned.epub", testEPUB(t, "scanned"), 0)
	f.service.settle = 0
	if scan := f.scan(t); scan.Added != 1 {
		t.Fatalf("scan = %+v", scan)
	}
	var addedBy int64
	if err := f.db.Reader.QueryRow(`SELECT added_by FROM bookheap_items WHERE rel_path = 'scanned.epub'`).Scan(&addedBy); err != nil || addedBy != 1 {
		t.Fatalf("scanned added_by=%d err=%v", addedBy, err)
	}
}

func TestAssignRoleChecks(t *testing.T) {
	f := newAssignFixture(t)
	ctx := context.Background()
	grantLibraryRole(t, f, 1, 2, "editor")
	editor := catalog.Viewer{UserID: 2}
	for _, statement := range []string{
		`INSERT INTO libraries (id,name,slug,created_at,updated_at) VALUES (2,'Other','other',1,1)`,
		`INSERT INTO library_access (library_id,user_id,granted_at,role) VALUES (2,2,1,'reader')`,
		`INSERT INTO libraries (id,name,slug,kind,personal_owner_id,created_at,updated_at)
			VALUES (3,'Private Shelf','private-2','personal',2,1,1)`,
		`INSERT INTO library_access (library_id,user_id,granted_at,role) VALUES (3,2,1,'owner')`,
	} {
		if _, err := f.db.Writer.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}

	owned, err := f.service.Upload(ctx, editor, ScopePublic, "owned.epub", bytes.NewReader(testEPUB(t, "owned")))
	if err != nil {
		t.Fatal(err)
	}
	forbidden, err := f.service.Upload(ctx, editor, ScopePublic, "forbidden.epub", bytes.NewReader(testEPUB(t, "forbidden")))
	if err != nil {
		t.Fatal(err)
	}
	personal, err := f.service.Upload(ctx, editor, ScopePublic, "personal.epub", bytes.NewReader(testEPUB(t, "personal")))
	if err != nil {
		t.Fatal(err)
	}
	adminItem, err := f.service.Upload(ctx, admin, ScopePublic, "admin.epub", bytes.NewReader(testEPUB(t, "admin")))
	if err != nil {
		t.Fatal(err)
	}

	results, err := f.service.Assign(ctx, editor, ScopePublic, []int64{owned.ID}, 1, nil, "")
	if err != nil || !results[0].OK {
		t.Fatalf("editor assign to managed library: %+v %v", results, err)
	}
	if _, err := f.service.Assign(ctx, editor, ScopePublic, []int64{forbidden.ID}, 2, nil, ""); !errors.Is(err, catalog.ErrForbidden) {
		t.Fatalf("reader-only library: %v", err)
	}
	if _, err := f.service.Assign(ctx, editor, ScopePublic, []int64{personal.ID}, 3, nil, ""); !errors.Is(err, catalog.ErrInvalid) {
		t.Fatalf("personal library target: %v", err)
	}
	results, err = f.service.Assign(ctx, editor, ScopePublic, []int64{adminItem.ID}, 1, nil, "")
	if err != nil || len(results) != 1 || results[0].OK || results[0].Error == nil || *results[0].Error != AssignNotFound {
		t.Fatalf("editor assign admin item: %+v %v", results, err)
	}
	if _, err := f.service.Assign(ctx, admin, ScopePublic, []int64{adminItem.ID}, 2, nil, ""); err != nil {
		t.Fatalf("admin assign to unowned library: %v", err)
	}
}
