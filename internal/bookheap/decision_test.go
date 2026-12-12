package bookheap

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"testing"

	"pandalibrary/internal/catalog"
	"pandalibrary/internal/db/sqlc"
)

// seedDecisionBook inserts a catalog book with one file for a content hash.
// A deleted book also tombstones its file, matching a soft-deleted duplicate.
func seedDecisionBook(t *testing.T, f assignFixture, id, libraryID int64, title string, ownerID int64, hash string, deleted bool) {
	t.Helper()
	ctx := context.Background()
	var owner any
	visibility := "library"
	if ownerID > 0 {
		owner = ownerID
		visibility = "private"
	}
	var tombstone any
	if deleted {
		tombstone = int64(1)
	}
	if _, err := f.db.Writer.ExecContext(ctx, `INSERT INTO books
		(id, library_id, title, sort_title, owner_id, visibility, deleted_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 1, 1)`,
		id, libraryID, title, title, owner, visibility, tombstone); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Writer.ExecContext(ctx, `INSERT INTO book_files
		(book_id, sha256, format, size_bytes, original_filename, deleted_at, blob_purged_at, created_at)
		VALUES (?, ?, 'epub', 1, 'existing.epub', ?, ?, 1)`,
		id, hash, tombstone, tombstone); err != nil {
		t.Fatal(err)
	}
}

// commitDecisionUpload receives one workbook and commits it into a target
// library, recording the resolved decision.
func commitDecisionUpload(t *testing.T, f assignFixture, viewer catalog.Viewer, scope Scope, name string, data []byte, target int64) (Item, Decision, error) {
	t.Helper()
	ctx := context.Background()
	pending, err := f.service.Receive(ctx, viewer, scope, name, bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	var decision Decision
	item, err := f.service.CommitWith(ctx, viewer, scope, pending, CommitOptions{TargetLibraryID: target, Decision: &decision})
	return item, decision, err
}

func TestResolveDecisionLiveLibraryDuplicate(t *testing.T) {
	f := newAssignFixture(t)
	data := testEPUB(t, "decision live")
	seedDecisionBook(t, f, 77, 1, "Original", 0, sum(data), false)

	_, _, err := commitDecisionUpload(t, f, admin, ScopePublic, "live.epub", data, 1)
	var duplicate *DuplicateError
	if !errors.As(err, &duplicate) {
		t.Fatalf("live duplicate = %v", err)
	}
	if duplicate.BookID != 77 || duplicate.BookTitle != "Original" || duplicate.LibraryName != "Main" {
		t.Fatalf("duplicate = %+v", duplicate)
	}
	if items := f.count(t, `SELECT count(*) FROM bookheap_items`); items != 0 {
		t.Fatalf("duplicate upload left %d heap items", items)
	}
}

func TestResolveDecisionRestoreAndPendingAssignment(t *testing.T) {
	f := newAssignFixture(t)
	ctx := context.Background()
	data := testEPUB(t, "decision restore")
	seedDecisionBook(t, f, 79, 1, "Restore Me", 0, sum(data), true)

	item, decision, err := commitDecisionUpload(t, f, admin, ScopePublic, "restore.epub", data, 1)
	if err != nil {
		t.Fatal(err)
	}
	if decision.Kind != DecisionRestore || decision.BookID == nil || *decision.BookID != 79 ||
		decision.BookTitle == nil || *decision.BookTitle != "Restore Me" ||
		decision.LibraryName == nil || *decision.LibraryName != "Main" || decision.CrossLibrary {
		t.Fatalf("restore decision = %+v", decision)
	}
	var state, proposed string
	if err := f.db.Reader.QueryRowContext(ctx, `SELECT decision_state, proposed_book_ids FROM bookheap_items WHERE id = ?`, item.ID).Scan(&state, &proposed); err != nil {
		t.Fatal(err)
	}
	if state != decisionPending || proposed != "[79]" {
		t.Fatalf("item decision state = %q %q", state, proposed)
	}

	// A non-administrator cannot restore public-library content.
	row, err := sqlc.New(f.db.Reader).BookheapGet(ctx, sqlc.BookheapGetParams{
		ID: item.ID, Visibility: "library", UploaderID: sql.NullInt64{Int64: 1, Valid: true}, IncludeLegacy: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	readerDecision, err := f.service.resolveDecision(ctx, sqlc.New(f.db.Reader), catalog.Viewer{UserID: 2}, ScopePublic, row, 1)
	if err != nil {
		t.Fatal(err)
	}
	if readerDecision.Kind != DecisionNone {
		t.Fatalf("reader decision = %+v", readerDecision)
	}

	// The paused item cannot be assigned until the uploader decides.
	results, err := f.service.Assign(ctx, admin, ScopePublic, []int64{item.ID}, 1, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].OK || results[0].Error == nil || *results[0].Error != AssignPendingDecision {
		t.Fatalf("pending assignment = %+v", results)
	}
}

func TestResolveDecisionPersonalRestoreOwnerOnly(t *testing.T) {
	f := newAssignFixture(t)
	ctx := context.Background()
	personal, err := f.catalog.EnsurePersonalLibrary(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	data := testEPUB(t, "decision personal")
	seedDecisionBook(t, f, 80, personal, "My Book", 2, sum(data), true)

	owner := catalog.Viewer{UserID: 2}
	item, decision, err := commitDecisionUpload(t, f, owner, ScopePersonal, "mine.epub", data, personal)
	if err != nil {
		t.Fatal(err)
	}
	if decision.Kind != DecisionRestore || decision.BookID == nil || *decision.BookID != 80 || decision.CrossLibrary {
		t.Fatalf("personal restore decision = %+v", decision)
	}

	row, err := sqlc.New(f.db.Reader).BookheapGet(ctx, sqlc.BookheapGetParams{
		ID: item.ID, Visibility: "private", UploaderID: sql.NullInt64{Int64: 2, Valid: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	otherDecision, err := f.service.resolveDecision(ctx, sqlc.New(f.db.Reader), catalog.Viewer{UserID: 3}, ScopePersonal, row, personal)
	if err != nil {
		t.Fatal(err)
	}
	if otherDecision.Kind != DecisionNone {
		t.Fatalf("non-owner decision = %+v", otherDecision)
	}
}

func TestResolveDecisionCrossLibraryCandidates(t *testing.T) {
	f := newAssignFixture(t)
	if _, err := f.db.Writer.Exec(`INSERT INTO libraries (id,name,slug,created_at,updated_at) VALUES (2,'Other','other',1,1)`); err != nil {
		t.Fatal(err)
	}
	data := testEPUB(t, "decision cross")
	seedDecisionBook(t, f, 78, 2, "Elsewhere", 0, sum(data), false)

	item, decision, err := commitDecisionUpload(t, f, admin, ScopePublic, "cross.epub", data, 1)
	if err != nil {
		t.Fatal(err)
	}
	if decision.Kind != DecisionCandidates || !decision.CrossLibrary ||
		decision.BookID == nil || *decision.BookID != 78 ||
		decision.BookTitle == nil || *decision.BookTitle != "Elsewhere" ||
		decision.LibraryName == nil || *decision.LibraryName != "Other" {
		t.Fatalf("cross-library decision = %+v", decision)
	}
	var state string
	if err := f.db.Reader.QueryRow(`SELECT decision_state FROM bookheap_items WHERE id = ?`, item.ID).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != decisionPending {
		t.Fatalf("decision state = %q, want pending", state)
	}
}
