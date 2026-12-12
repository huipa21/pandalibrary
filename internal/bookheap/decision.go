package bookheap

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"

	"pandalibrary/internal/catalog"
	"pandalibrary/internal/db"
	"pandalibrary/internal/db/sqlc"
	"pandalibrary/internal/importer"
	"pandalibrary/internal/search"
)

// DecisionKind classifies what an upload's content hash or metadata matched.
type DecisionKind string

const (
	DecisionNone       DecisionKind = "none"
	DecisionRestore    DecisionKind = "restore"
	DecisionCandidates DecisionKind = "candidates"
)

// decisionPending is the persisted bookheap_items.decision_state value that
// blocks assignment and review until the uploader chooses.
const decisionPending = "pending"

// Decision tells the client how a paused upload should be resolved. Restore
// carries the single tombstoned book to restore; Candidates carries the books
// the upload may be attached to (or imported as a new book instead).
type Decision struct {
	Kind        DecisionKind            `json:"kind"`
	ItemID      int64                   `json:"item_id"`
	BookID      *int64                  `json:"book_id,omitempty"`
	BookTitle   *string                 `json:"book_title,omitempty"`
	LibraryName *string                 `json:"library_name,omitempty"`
	CanAttach   bool                    `json:"can_attach"`
	Candidates  []catalog.BookCandidate `json:"candidates,omitempty"`
}

// NoticeKind classifies a non-blocking observation about an accepted upload.
type NoticeKind string

// NoticeCrossLibrary reports that the same content already exists in another
// library; the upload itself is imported into the target library.
const NoticeCrossLibrary NoticeKind = "cross_library"

// Notice describes an accepted upload that needs no decision. The file imports
// normally and reuses the existing content-addressed blob; the notice only tells
// the client which other book matched.
type Notice struct {
	Kind        NoticeKind `json:"kind"`
	BookID      int64      `json:"book_id"`
	BookTitle   string     `json:"book_title"`
	LibraryName string     `json:"library_name"`
}

// proposedIDs lists the books the pending decision may restore or attach to.
func (d *Decision) proposedIDs() []int64 {
	ids := []int64{}
	if d.Kind == DecisionRestore {
		if d.BookID != nil {
			ids = append(ids, *d.BookID)
		}
		return ids
	}
	for _, candidate := range d.Candidates {
		ids = append(ids, candidate.BookID)
	}
	if len(ids) == 0 && d.BookID != nil {
		ids = append(ids, *d.BookID)
	}
	return ids
}

