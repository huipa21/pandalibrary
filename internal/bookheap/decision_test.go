package bookheap

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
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
// library, recording the resolved decision and any non-blocking notice.
func commitDecisionUpload(t *testing.T, f assignFixture, viewer catalog.Viewer, scope Scope, name string, data []byte, target int64) (Item, Decision, Notice, error) {
	t.Helper()
	ctx := context.Background()
	pending, err := f.service.Receive(ctx, viewer, scope, name, bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	var decision Decision
	var notice Notice
	item, err := f.service.CommitWith(ctx, viewer, scope, pending, CommitOptions{
		TargetLibraryID: target, Decision: &decision, Notice: &notice,
	})
	return item, decision, notice, err
}

func TestResolveDecisionLiveLibraryDuplicate(t *testing.T) {
	f := newAssignFixture(t)
	data := testEPUB(t, "decision live")
	seedDecisionBook(t, f, 77, 1, "Original", 0, sum(data), false)

	_, _, _, err := commitDecisionUpload(t, f, admin, ScopePublic, "live.epub", data, 1)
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

	item, decision, _, err := commitDecisionUpload(t, f, admin, ScopePublic, "restore.epub", data, 1)
	if err != nil {
		t.Fatal(err)
	}
	if decision.Kind != DecisionRestore || decision.BookID == nil || *decision.BookID != 79 ||
		decision.BookTitle == nil || *decision.BookTitle != "Restore Me" ||
		decision.LibraryName == nil || *decision.LibraryName != "Main" {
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
	readerDecision, _, err := f.service.resolveDecision(ctx, sqlc.New(f.db.Reader), catalog.Viewer{UserID: 2}, ScopePublic, row, 1)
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
	item, decision, _, err := commitDecisionUpload(t, f, owner, ScopePersonal, "mine.epub", data, personal)
	if err != nil {
		t.Fatal(err)
	}
	if decision.Kind != DecisionRestore || decision.BookID == nil || *decision.BookID != 80 {
		t.Fatalf("personal restore decision = %+v", decision)
	}

	row, err := sqlc.New(f.db.Reader).BookheapGet(ctx, sqlc.BookheapGetParams{
		ID: item.ID, Visibility: "private", UploaderID: sql.NullInt64{Int64: 2, Valid: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	otherDecision, _, err := f.service.resolveDecision(ctx, sqlc.New(f.db.Reader), catalog.Viewer{UserID: 3}, ScopePersonal, row, personal)
	if err != nil {
		t.Fatal(err)
	}
	if otherDecision.Kind != DecisionNone {
		t.Fatalf("non-owner decision = %+v", otherDecision)
	}
}

func TestResolveDecisionCrossLibraryNotice(t *testing.T) {
	f := newAssignFixture(t)
	if _, err := f.db.Writer.Exec(`INSERT INTO libraries (id,name,slug,created_at,updated_at) VALUES (2,'Other','other',1,1)`); err != nil {
		t.Fatal(err)
	}
	data := testEPUB(t, "decision cross")
	seedDecisionBook(t, f, 78, 2, "Elsewhere", 0, sum(data), false)

	item, decision, notice, err := commitDecisionUpload(t, f, admin, ScopePublic, "cross.epub", data, 1)
	if err != nil {
		t.Fatal(err)
	}
	if decision.Kind != DecisionNone || decision.BookID != nil {
		t.Fatalf("cross-library decision = %+v", decision)
	}
	if notice.Kind != NoticeCrossLibrary || notice.BookID != 78 ||
		notice.BookTitle != "Elsewhere" || notice.LibraryName != "Other" {
		t.Fatalf("cross-library notice = %+v", notice)
	}
	var state string
	if err := f.db.Reader.QueryRow(`SELECT decision_state FROM bookheap_items WHERE id = ?`, item.ID).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "none" {
		t.Fatalf("decision state = %q, want none", state)
	}
}

func TestResolveDecisionCrossLibraryNoticeForArchivedBook(t *testing.T) {
	f := newAssignFixture(t)
	if _, err := f.db.Writer.Exec(`INSERT INTO libraries (id,name,slug,created_at,updated_at) VALUES (2,'Other','other',1,1)`); err != nil {
		t.Fatal(err)
	}
	data := testEPUB(t, "decision archived elsewhere")
	seedDecisionBook(t, f, 82, 2, "Shelved", 0, sum(data), false)
	if _, err := f.db.Writer.Exec(`UPDATE books SET archived_at = 1 WHERE id = 82`); err != nil {
		t.Fatal(err)
	}

	_, decision, notice, err := commitDecisionUpload(t, f, admin, ScopePublic, "archived.epub", data, 1)
	if err != nil {
		t.Fatal(err)
	}
	if decision.Kind != DecisionNone || notice.Kind != NoticeCrossLibrary || notice.BookID != 82 {
		t.Fatalf("archived cross-library decision = %+v notice = %+v", decision, notice)
	}
}

func TestResolveDecisionCrossLibraryNoticeSkipsRemovedBook(t *testing.T) {
	f := newAssignFixture(t)
	if _, err := f.db.Writer.Exec(`INSERT INTO libraries (id,name,slug,created_at,updated_at) VALUES (2,'Other','other',1,1)`); err != nil {
		t.Fatal(err)
	}
	data := testEPUB(t, "decision removed elsewhere")
	seedDecisionBook(t, f, 83, 2, "Gone", 0, sum(data), true)

	_, decision, notice, err := commitDecisionUpload(t, f, admin, ScopePublic, "gone.epub", data, 1)
	if err != nil {
		t.Fatal(err)
	}
	if decision.Kind != DecisionNone || notice.Kind != "" {
		t.Fatalf("removed cross-library decision = %+v notice = %+v", decision, notice)
	}
}

// A reader's pending public submission must not offer an attach action it would
// be refused; can_attach stays false even though the JSON used to omit it.
func TestResolveDecisionPendingReviewCannotAttach(t *testing.T) {
	f := newAssignFixture(t)
	ctx := context.Background()
	data := testEPUB(t, "decision review")
	seedDecisionBook(t, f, 84, 1, "Withdrawn", 0, sum(data), true)

	reader := catalog.Viewer{UserID: 2}
	pending, err := f.service.Receive(ctx, reader, ScopePublic, "review.epub", bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	var decision Decision
	var notice Notice
	if _, err := f.service.CommitWith(ctx, reader, ScopePublic, pending, CommitOptions{
		ApprovalState: ApprovalPending, TargetLibraryID: 1, Decision: &decision, Notice: &notice,
	}); err != nil {
		t.Fatal(err)
	}
	if decision.Kind != DecisionCandidates || decision.BookID == nil || *decision.BookID != 84 {
		t.Fatalf("pending review decision = %+v", decision)
	}
	if decision.CanAttach {
		t.Fatalf("pending review decision allows attaching: %+v", decision)
	}
	encoded, err := json.Marshal(decision)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(encoded, []byte(`"can_attach":false`)) {
		t.Fatalf("decision JSON = %s", encoded)
	}
}
