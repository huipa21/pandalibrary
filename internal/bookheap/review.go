package bookheap

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"pandalibrary/internal/catalog"
	"pandalibrary/internal/db/sqlc"
	"pandalibrary/internal/importer"
)

// Approval queue states surfaced to the review UI.
const (
	ReviewConflict = "changed"
	ReviewMissing  = "not_found"
	ReviewInvalid  = "not_reviewable"
	// ReviewDeleted is used only in the upload history snapshot; a deleted
	// submission has no matching bookheap_items approval_state.
	ReviewDeleted = "deleted"
)

// ListSubmissions returns pending submissions, newest first. Only administrators
// may review; the query matches the title and file name.
func (s *Service) ListSubmissions(ctx context.Context, viewer catalog.Viewer, query string, limit int, cursor int64) ([]Item, *string, error) {
	if err := checkAdmin(viewer); err != nil {
		return nil, nil, err
	}
	if limit < 1 {
		limit = 50
	}
	if limit > 100 {
		limit = 100
	}
	if cursor < 0 {
		return nil, nil, fmt.Errorf("%w: cursor is invalid", catalog.ErrInvalid)
	}
	rows, err := sqlc.New(s.reader).BookheapSubmissionList(ctx, sqlc.BookheapSubmissionListParams{
		ApprovalState: ApprovalPending, Query: query, CursorID: cursor, PageLimit: int64(limit + 1),
	})
	if err != nil {
		return nil, nil, fmt.Errorf("list submissions: %w", err)
	}
	items := make([]Item, 0, len(rows))
	for _, row := range rows {
		items = append(items, s.submissionFor(viewer, row))
	}
	var next *string
	if len(items) > limit {
		items = items[:limit]
		value := strconv.FormatInt(items[len(items)-1].ID, 10)
		next = &value
	}
	s.attachSubmitters(ctx, items)
	s.attachIdenticalSubmissions(ctx, items)
	return items, next, nil
}

// GetSubmission returns one pending submission for an administrator.
func (s *Service) GetSubmission(ctx context.Context, viewer catalog.Viewer, id int64) (Item, error) {
	if err := checkAdmin(viewer); err != nil {
		return Item{}, err
	}
	if id < 1 {
		return Item{}, catalog.ErrInvalid
	}
	row, err := sqlc.New(s.reader).BookheapSubmissionGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Item{}, catalog.ErrNotFound
	}
	if err != nil {
		return Item{}, fmt.Errorf("get submission: %w", err)
	}
	item := s.submissionFor(viewer, row)
	s.attachSubmitters(ctx, []Item{item})
	return item, nil
}

// SubmissionFile opens a submission's file for an administrator preview.
func (s *Service) SubmissionFile(ctx context.Context, viewer catalog.Viewer, id int64) (*os.File, fs.FileInfo, string, error) {
	if err := checkAdmin(viewer); err != nil {
		return nil, nil, "", err
	}
	row, err := sqlc.New(s.reader).BookheapSubmissionGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, "", catalog.ErrNotFound
	}
	if err != nil {
		return nil, nil, "", fmt.Errorf("read submission: %w", err)
	}
	root, err := os.OpenRoot(s.dir)
	if err != nil {
		return nil, nil, "", fmt.Errorf("open bookheap: %w", err)
	}
	defer root.Close()
	file, err := root.Open(filepath.FromSlash(row.RelPath))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil, "", catalog.ErrNotFound
		}
		return nil, nil, "", fmt.Errorf("open submission file: %w", err)
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, nil, "", fmt.Errorf("stat submission file: %w", err)
	}
	return file, info, row.FileName, nil
}

// SubmissionCover opens a submission's normalized cover for an administrator.
func (s *Service) SubmissionCover(ctx context.Context, viewer catalog.Viewer, id int64) (catalog.Content, error) {
	if err := checkAdmin(viewer); err != nil {
		return catalog.Content{}, err
	}
	row, err := sqlc.New(s.reader).BookheapSubmissionGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return catalog.Content{}, catalog.ErrNotFound
	}
	if err != nil {
		return catalog.Content{}, fmt.Errorf("read submission: %w", err)
	}
	if !row.CoverSha256.Valid {
		return catalog.Content{}, catalog.ErrNotFound
	}
	file, err := s.blobs.OpenCover(row.CoverSha256.String, false)
	if errors.Is(err, fs.ErrNotExist) {
		return catalog.Content{}, catalog.ErrNotFound
	}
	if err != nil {
		return catalog.Content{}, fmt.Errorf("open submission cover: %w", err)
	}
	return catalog.Content{File: file, Filename: "cover.jpg", ContentType: "image/jpeg", ETag: row.CoverSha256.String}, nil
}

