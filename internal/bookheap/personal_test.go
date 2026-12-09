package bookheap

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"pandalibrary/internal/catalog"
)

func TestPersonalUploadLandsUnderPrivatePrefix(t *testing.T) {
	f := newAssignFixture(t)
	ctx := context.Background()
	user := catalog.Viewer{UserID: 2}
	item, err := f.service.Upload(ctx, user, ScopePersonal, "Private.epub", bytes.NewReader(testEPUB(t, "private")))
	if err != nil {
		t.Fatal(err)
	}
	if item.RelPath != "private/2/Private.epub" || item.FileName != "Private.epub" {
		t.Fatalf("item = %+v", item)
	}
	if _, err := os.Stat(filepath.Join(f.heap, "private", "2", "Private.epub")); err != nil {
		t.Fatalf("private file: %v", err)
	}
	var visibility string
	var addedBy int64
	if err := f.db.Reader.QueryRow(`SELECT visibility, added_by FROM bookheap_items WHERE id = ?`, item.ID).Scan(&visibility, &addedBy); err != nil {
		t.Fatal(err)
	}
	if visibility != "private" || addedBy != 2 {
		t.Fatalf("row visibility=%q added_by=%d", visibility, addedBy)
	}
	public, err := f.service.List(ctx, admin, ScopePublic, ListOptions{})
	if err != nil || public.Total != 0 || len(public.Items) != 0 {
		t.Fatalf("public list = %+v, %v", public, err)
	}
	personal, err := f.service.List(ctx, user, ScopePersonal, ListOptions{})
	if err != nil || personal.Total != 1 || len(personal.Items) != 1 || personal.Items[0].ID != item.ID {
		t.Fatalf("personal list = %+v, %v", personal, err)
	}
}

func TestPersonalItemInvisibleToPublicScope(t *testing.T) {
	f := newAssignFixture(t)
	ctx := context.Background()
	user := catalog.Viewer{UserID: 2}
	item, err := f.service.Upload(ctx, user, ScopePersonal, "Private.epub", bytes.NewReader(testEPUB(t, "private")))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.Get(ctx, admin, ScopePublic, item.ID); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("admin get personal item: %v", err)
	}
	deleted, err := f.service.Delete(ctx, admin, ScopePublic, []int64{item.ID})
	if err != nil || len(deleted) != 1 || deleted[0].Error == nil || *deleted[0].Error != DeleteNotFound {
		t.Fatalf("admin delete personal item = %+v, %v", deleted, err)
	}
	assigned, err := f.service.Assign(ctx, admin, ScopePublic, []int64{item.ID}, 1, nil, "")
	if err != nil || len(assigned) != 1 || assigned[0].Error == nil || *assigned[0].Error != AssignNotFound {
		t.Fatalf("admin assign personal item = %+v, %v", assigned, err)
	}
}

func TestScanSkipsPrivateDirectory(t *testing.T) {
	f := newAssignFixture(t)
	f.write(t, "private/1/secret.epub", testEPUB(t, "secret"), time.Hour)
	scan := f.scan(t)
	if scan.Added != 0 || scan.Updated != 0 {
		t.Fatalf("scan = %+v", scan)
	}
	if count := f.count(t, `SELECT count(*) FROM bookheap_items`); count != 0 {
		t.Fatalf("private file was indexed: %d", count)
	}
	if _, err := os.Stat(filepath.Join(f.heap, "private", "1", "secret.epub")); err != nil {
		t.Fatalf("private file removed: %v", err)
	}
}