// resolveDecision inspects a freshly inserted item against existing catalog
// content. A live book in the target library is a plain duplicate error, a book
// the uploader may restore becomes a restore decision, and a metadata match
// inside the target library offers attach candidates. Hash matches in other
// libraries never pause the upload: the item imports into the target library,
// reuses the existing blob, and reports a cross-library notice while that other
// book is still live or archived. Readers whose public submission awaits review
// never get a restore or attach action. Without a target library nothing is
// resolved.
func (s *Service) resolveDecision(ctx context.Context, queries *sqlc.Queries, viewer catalog.Viewer, scope Scope, row sqlc.BookheapItem, targetLibraryID int64) (*Decision, *Notice, error) {
	decision := &Decision{Kind: DecisionNone, ItemID: row.ID}
	if targetLibraryID <= 0 || !row.Sha256.Valid {
		return decision, nil, nil
	}
	reviewPending := row.ApprovalState == ApprovalPending
	canAttach := !reviewPending && s.canManageLibrary(ctx, viewer, targetLibraryID)
	matches, err := queries.BookFilesBySHAIncludingDeleted(ctx, sqlc.BookFilesBySHAIncludingDeletedParams{
		Sha256: row.Sha256.String, UserID: viewer.UserID,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("load book file hashes: %w", err)
	}
	var target []sqlc.BookFilesBySHAIncludingDeletedRow
	var notice *Notice
	for _, match := range matches {
		if match.LibraryID == targetLibraryID && !match.LibraryDeletedAt.Valid {
			target = append(target, match)
			continue
		}
		// A deleted or purged book elsewhere is no longer "already in the
		// library", so only live and archived copies are worth reporting.
		if notice == nil && !match.LibraryDeletedAt.Valid &&
			!match.BookDeletedAt.Valid && !match.PurgedAt.Valid {
			notice = &Notice{
				Kind: NoticeCrossLibrary, BookID: match.BookID,
				BookTitle: match.Title, LibraryName: match.LibraryName,
			}
		}
	}
	if len(target) > 0 {
		for _, match := range target {
			if !match.BookDeletedAt.Valid && !match.ArchivedAt.Valid && !match.PurgedAt.Valid {
				return nil, nil, &DuplicateError{BookID: match.BookID, BookTitle: match.Title, LibraryName: match.LibraryName}
			}
		}
		for _, match := range target {
			if !s.canRestore(scope, viewer, match) {
				continue
			}
			bookID, title, library := match.BookID, match.Title, match.LibraryName
			return &Decision{
				Kind: DecisionRestore, ItemID: row.ID, BookID: &bookID,
				BookTitle: &title, LibraryName: &library, CanAttach: true,
			}, nil, nil
		}
		if reviewPending {
			// A reader cannot restore public content; show the tombstoned book as
			// a hint while leaving the item in the review queue.
			match := target[0]
			bookID, title, library := match.BookID, match.Title, match.LibraryName
			return &Decision{
				Kind: DecisionCandidates, ItemID: row.ID, BookID: &bookID,
				BookTitle: &title, LibraryName: &library,
			}, nil, nil
		}
	}
	if len(matches) > 0 {
		// Every hash match belongs to another library (or to a book this upload
		// cannot restore); leave the item to the normal import path, which
		// reuses the content-addressed blob.
		return decision, notice, nil
	}
	if s.catalog == nil {
		return decision, notice, nil
	}
	candidates, err := s.catalog.BookCandidatesInLibrary(ctx, viewer, row.Title, firstAuthor(row.Authors), "",
		targetLibraryID, scope == ScopePersonal && viewer.PrivateShelfUnlocked)
	if err != nil {
		return nil, nil, err
	}
	if len(candidates) == 0 {
		return decision, notice, nil
	}
	decision = &Decision{Kind: DecisionCandidates, ItemID: row.ID, Candidates: candidates, CanAttach: canAttach}
	return decision, notice, nil
}

// canManageLibrary reports whether the viewer may manage libraryID, which is
// exactly the permission needed to attach a file to one of its books.
func (s *Service) canManageLibrary(ctx context.Context, viewer catalog.Viewer, libraryID int64) bool {
	if s.catalog == nil {
		return false
	}
	return s.catalog.RequireManageLibrary(ctx, viewer, libraryID) == nil
}

// canRestore reports whether the uploader may restore a tombstoned book of the
// target library: administrators for public content, the owner for a personal
// shelf.
func (s *Service) canRestore(scope Scope, viewer catalog.Viewer, match sqlc.BookFilesBySHAIncludingDeletedRow) bool {
	if scope == ScopePersonal {
		return match.OwnerID.Valid && match.OwnerID.Int64 == viewer.UserID
	}
	return viewer.IsAdmin
}

// firstAuthor returns the first author from the item's JSON author array.
func firstAuthor(encoded string) string {
	var authors []string
	if json.Unmarshal([]byte(encoded), &authors) != nil {
		return ""
	}
	for _, author := range authors {
		if author != "" {
			return author
		}
	}
	return ""
}

// DecideItem resolves a paused upload by discarding it, attaching its file to
// an existing book in the target library, or importing it as a new book.
func (s *Service) DecideItem(ctx context.Context, viewer catalog.Viewer, itemID int64, action string, attachBookID int64) (Item, *importer.Job, error) {
	s.commitMu.Lock()
	locked := true
	defer func() {
		if locked {
			s.commitMu.Unlock()
		}
	}()
	row, scope, err := s.decisionItem(ctx, viewer, itemID)
	if err != nil {
		return Item{}, nil, err
	}
	if err := s.decisionAllowed(viewer, row); err != nil {
		return Item{}, nil, err
	}
	switch action {
	case "discard":
		// deleteItem takes commitMu itself, so drop it around the call.
		s.commitMu.Unlock()
		locked = false
		code, err := s.deleteItem(ctx, viewer, scope, row.ID, true)
		s.commitMu.Lock()
		locked = true
		if err != nil {
			return Item{}, nil, err
		}
		if code != "" {
			return Item{}, nil, decisionDeleteError(code)
		}
		return Item{}, nil, nil
	case "attach":
		return s.attachDecision(ctx, viewer, scope, row, attachBookID)
	case "new":
		// Assign takes commitMu per item; release it while the import is queued.
		s.commitMu.Unlock()
		locked = false
		item, job, err := s.importDecision(ctx, viewer, row)
		s.commitMu.Lock()
		locked = true
		return item, job, err
	default:
		return Item{}, nil, fmt.Errorf("%w: the upload decision is invalid", catalog.ErrInvalid)
	}
}

func (s *Service) attachDecision(ctx context.Context, viewer catalog.Viewer, scope Scope, row sqlc.BookheapItem, attachBookID int64) (Item, *importer.Job, error) {
	if s.importer == nil || s.catalog == nil {
		return Item{}, nil, errors.New("bookheap assignment is not configured")
	}
	if attachBookID < 1 || !row.TargetLibraryID.Valid || row.TargetLibraryID.Int64 < 1 {
		return Item{}, nil, fmt.Errorf("%w: attach_book_id must reference a book in the target library", catalog.ErrInvalid)
	}
	targetLibraryID := row.TargetLibraryID.Int64
	if err := s.catalog.RequireManageLibrary(ctx, viewer, targetLibraryID); err != nil {
		return Item{}, nil, err
	}
	ok, err := s.bookInLibrary(ctx, attachBookID, targetLibraryID, viewer.UserID)
	if err != nil {
		return Item{}, nil, err
	}
	if !ok {
		return Item{}, nil, fmt.Errorf("%w: attach_book_id must reference a book in the target library", catalog.ErrInvalid)
	}
	staged, _, code, err := s.stageItem(ctx, row)
	if err != nil {
		return Item{}, nil, err
	}
	if code != "" {
		if code == AssignChanged {
			s.markChanged(ctx, viewer, scope, row.ID)
		}
		return Item{}, nil, decisionDeleteError(code)
	}
	job, err := s.importer.QueueBookUpload(ctx, viewer, targetLibraryID, attachBookID, row.FileName, staged)
	if err != nil {
		return Item{}, nil, errors.Join(err, s.importer.Discard(staged))
	}
	// Keep the heap row (and its file) instead of deleting the original now: a
	// failed attachment must never lose the upload. The row is marked queued and
	// linked to the job so it cannot be re-decided or re-scanned.
	if _, err := s.writer.ExecContext(ctx,
		`UPDATE bookheap_items SET status = 'queued', import_job_id = ?, decision_state = 'none',
    proposed_book_ids = '[]', updated_at = ? WHERE id = ? AND decision_state = 'pending'`,
		nullID(job.ID), s.now().UnixMilli(), row.ID); err != nil {
		s.logger.Error("mark attached bookheap item queued", "item_id", row.ID, "job_id", job.ID, "error", s.safeError(err))
	}
	return Item{}, &job, nil
}

func (s *Service) importDecision(ctx context.Context, viewer catalog.Viewer, row sqlc.BookheapItem) (Item, *importer.Job, error) {
	if s.importer == nil || s.catalog == nil {
		return Item{}, nil, errors.New("bookheap assignment is not configured")
	}
	if !row.TargetLibraryID.Valid || row.TargetLibraryID.Int64 < 1 {
		return Item{}, nil, fmt.Errorf("%w: the item has no target library", catalog.ErrInvalid)
	}
	now := s.now().UnixMilli()
	if err := s.clearDecision(ctx, row.ID, now); err != nil {
		return Item{}, nil, err
	}
	if row.ApprovalState == ApprovalPending {
		// A reader's public submission must stay in the review queue; the reader
		// has no permission to assign it to a library.
		row.DecisionState = "none"
		row.ProposedBookIds = "[]"
		row.UpdatedAt = now
		return itemDTO(row), nil, nil
	}
	scope := scopeFromVisibility(row.Visibility)
	results, err := s.Assign(ctx, viewer, scope, []int64{row.ID}, row.TargetLibraryID.Int64, nil, "")
	if err == nil {
		if len(results) != 1 || !results[0].OK || results[0].ImportJobID == nil {
			code := AssignFailed
			if len(results) == 1 && results[0].Error != nil {
				code = *results[0].Error
			}
			err = fmt.Errorf("%w: the upload could not be imported (%s)", catalog.ErrConflict, code)
		}
	}
	if err != nil {
		if restoreErr := s.restoreDecision(ctx, row, now); restoreErr != nil {
			err = errors.Join(err, restoreErr)
		}
		return Item{}, nil, err
	}
	return Item{}, &importer.Job{ID: *results[0].ImportJobID}, nil
}

// clearDecision removes the pending upload decision before an import is queued.
func (s *Service) clearDecision(ctx context.Context, itemID, now int64) error {
	if _, err := s.writer.ExecContext(ctx,
		`UPDATE bookheap_items SET decision_state = 'none', proposed_book_ids = '[]', updated_at = ? WHERE id = ?`,
		now, itemID); err != nil {
		return fmt.Errorf("clear upload decision: %w", err)
	}
	return nil
}

// restoreDecision puts a failed import back into the pending state with the
// same proposed books and target library so the uploader can try again.
func (s *Service) restoreDecision(ctx context.Context, row sqlc.BookheapItem, now int64) error {
	if _, err := s.writer.ExecContext(ctx,
		`UPDATE bookheap_items SET decision_state = 'pending', proposed_book_ids = ?,
    target_library_id = ?, updated_at = ? WHERE id = ?`,
		row.ProposedBookIds, row.TargetLibraryID, now, row.ID); err != nil {
		return fmt.Errorf("restore upload decision: %w", err)
	}
	return nil
}

// RestoreItem republishes a paused duplicate's file into the catalog and clears
// the book and book-file tombstones so the book becomes readable again.
func (s *Service) RestoreItem(ctx context.Context, viewer catalog.Viewer, itemID int64) (bookID, bookFileID int64, returnErr error) {
	s.commitMu.Lock()
	defer s.commitMu.Unlock()
	if s.importer == nil || s.blobs == nil {
		return 0, 0, errors.New("bookheap restore is not configured")
	}
	row, _, err := s.decisionItem(ctx, viewer, itemID)
	if err != nil {
		return 0, 0, err
	}
	if err := s.decisionAllowed(viewer, row); err != nil {
		return 0, 0, err
	}
	if !row.TargetLibraryID.Valid || row.TargetLibraryID.Int64 < 1 {
		return 0, 0, fmt.Errorf("%w: the item has no target library", catalog.ErrInvalid)
	}
	if s.catalog != nil {
		if err := s.catalog.RequireManageLibrary(ctx, viewer, row.TargetLibraryID.Int64); err != nil {
			return 0, 0, err
		}
	}
	if !row.Sha256.Valid || !row.Format.Valid || row.Format.String == "" {
		return 0, 0, fmt.Errorf("%w: the item has no book format", catalog.ErrInvalid)
	}
	var proposed []int64
	if err := json.Unmarshal([]byte(row.ProposedBookIds), &proposed); err != nil || len(proposed) == 0 || proposed[0] < 1 {
		return 0, 0, fmt.Errorf("%w: the item has no book to restore", catalog.ErrInvalid)
	}
	bookID = proposed[0]

	staged, _, code, err := s.stageItem(ctx, row)
	if err != nil {
		return 0, 0, err
	}
	if code != "" {
		return 0, 0, decisionDeleteError(code)
	}
	if err := s.blobs.PublishBook(ctx, staged, row.Format.String); err != nil {
		return 0, 0, errors.Join(err, s.blobs.RemoveStaged(staged.Token))
	}
	defer func() { returnErr = errors.Join(returnErr, s.blobs.RemoveStaged(staged.Token)) }()

	now := s.now().UnixMilli()
	err = db.WithTx(ctx, s.writer, func(tx *sql.Tx) error {
		queries := sqlc.New(tx)
		var libraryID int64
		if err := tx.QueryRowContext(ctx,
			`SELECT b.library_id FROM books b JOIN libraries l ON l.id = b.library_id AND l.deleted_at IS NULL
WHERE b.id = ?`, bookID,
		).Scan(&libraryID); errors.Is(err, sql.ErrNoRows) {
			return catalog.ErrNotFound
		} else if err != nil {
			return fmt.Errorf("read book library: %w", err)
		}
		if libraryID != row.TargetLibraryID.Int64 {
			// A cross-library hash hit is only ever a candidate, never a restore.
			return catalog.ErrNotFound
		}
		if err := tx.QueryRowContext(ctx,
			`SELECT id FROM book_files WHERE book_id = ? AND sha256 = ? ORDER BY id LIMIT 1`,
			bookID, row.Sha256.String,
		).Scan(&bookFileID); errors.Is(err, sql.ErrNoRows) {
			return catalog.ErrNotFound
		} else if err != nil {
			return fmt.Errorf("find book file: %w", err)
		}
		files, err := queries.BookFileRestoreTombstone(ctx, bookFileID)
		if err != nil {
			return fmt.Errorf("restore book file: %w", err)
		}
		if files == 0 {
			return catalog.ErrNotFound
		}
		books, err := queries.BookRestoreTombstone(ctx, sqlc.BookRestoreTombstoneParams{UpdatedAt: now, BookID: bookID})
		if err != nil {
			return fmt.Errorf("restore book: %w", err)
		}
		if books == 0 {
			return catalog.ErrNotFound
		}
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM highlights_fts WHERE rowid IN (SELECT seq FROM highlights WHERE book_id = ?)`,
			bookID,
		); err != nil {
			return fmt.Errorf("clear highlight index: %w", err)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO highlights_fts (rowid, text, body, user_id, book_id)
SELECT seq, text, body_md, user_id, book_id FROM highlights WHERE book_id = ? AND deleted_at IS NULL`,
			bookID,
		); err != nil {
			return fmt.Errorf("rebuild highlight index: %w", err)
		}
		if err := search.IndexBook(ctx, tx, bookID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM bookheap_items WHERE id = ?`, row.ID); err != nil {
			return fmt.Errorf("delete bookheap row: %w", err)
		}
		return nil
	})
	if err != nil {
		return 0, 0, err
	}
	s.removeHeapFile(row)
	return bookID, bookFileID, nil
}

// decisionItem loads one item the viewer uploaded, trying the public and then
// the personal scope.
func (s *Service) decisionItem(ctx context.Context, viewer catalog.Viewer, itemID int64) (sqlc.BookheapItem, Scope, error) {
	if itemID < 1 {
		return sqlc.BookheapItem{}, "", fmt.Errorf("%w: item ID is invalid", catalog.ErrInvalid)
	}
	for _, scope := range []Scope{ScopePublic, ScopePersonal} {
		visibility, err := scopeVisibility(scope)
		if err != nil {
			return sqlc.BookheapItem{}, "", err
		}
		uploaderID, includeLegacy := uploaderScope(viewer, scope)
		row, err := sqlc.New(s.reader).BookheapGet(ctx, sqlc.BookheapGetParams{
			ID: itemID, Visibility: visibility, UploaderID: uploaderID, IncludeLegacy: includeLegacy,
		})
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return sqlc.BookheapItem{}, "", fmt.Errorf("get bookheap item: %w", err)
		}
		return row, scope, nil
	}
	return sqlc.BookheapItem{}, "", catalog.ErrNotFound
}

// decisionAllowed enforces that the viewer may act on the item and that it is
// paused for a decision.
func (s *Service) decisionAllowed(viewer catalog.Viewer, row sqlc.BookheapItem) error {
	if !row.AddedBy.Valid || row.AddedBy.Int64 != viewer.UserID {
		if !viewer.IsAdmin {
			return catalog.ErrForbidden
		}
	}
	if row.DecisionState != decisionPending {
		return fmt.Errorf("%w: the upload has no pending decision", catalog.ErrInvalid)
	}
	return nil
}

// bookInLibrary reports whether bookID is a live, viewer-visible book in
// libraryID, using the same predicate the importer applies to an attach target.
func (s *Service) bookInLibrary(ctx context.Context, bookID, libraryID, viewerID int64) (bool, error) {
	var found int64
	err := s.reader.QueryRowContext(ctx,
		`SELECT 1 FROM books b
WHERE b.id = ? AND b.library_id = ?
  AND b.deleted_at IS NULL AND b.archived_at IS NULL AND b.purged_at IS NULL
  AND NOT EXISTS (SELECT 1 FROM book_hidden h WHERE h.book_id = b.id AND h.user_id = ?)`,
		bookID, libraryID, viewerID,
	).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("check attach book: %w", err)
	}
	return true, nil
}

// removeHeapFile deletes the heap file after its row is gone; failures are
// logged because the catalog restore has already committed.
func (s *Service) removeHeapFile(row sqlc.BookheapItem) {
	if row.RelPath == "" {
		return
	}
	root, err := os.OpenRoot(s.dir)
	if err != nil {
		s.logger.Error("open bookheap", "error", s.safeError(err))
		return
	}
	defer root.Close()
	if err := root.Remove(native(row.RelPath)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		s.logger.Error("remove restored bookheap file", "item_id", row.ID, "error", s.safeError(err))
	}
}

// decisionDeleteError maps a per-item delete or stage code to a catalog error.
// Assign and delete share the "not_found" and "changed" codes.
func decisionDeleteError(code string) error {
	switch code {
	case DeleteNotFound:
		return catalog.ErrNotFound
	case DeleteBusy, DeleteChanged:
		return fmt.Errorf("%w: the file changed on disk; run a scan to refresh it", catalog.ErrConflict)
	}
	return catalog.ErrConflict
}

// scopeFromVisibility maps an item's stored visibility to its heap scope.
func scopeFromVisibility(visibility string) Scope {
	if visibility == "private" {
		return ScopePersonal
	}
	return ScopePublic
}

// uploadSource is the import job source used by importer.QueueBookUpload for
// attachment uploads. Attach decisions queue on it instead of ImportSource, so
// it carries its own cleanup hook.
const uploadSource = "upload"

// cleanupHook discards the heap row and file that an attach decision leaves
// behind. Attachment jobs target an existing book, so they never carry heap
// ownership, visibility or review metadata: only cleanup is required.
type cleanupHook struct{ service *Service }

var _ importer.Hook = cleanupHook{}

// Started is a no-op for attachments; the row stays 'queued' until it settles.
func (cleanupHook) Started(context.Context, importer.Job, json.RawMessage) error { return nil }

// Imported deletes the queued heap row inside the transaction that attached the
// file, so a committed attachment never leaves a heap item behind.
func (h cleanupHook) Imported(ctx context.Context, tx *sql.Tx, job importer.Job, _ int64, _ json.RawMessage) error {
	return h.service.cleanupAttachedJob(ctx, sqlc.New(tx), job.ID)
}

// Finished drops the queued heap row when the attachment imported no content:
// the file is still in the sandbox but no book holds it.
func (h cleanupHook) Finished(ctx context.Context, job importer.Job, _ json.RawMessage) error {
	switch job.Status {
	case "failed", "duplicate":
		return h.service.cleanupAttachedJob(ctx, sqlc.New(h.service.writer), job.ID)
	}
	return nil
}

// Recover is a no-op: jobs finished before a restart replay through Finished.
func (cleanupHook) Recover(context.Context) error { return nil }

// cleanupAttachedJob deletes the queued heap item linked to an attachment job
// and then removes its file while it is still the one that was queued.
func (s *Service) cleanupAttachedJob(ctx context.Context, queries *sqlc.Queries, jobID int64) error {
	row, err := queries.BookheapQueuedByImportJob(ctx, nullID(jobID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("find attached bookheap item: %w", err)
	}
	if _, err := queries.BookheapDeleteByImportJob(ctx, nullID(jobID)); err != nil {
		return fmt.Errorf("delete attached bookheap item: %w", err)
	}
	s.removeAttachedFile(jobID, row)
	return nil
}

// removeAttachedFile deletes the heap file of a removed attachment row after the
// row is gone. It runs outside any transaction, so failures are only logged.
func (s *Service) removeAttachedFile(jobID int64, row sqlc.BookheapQueuedByImportJobRow) {
	if row.RelPath == "" {
		return
	}
	root, err := os.OpenRoot(s.dir)
	if err != nil {
		s.logger.Error("open bookheap", "error", s.safeError(err))
		return
	}
	defer root.Close()
	info, err := lstatRegular(root, row.RelPath)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	if err != nil || info.Size() != row.SizeBytes || info.ModTime().UnixNano() != row.MtimeNs {
		s.logger.Warn("keeping changed bookheap file after attach", "job_id", jobID, "item_id", row.ID)
		return
	}
	if err := root.Remove(native(row.RelPath)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		s.logger.Error("remove attached bookheap file", "job_id", jobID, "item_id", row.ID, "error", s.safeError(err))
	}
}