// ApproveSubmission queues one pending submission for import into the public
// library. The conditional state update makes concurrent approvals idempotent:
// only the first wins, the rest report a conflict.
func (s *Service) ApproveSubmission(ctx context.Context, viewer catalog.Viewer, id int64) ([]AssignResult, error) {
	if err := checkAdmin(viewer); err != nil {
		return nil, err
	}
	if s.importer == nil || s.catalog == nil {
		return nil, errors.New("submission review is not configured")
	}
	if id < 1 {
		return nil, fmt.Errorf("%w: submission ID is invalid", catalog.ErrInvalid)
	}
	if err := s.rejectPendingDecision(ctx, id); err != nil {
		return nil, err
	}
	libraryID, err := s.catalog.PublicLibraryID(ctx)
	if err != nil {
		return nil, err
	}
	return s.approveOne(ctx, viewer, id, libraryID)
}

// ApproveSubmissions approves a batch, reporting per-item outcomes.
func (s *Service) ApproveSubmissions(ctx context.Context, viewer catalog.Viewer, ids []int64) ([]AssignResult, error) {
	if err := checkAdmin(viewer); err != nil {
		return nil, err
	}
	if len(ids) < 1 || len(ids) > MaxAssignIDs || !uniquePositive(ids) {
		return nil, fmt.Errorf("%w: ids must contain 1 to %d unique positive integers", catalog.ErrInvalid, MaxAssignIDs)
	}
	libraryID, err := s.catalog.PublicLibraryID(ctx)
	if err != nil {
		return nil, err
	}
	results := make([]AssignResult, 0, len(ids))
	for _, id := range ids {
		itemResults, err := s.approveOne(ctx, viewer, id, libraryID)
		if err != nil {
			code := AssignFailed
			results = append(results, AssignResult{ID: id, Error: &code})
			continue
		}
		results = append(results, itemResults...)
	}
	return results, nil
}

func (s *Service) approveOne(ctx context.Context, viewer catalog.Viewer, id, libraryID int64) ([]AssignResult, error) {
	if err := s.rejectPendingDecision(ctx, id); err != nil {
		return nil, err
	}
	now := s.now().UnixMilli()
	updated, err := sqlc.New(s.writer).BookheapSubmissionMarkApproving(ctx, sqlc.BookheapSubmissionMarkApprovingParams{
		ApprovedBy: nullID(viewer.UserID), ApprovedAt: nullID(now), UpdatedAt: now, ID: id,
	})
	if err != nil {
		return nil, fmt.Errorf("mark submission approving: %w", err)
	}
	if updated == 0 {
		code := ReviewConflict
		return []AssignResult{{ID: id, Error: &code}}, nil
	}
	// Snapshot the approval before staging: the heap row is deleted once the
	// import commits, and history must still show who approved it.
	reviewer := viewer.UserID
	s.recordReview(ctx, id, ApprovalApproving, &reviewer, &now)
	fail := func(code string, cause error) ([]AssignResult, error) {
		s.resetApproval(id)
		if cause != nil {
			s.logger.Error("approve submission", "submission_id", id, "error", s.safeError(cause))
		}
		return []AssignResult{{ID: id, Error: &code}}, nil
	}
	row, err := sqlc.New(s.reader).BookheapSubmissionGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return fail(ReviewMissing, nil)
	}
	if err != nil {
		return nil, fmt.Errorf("read submission: %w", err)
	}
	if !row.Sha256.Valid || (row.Status != StatusReady && row.Status != StatusFailed && row.Status != StatusDuplicate) {
		return fail(ReviewInvalid, nil)
	}
	staged, info, code, err := s.stageItem(ctx, row)
	if err != nil {
		return fail(AssignFailed, err)
	}
	if code != "" {
		return fail(code, nil)
	}
	payload, err := json.Marshal(assignPayload{ItemID: row.ID, RelPath: row.RelPath, Size: row.SizeBytes, MtimeNs: row.MtimeNs, ShelfIDs: []int64{}})
	if err != nil {
		return fail(AssignFailed, errors.Join(err, s.importer.Discard(staged)))
	}
	s.commitMu.Lock()
	defer s.commitMu.Unlock()
	job, err := s.importer.QueueHooked(ctx, viewer, ImportSource, libraryID, jobName(row.FileName), staged, payload,
		func(tx *sql.Tx, job importer.Job) error {
			queued, err := sqlc.New(tx).BookheapSubmissionQueue(ctx, sqlc.BookheapSubmissionQueueParams{
				TargetLibraryID: nullID(libraryID), ImportJobID: nullID(job.ID), UpdatedAt: s.now().UnixMilli(), ID: row.ID,
			})
			if err != nil {
				return fmt.Errorf("queue submission: %w", err)
			}
			if queued == 0 {
				return errAssignSkipped{ReviewConflict}
			}
			if binder, ok := s.policy.(jobBinder); ok {
				if err := binder.BindJob(ctx, tx, row.ID, job.ID); err != nil {
					return err
				}
			}
			return nil
		})
	if err != nil {
		discardErr := s.importer.Discard(staged)
		var skipped errAssignSkipped
		if errors.As(err, &skipped) {
			return fail(skipped.code, discardErr)
		}
		return fail(AssignFailed, errors.Join(err, discardErr))
	}
	s.rememberFile(job.ID, info)
	jobID := job.ID
	return []AssignResult{{ID: id, OK: true, ImportJobID: &jobID}}, nil
}