func TestPersonalAssignImportsIntoPersonalLibrary(t *testing.T) {
	f := newAssignFixture(t)
	ctx := context.Background()
	user := catalog.Viewer{UserID: 2}
	shelf := f.shelf(t, user, catalog.ShelfInput{Kind: "private", Name: "Mine"})
	item, err := f.service.Upload(ctx, user, ScopePersonal, "Book.epub", bytes.NewReader(testEPUB(t, "personal assign")))
	if err != nil {
		t.Fatal(err)
	}
	results, err := f.service.Assign(ctx, user, ScopePersonal, []int64{item.ID}, 0, []int64{shelf}, "")
	if err != nil {
		t.Fatal(err)
	}
	assertAllOK(t, results, []int64{item.ID})
	f.start(t)
	eventually(t, "personal import", func() bool {
		_, statErr := os.Stat(filepath.Join(f.heap, "private", "2", "Book.epub"))
		return f.count(t, `SELECT count(*) FROM bookheap_items WHERE id = ?`, item.ID) == 0 && errors.Is(statErr, os.ErrNotExist)
	})
	personalID, err := f.catalog.PersonalLibraryID(ctx, user)
	if err != nil {
		t.Fatal(err)
	}
	var owner, libraryID int64
	var visibility string
	if err := f.db.Reader.QueryRow(`SELECT owner_id, visibility, library_id FROM books`).Scan(&owner, &visibility, &libraryID); err != nil {
		t.Fatal(err)
	}
	if owner != 2 || visibility != "private" || libraryID != personalID {
		t.Fatalf("book owner=%d visibility=%q library=%d want personal %d", owner, visibility, libraryID, personalID)
	}
	if members := f.count(t, `SELECT count(*) FROM shelf_books WHERE shelf_id = ?`, shelf); members != 1 {
		t.Fatalf("shelf members = %d", members)
	}
}

func TestPersonalAssignQuotaExceeded(t *testing.T) {
	f := newAssignFixture(t)
	ctx := context.Background()
	user := catalog.Viewer{UserID: 2}
	item, err := f.service.Upload(ctx, user, ScopePersonal, "Book.epub", bytes.NewReader(testEPUB(t, "personal quota")))
	if err != nil {
		t.Fatal(err)
	}
	f.quota.err = errors.New("private shelf quota exceeded")
	results, err := f.service.Assign(ctx, user, ScopePersonal, []int64{item.ID}, 0, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].OK || results[0].Error == nil || *results[0].Error != AssignQuota {
		t.Fatalf("results = %+v", results)
	}
	got, err := f.service.Get(ctx, user, ScopePersonal, item.ID)
	if err != nil || got.Status != StatusReady || got.ImportJobID != nil {
		t.Fatalf("item = %+v, %v", got, err)
	}
	if jobs := f.count(t, `SELECT count(*) FROM import_jobs`); jobs != 0 {
		t.Fatalf("jobs = %d", jobs)
	}
	if _, err := os.Stat(filepath.Join(f.heap, "private", "2", "Book.epub")); err != nil {
		t.Fatalf("heap file removed: %v", err)
	}
}

func TestPersonalListIsolation(t *testing.T) {
	f := newAssignFixture(t)
	ctx := context.Background()
	user := catalog.Viewer{UserID: 2}
	if _, err := f.service.Upload(ctx, user, ScopePersonal, "Mine.epub", bytes.NewReader(testEPUB(t, "mine"))); err != nil {
		t.Fatal(err)
	}
	adminPage, err := f.service.List(ctx, admin, ScopePersonal, ListOptions{})
	if err != nil || adminPage.Total != 0 || len(adminPage.Items) != 0 {
		t.Fatalf("admin personal list = %+v, %v", adminPage, err)
	}
	userPage, err := f.service.List(ctx, user, ScopePersonal, ListOptions{})
	if err != nil || userPage.Total != 1 || len(userPage.Items) != 1 {
		t.Fatalf("user personal list = %+v, %v", userPage, err)
	}
}

// Legacy rows (added_by IS NULL) belong to the shared public heap. Administrators
// browsing the personal scope must not see a private orphan left behind when an
// account was deleted, while the public scope still lists its legacy row.
func TestAdminPersonalScopeExcludesLegacy(t *testing.T) {
	f := newAssignFixture(t)
	ctx := context.Background()
	if _, err := f.db.Writer.ExecContext(ctx, `INSERT INTO bookheap_items
		(rel_path, file_name, size_bytes, mtime_ns, title, source, status, visibility, added_by, created_at, updated_at)
		VALUES
		('private/orphan.epub','orphan.epub',10,0,'Orphan','scan','ready','private',NULL,1,1),
		('legacy.epub','legacy.epub',10,0,'Legacy','scan','ready','library',NULL,1,1)`); err != nil {
		t.Fatal(err)
	}
	personal, err := f.service.List(ctx, admin, ScopePersonal, ListOptions{})
	if err != nil || personal.Total != 0 || len(personal.Items) != 0 {
		t.Fatalf("admin personal list = %+v, %v", personal, err)
	}
	public, err := f.service.List(ctx, admin, ScopePublic, ListOptions{})
	if err != nil || public.Total != 1 || len(public.Items) != 1 || public.Items[0].Title != "Legacy" {
		t.Fatalf("admin public list = %+v, %v", public, err)
	}
}