// DeleteSubmission removes a submission and its sandbox file. Queued and
// importing rows are refused so the importer never loses its source.
func (s *Service) DeleteSubmission(ctx context.Context, viewer catalog.Viewer, id int64) error {
	if err := checkAdmin(viewer); err != nil {
		return err
	}
	if id < 1 {
		return fmt.Errorf("%w: submission ID is invalid", catalog.ErrInvalid)
	}
	s.commitMu.Lock()
	defer s.commitMu.Unlock()
	row, err := sqlc.New(s.reader).BookheapSubmissionGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return catalog.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("read submission: %w", err)
	}
	// Record the deletion before the row disappears: the ledger's item_id is set
	// to NULL by the foreign key when the heap row is removed. Skip rows the
	// delete below will refuse so the snapshot never claims a failed deletion.
	if row.ApprovalState != ApprovalApproving && row.Status != StatusQueued && row.Status != StatusImporting {
		reviewer := viewer.UserID
		now := s.now().UnixMilli()
		s.recordReview(ctx, id, ReviewDeleted, &reviewer, &now)
	}
	deleted, err := sqlc.New(s.writer).BookheapSubmissionDelete(ctx, id)
	if err != nil {
		return fmt.Errorf("delete submission: %w", err)
	}
	if deleted == 0 {
		return catalog.ErrConflict
	}
	if row.RelPath != "" {
		root, err := os.OpenRoot(s.dir)
		if err == nil {
			if removeErr := root.Remove(filepath.FromSlash(row.RelPath)); removeErr != nil && !errors.Is(removeErr, fs.ErrNotExist) {
				s.logger.Error("remove submission file", "submission_id", id, "error", removeErr)
			}
			_ = root.Close()
		}
	}
	return nil
}

// RejectSubmission rejects a pending submission with a mandatory reason.
func (s *Service) RejectSubmission(ctx context.Context, viewer catalog.Viewer, id int64, reason string) error {
	if err := checkAdmin(viewer); err != nil {
		return err
	}
	if id < 1 {
		return fmt.Errorf("%w: submission ID is invalid", catalog.ErrInvalid)
	}
	reason = strings.TrimSpace(reason)
	if reason == "" || len([]rune(reason)) > 500 {
		return fmt.Errorf("%w: a rejection reason of 1 to 500 characters is required", catalog.ErrInvalid)
	}
	now := s.now().UnixMilli()
	updated, err := sqlc.New(s.writer).BookheapSubmissionReject(ctx, sqlc.BookheapSubmissionRejectParams{
		RejectedReason: text(reason), ApprovedBy: nullID(viewer.UserID), ApprovedAt: nullID(now),
		UpdatedAt: now, ID: id,
	})
	if err != nil {
		return fmt.Errorf("reject submission: %w", err)
	}
	if updated == 0 {
		return catalog.ErrConflict
	}
	reviewer := viewer.UserID
	s.recordReview(ctx, id, ApprovalRejected, &reviewer, &now)
	return nil
}

// rejectPendingDecision refuses review while an upload still awaits the
// uploader's duplicate or candidate choice.
func (s *Service) rejectPendingDecision(ctx context.Context, id int64) error {
	row, err := sqlc.New(s.reader).BookheapSubmissionGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read submission: %w", err)
	}
	if row.DecisionState == decisionPending {
		return fmt.Errorf("%w: the submission awaits the uploader's decision", catalog.ErrInvalid)
	}
	return nil
}

func (s *Service) resetApproval(id int64) {
	updated, err := sqlc.New(s.writer).BookheapSubmissionReopen(context.Background(), sqlc.BookheapSubmissionReopenParams{
		UpdatedAt: s.now().UnixMilli(), ID: id,
	})
	if err != nil {
		s.logger.Error("reopen submission", "submission_id", id, "error", s.safeError(err))
		return
	}
	if updated > 0 {
		s.recordReview(context.Background(), id, ApprovalPending, nil, nil)
	}
}

func (s *Service) submissionFor(_ catalog.Viewer, row sqlc.BookheapItem) Item {
	return itemDTO(row)
}

// attachSubmitters fills in each uploader's username for the reviewers. A
// failed lookup leaves the field empty so the client can fall back to the ID;
// identifying the submitter must never break the review queue.
func (s *Service) attachSubmitters(ctx context.Context, items []Item) {
	seen := make(map[int64]bool, len(items))
	ids := make([]int64, 0, len(items))
	for _, item := range items {
		if item.AddedBy == nil || seen[*item.AddedBy] {
			continue
		}
		seen[*item.AddedBy] = true
		ids = append(ids, *item.AddedBy)
	}
	if len(ids) == 0 {
		return
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, len(ids))
	for index, id := range ids {
		args[index] = id
	}
	rows, err := s.reader.QueryContext(ctx, `SELECT id, username FROM users WHERE id IN (`+placeholders+`)`, args...) // #nosec G202 -- only a ? placeholder list is concatenated; every ID is bound through args
	if err != nil {
		s.logger.Warn("load submission submitters", "error", s.safeError(err))
		return
	}
	defer rows.Close()
	names := make(map[int64]string, len(ids))
	for rows.Next() {
		var id int64
		var username string
		if err := rows.Scan(&id, &username); err != nil {
			s.logger.Warn("scan submission submitter", "error", s.safeError(err))
			return
		}
		names[id] = username
	}
	if err := rows.Err(); err != nil {
		s.logger.Warn("load submission submitters", "error", s.safeError(err))
		return
	}
	for index := range items {
		if items[index].AddedBy == nil {
			continue
		}
		if username, ok := names[*items[index].AddedBy]; ok && username != "" {
			value := username
			items[index].Submitter = &value
		}
	}
}

// attachIdenticalSubmissions marks each row whose file is byte-identical to
// another pending submission. Reviewers see when two rows are one document
// uploaded twice instead of two different documents.
func (s *Service) attachIdenticalSubmissions(ctx context.Context, items []Item) {
	rows, err := s.reader.QueryContext(ctx, `
SELECT id, sha256 FROM bookheap_items
WHERE approval_state = ? AND sha256 IS NOT NULL
ORDER BY id`, ApprovalPending)
	if err != nil {
		s.logger.Warn("load identical submissions", "error", s.safeError(err))
		return
	}
	defer rows.Close()
	grouped := make(map[string][]int64)
	for rows.Next() {
		var id int64
		var sha string
		if err := rows.Scan(&id, &sha); err != nil {
			s.logger.Warn("scan identical submissions", "error", s.safeError(err))
			return
		}
		grouped[sha] = append(grouped[sha], id)
	}
	if err := rows.Err(); err != nil {
		s.logger.Warn("load identical submissions", "error", s.safeError(err))
		return
	}
	for index := range items {
		if items[index].SHA256 == nil {
			continue
		}
		for _, other := range grouped[*items[index].SHA256] {
			if other == items[index].ID {
				continue
			}
			value := other
			items[index].DuplicateOfItemID = &value
			break
		}
	}
	partners := make([]int64, 0, len(items))
	seen := make(map[int64]bool, len(items))
	for index := range items {
		partner := items[index].DuplicateOfItemID
		if partner == nil || seen[*partner] {
			continue
		}
		seen[*partner] = true
		partners = append(partners, *partner)
	}
	if len(partners) == 0 {
		return
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(partners)), ",")
	args := make([]any, len(partners))
	for index, id := range partners {
		args[index] = id
	}
	// A failed label lookup leaves the partner IDs in place; naming the partner
	// must never break the review queue.
	// #nosec G202 -- only a ? placeholder list is concatenated; every ID is bound through args
	rows, err = s.reader.QueryContext(ctx, `
SELECT i.id, CASE WHEN trim(i.title) = '' THEN i.file_name ELSE i.title END, COALESCE(u.username, '')
FROM bookheap_items i
LEFT JOIN users u ON u.id = i.added_by
WHERE i.id IN (`+placeholders+`)`, args...)
	if err != nil {
		s.logger.Warn("load identical submissions", "error", s.safeError(err))
		return
	}
	defer rows.Close()
	type partnerLabel struct {
		title     string
		submitter string
	}
	labels := make(map[int64]partnerLabel, len(partners))
	for rows.Next() {
		var id int64
		var label partnerLabel
		if err := rows.Scan(&id, &label.title, &label.submitter); err != nil {
			s.logger.Warn("scan identical submission", "error", s.safeError(err))
			return
		}
		labels[id] = label
	}
	if err := rows.Err(); err != nil {
		s.logger.Warn("load identical submissions", "error", s.safeError(err))
		return
	}
	for index := range items {
		if items[index].DuplicateOfItemID == nil {
			continue
		}
		if label, ok := labels[*items[index].DuplicateOfItemID]; ok {
			items[index].DuplicateOfTitle = label.title
			items[index].DuplicateOfSubmitter = label.submitter
		}
	}
}
