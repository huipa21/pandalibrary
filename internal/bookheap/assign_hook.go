package bookheap

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"

	"pandalibrary/internal/catalog"
	"pandalibrary/internal/db/sqlc"
	"pandalibrary/internal/importer"
	"pandalibrary/internal/search"
)

const lostJobMessage = "The import job was lost; assign the item again."

// assignHook connects bookheap import jobs to their heap items.
type assignHook struct{ service *Service }

var _ importer.Hook = assignHook{}

func jobID(job importer.Job) sql.NullInt64 { return nullID(job.ID) }

// Started marks the item as importing.
func (h assignHook) Started(ctx context.Context, job importer.Job, _ json.RawMessage) error {
	s := h.service
	_, err := sqlc.New(s.writer).BookheapAssignStarted(ctx, sqlc.BookheapAssignStartedParams{UpdatedAt: s.now().UnixMilli(), ImportJobID: jobID(job)})
	return err
}

// Imported runs inside the importer's book transaction: it adds the book to every target
// shelf the assigning user can still write, skipping the rest, then deletes the heap row.
func (h assignHook) Imported(ctx context.Context, tx *sql.Tx, job importer.Job, bookID int64, payload json.RawMessage) error {
	s := h.service
	queries := sqlc.New(tx)
	row, err := queries.BookheapAssignByJob(ctx, jobID(job))
	if errors.Is(err, sql.ErrNoRows) {
		s.logger.Warn("bookheap import has no queued item", "job_id", job.ID)
		return nil
	}
	if err != nil {
		return fmt.Errorf("find assigned bookheap item: %w", err)
	}
	// Assigned books enter either a public library as shared 'library' books or
	// the owner's personal library as user-owned 'private' books.
	if row.Visibility == "private" {
		if job.UserID == nil || *job.UserID < 1 {
			return fmt.Errorf("bookheap import %d has no owner for a private book", job.ID)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE books SET owner_id = ?, visibility = 'private' WHERE id = ?`,
			*job.UserID, bookID); err != nil {
			return fmt.Errorf("persist assigned book visibility: %w", err)
		}
	} else if _, err := tx.ExecContext(ctx, `UPDATE books SET owner_id = NULL, visibility = ? WHERE id = ?`,
		row.Visibility, bookID); err != nil {
		return fmt.Errorf("persist assigned book visibility: %w", err)
	}
	// The book belongs to whoever submitted the file, not to the administrator
	// who approved the submission.
	if row.AddedBy.Valid {
		if _, err := tx.ExecContext(ctx, `UPDATE books SET added_by = ? WHERE id = ?`, row.AddedBy.Int64, bookID); err != nil {
			return fmt.Errorf("persist book submitter: %w", err)
		}
	}
	if err := applyPublicationSnapshot(ctx, tx, row.ID, bookID); err != nil {
		return fmt.Errorf("apply publication snapshot: %w", err)
	}
	var shelfIDs []int64
	if err := json.Unmarshal([]byte(row.TargetShelfIds), &shelfIDs); err != nil {
		var input assignPayload
		if json.Unmarshal(payload, &input) == nil {
			shelfIDs = input.ShelfIDs
		}
	}
	skipped := 0
	if len(shelfIDs) > 0 {
		viewer, ok, err := assigningViewer(ctx, queries, job)
		if err != nil {
			return err
		}
		now := s.now().UnixMilli()
		for _, shelfID := range shelfIDs {
			if !ok {
				skipped++
				continue
			}
			err := catalog.AddAssignedBookTx(ctx, tx, viewer, shelfID, bookID, now)
			switch {
			case err == nil:
			case errors.Is(err, catalog.ErrNotFound), errors.Is(err, catalog.ErrForbidden),
				errors.Is(err, catalog.ErrConflict), errors.Is(err, catalog.ErrInvalid):
				skipped++
			default:
				return err
			}
		}
	}
	if skipped > 0 {
		s.logger.Warn("skipped bookheap target shelves that are no longer writable", "job_id", job.ID, "book_id", bookID, "skipped", skipped)
	}
	if s.notifier != nil && row.ApprovalState == ApprovalApproving && row.AddedBy.Valid {
		if err := s.notifier.SubmissionApproved(ctx, tx, row.ID, row.AddedBy.Int64, bookID, row.Title); err != nil {
			return fmt.Errorf("notify submission approval: %w", err)
		}
	}
	if _, err := queries.BookheapAssignDeleteImported(ctx, jobID(job)); err != nil {
		return fmt.Errorf("delete imported bookheap item: %w", err)
	}
	return nil
}

func assigningViewer(ctx context.Context, queries *sqlc.Queries, job importer.Job) (catalog.Viewer, bool, error) {
	if job.UserID == nil {
		return catalog.Viewer{}, false, nil
	}
	user, err := queries.BookheapAssignUser(ctx, *job.UserID)
	if errors.Is(err, sql.ErrNoRows) {
		return catalog.Viewer{}, false, nil
	}
	if err != nil {
		return catalog.Viewer{}, false, fmt.Errorf("load assigning user: %w", err)
	}
	if user.Disabled != 0 {
		return catalog.Viewer{}, false, nil
	}
	return catalog.Viewer{UserID: *job.UserID, IsAdmin: user.Role == "admin"}, true, nil
}

// Finished removes the heap file after a committed import, or records a duplicate or
// failure on the heap item. It is safe to run more than once for the same job.
func (h assignHook) Finished(ctx context.Context, job importer.Job, payload json.RawMessage) error {
	s := h.service
	known := s.forgetFile(job.ID)
	switch job.Status {
	case "imported":
		var input assignPayload
		if err := json.Unmarshal(payload, &input); err != nil || input.RelPath == "" {
			return fmt.Errorf("bookheap import %d has no usable manifest payload", job.ID)
		}
		return s.removeImported(ctx, job.ID, input, known)
	case "duplicate":
		var duplicate int64
		if job.DuplicateOfBookID != nil {
			duplicate = *job.DuplicateOfBookID
		}
		return s.finishItem(ctx, job.ID, StatusDuplicate, "", duplicate)
	case "failed":
		message := "import failed"
		if job.Error != nil && *job.Error != "" {
			message = s.safeError(errors.New(*job.Error))
		}
		return s.finishItem(ctx, job.ID, StatusFailed, message, 0)
	}
	return nil
}

func (s *Service) finishItem(ctx context.Context, importJobID int64, status, message string, duplicate int64) error {
	if _, err := sqlc.New(s.writer).BookheapAssignFinish(ctx, sqlc.BookheapAssignFinishParams{
		Status: status, Error: text(message), DuplicateOfBookID: nullID(duplicate), UpdatedAt: s.now().UnixMilli(), ImportJobID: nullID(importJobID),
	}); err != nil {
		return fmt.Errorf("finish bookheap item: %w", err)
	}
	// A failed or duplicate submission returns to the review queue so the
	// administrator can retry or reject it; the file is still in the sandbox.
	if _, err := sqlc.New(s.writer).BookheapSubmissionReset(ctx, nullID(importJobID)); err != nil {
		return fmt.Errorf("reopen reviewed submission: %w", err)
	}
	// Move the history snapshot back to pending only for approved submissions
	// that were reopened; administrator and personal uploads stay legacy.
	var approval string
	err := s.writer.QueryRowContext(ctx,
		`SELECT approval_state FROM bookheap_items WHERE import_job_id = ? LIMIT 1`, importJobID).Scan(&approval)
	switch {
	case err == nil && approval == ApprovalPending:
		s.recordReviewForJob(ctx, importJobID, ApprovalPending, nil, nil)
	case err != nil && !errors.Is(err, sql.ErrNoRows):
		s.logger.Error("read submission approval for history", "job_id", importJobID, "error", s.safeError(err))
	}
	return nil
}

// removeImported deletes the heap file only if it is still the file that was staged.
func (s *Service) removeImported(ctx context.Context, importJobID int64, input assignPayload, known fs.FileInfo) (returnErr error) {
	s.commitMu.Lock()
	defer s.commitMu.Unlock()
	root, err := os.OpenRoot(s.dir)
	if err != nil {
		return fmt.Errorf("open bookheap: %w", err)
	}
	defer func() { returnErr = errors.Join(returnErr, root.Close()) }()
	info, err := lstatRegular(root, input.RelPath)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil || info.Size() != input.Size || info.ModTime().UnixNano() != input.MtimeNs || known != nil && !os.SameFile(known, info) {
		s.logger.Warn("keeping changed bookheap file after import", "job_id", importJobID)
		return nil
	}
	if err := root.Remove(native(input.RelPath)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove imported bookheap file: %w", err)
	}
	// A scan between the book commit and the removal may have re-indexed the file.
	if _, err := sqlc.New(s.writer).BookheapAssignDeleteIdlePath(ctx, input.RelPath); err != nil {
		return fmt.Errorf("delete re-indexed bookheap row: %w", err)
	}
	return nil
}

// Recover reconciles queued/importing items whose job is gone or already finished.
// Items whose job is still pending or processing are left for the importer.
func (h assignHook) Recover(ctx context.Context) error {
	s := h.service
	rows, err := sqlc.New(s.writer).BookheapAssignBusy(ctx)
	if err != nil {
		return fmt.Errorf("list busy bookheap items: %w", err)
	}
	for _, row := range rows {
		params := sqlc.BookheapAssignResolveParams{ID: row.ID, UpdatedAt: s.now().UnixMilli()}
		switch {
		case !row.JobStatus.Valid:
			params.Status, params.Error = StatusFailed, text(lostJobMessage)
		case row.JobStatus.String == "pending" || row.JobStatus.String == "processing":
			continue
		case row.JobStatus.String == "failed":
			message := "import failed"
			if row.JobError.Valid && row.JobError.String != "" {
				message = s.safeError(errors.New(row.JobError.String))
			}
			params.Status, params.Error = StatusFailed, text(message)
		case row.JobStatus.String == "duplicate":
			params.Status, params.DuplicateOfBookID = StatusDuplicate, row.JobDuplicateOfBookID
		default:
			// The job imported the file but this row survived; the book now holds the content.
			params.Status, params.DuplicateOfBookID = StatusDuplicate, row.JobBookID
		}
		if _, err := sqlc.New(s.writer).BookheapAssignResolve(ctx, params); err != nil {
			return fmt.Errorf("reconcile bookheap item %d: %w", row.ID, err)
		}
	}
	return nil
}

// applyPublicationSnapshot replaces importer-derived bibliographic data with the
// public-only snapshot captured when a personal book was submitted for review.
// Ownership, visibility and provenance established by the importer and the
// assignment hook are never copied from the source book.
func applyPublicationSnapshot(ctx context.Context, tx *sql.Tx, itemID, bookID int64) error {
	var raw, itemSHA256 string
	err := tx.QueryRowContext(ctx, `
SELECT p.metadata_json, COALESCE(h.sha256, '')
FROM bookheap_publications p JOIN bookheap_items h ON h.id = p.item_id
WHERE p.item_id = ?`, itemID).Scan(&raw, &itemSHA256)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read publication snapshot: %w", err)
	}
	var snapshot publicationSnapshot
	if err := json.Unmarshal([]byte(raw), &snapshot); err != nil {
		return fmt.Errorf("decode publication snapshot: %w", err)
	}
	// The snapshot describes exactly the one blob staged for review. If the
	// heap item no longer holds that file, fail so the import rolls back to the
	// review queue instead of linking book_files to missing or replaced content.
	if len(snapshot.Files) != 1 || snapshot.Files[0].SHA256 != itemSHA256 {
		return fmt.Errorf("publication snapshot does not match the staged file")
	}
	now := time.Now().UnixMilli()
	seriesID, err := publicationSeriesID(ctx, tx, snapshot.Series, now)
	if err != nil {
		return err
	}
	var seriesIndex *float64
	var seriesTotal *int64
	if seriesID.Valid && snapshot.Series != nil {
		seriesIndex = snapshot.Series.Index
		seriesTotal = snapshot.Series.Total
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE books SET title = ?, sort_title = ?, subtitle = ?, original_title = ?, description = ?, language = ?,
    publisher = ?, published_date = ?, page_count = ?, cover_sha256 = ?, cover_source = ?,
    age_rating = ?, content_rating = ?, series_id = ?, series_index = ?, series_total = ?,
    updated_at = ? WHERE id = ?`,
		snapshot.Title, snapshot.SortTitle, nullableText(snapshot.Subtitle), nullableText(snapshot.OriginalTitle),
		nullableText(snapshot.Description),
		nullableText(snapshot.Language), nullableText(snapshot.Publisher), nullableText(snapshot.PublishedDate),
		nullableInt(snapshot.PageCount), nullableText(snapshot.CoverSHA256), nullableText(snapshot.CoverSource),
		nullableInt(snapshot.AgeRating), nullableText(snapshot.ContentRating), seriesID,
		nullableFloat(seriesIndex), nullableInt(seriesTotal), now, bookID); err != nil {
		return fmt.Errorf("update publication book metadata: %w", err)
	}
	for _, statement := range []string{
		`DELETE FROM book_authors WHERE book_id = ?`,
		`DELETE FROM book_tags WHERE book_id = ?`,
		`DELETE FROM book_identifiers WHERE book_id = ?`,
		`DELETE FROM book_terms WHERE book_id = ?`,
		`DELETE FROM book_ratings WHERE book_id = ?`,
		`DELETE FROM book_field_sources WHERE book_id = ?`,
	} {
		if _, err := tx.ExecContext(ctx, statement, bookID); err != nil {
			return fmt.Errorf("clear publication associations: %w", err)
		}
	}
	for _, author := range snapshot.Authors {
		authorID, err := publicationAuthorID(ctx, tx, author, now)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO book_authors (book_id, author_id, role, position) VALUES (?, ?, ?, ?)
ON CONFLICT (book_id, author_id, role) DO UPDATE SET position = excluded.position`,
			bookID, authorID, author.Role, author.Position); err != nil {
			return fmt.Errorf("link publication author: %w", err)
		}
	}
	for _, name := range snapshot.Tags {
		tagID, err := publicationTagID(ctx, tx, name, now)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO book_tags (book_id, tag_id) VALUES (?, ?)`, bookID, tagID); err != nil {
			return fmt.Errorf("link publication tag: %w", err)
		}
	}
	for _, identifier := range snapshot.Identifiers {
		if _, err := tx.ExecContext(ctx, `
INSERT OR IGNORE INTO book_identifiers (book_id, scheme, value) VALUES (?, ?, ?)`,
			bookID, identifier.Scheme, identifier.Value); err != nil {
			return fmt.Errorf("link publication identifier: %w", err)
		}
	}
	for _, term := range snapshot.Terms {
		if _, err := tx.ExecContext(ctx, `
INSERT OR IGNORE INTO book_terms (book_id, kind, name, position) VALUES (?, ?, ?, ?)`,
			bookID, term.Kind, term.Name, term.Position); err != nil {
			return fmt.Errorf("link publication term: %w", err)
		}
	}
	for _, rating := range snapshot.Ratings {
		if _, err := tx.ExecContext(ctx, `
INSERT OR IGNORE INTO book_ratings (book_id, provider, rating, rating_count) VALUES (?, ?, ?, ?)`,
			bookID, rating.Provider, nullableFloat(rating.Rating), nullableInt(rating.RatingCount)); err != nil {
			return fmt.Errorf("link publication rating: %w", err)
		}
	}
	// chosen_by is deliberately omitted so the new public book carries no
	// provenance from the submitting user's private record.
	for _, source := range snapshot.FieldSources {
		if _, err := tx.ExecContext(ctx, `
INSERT OR IGNORE INTO book_field_sources (book_id, field, source, source_ref, chosen_at) VALUES (?, ?, ?, ?, ?)`,
			bookID, source.Field, source.Source, nullableText(source.SourceRef), source.ChosenAt); err != nil {
			return fmt.Errorf("link publication field source: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE book_files SET is_default = 0 WHERE book_id = ?`, bookID); err != nil {
		return fmt.Errorf("clear publication default file: %w", err)
	}
	defaultUsed := false
	for _, file := range snapshot.Files {
		isDefault := file.IsDefault && !defaultUsed
		if isDefault {
			defaultUsed = true
		}
		if _, err := tx.ExecContext(ctx, `
INSERT OR IGNORE INTO book_files
    (book_id, sha256, format, size_bytes, original_filename, koreader_md5, created_at, is_default, blank_page_count)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			bookID, file.SHA256, file.Format, file.SizeBytes, file.OriginalFilename,
			nullableText(file.KoreaderMD5), now, boolFlag(isDefault), nullableInt(file.BlankPageCount)); err != nil {
			return fmt.Errorf("insert publication file: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
UPDATE book_files SET original_filename = ?, koreader_md5 = ?, is_default = ?, blank_page_count = ?
WHERE book_id = ? AND sha256 = ?`,
			file.OriginalFilename, nullableText(file.KoreaderMD5), boolFlag(isDefault),
			nullableInt(file.BlankPageCount), bookID, file.SHA256); err != nil {
			return fmt.Errorf("update publication file: %w", err)
		}
	}
	return search.IndexBook(ctx, tx, bookID)
}

func publicationSeriesID(ctx context.Context, tx *sql.Tx, series *publicationSeries, now int64) (sql.NullInt64, error) {
	if series == nil {
		return sql.NullInt64{}, nil
	}
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO series (name, created_at) VALUES (?, ?)`, series.Name, now); err != nil {
		return sql.NullInt64{}, fmt.Errorf("upsert publication series: %w", err)
	}
	var id int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM series WHERE name = ?`, series.Name).Scan(&id); err != nil {
		return sql.NullInt64{}, fmt.Errorf("find publication series: %w", err)
	}
	return nullID(id), nil
}

func publicationAuthorID(ctx context.Context, tx *sql.Tx, author publicationAuthor, now int64) (int64, error) {
	sortName := author.SortName
	if sortName == "" {
		sortName = author.Name
	}
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO authors (name, sort_name, created_at) VALUES (?, ?, ?)`,
		author.Name, sortName, now); err != nil {
		return 0, fmt.Errorf("upsert publication author: %w", err)
	}
	var id int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM authors WHERE name = ?`, author.Name).Scan(&id); err != nil {
		return 0, fmt.Errorf("find publication author: %w", err)
	}
	return id, nil
}

func publicationTagID(ctx context.Context, tx *sql.Tx, name string, now int64) (int64, error) {
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO tags (name, created_at) VALUES (?, ?)`, name, now); err != nil {
		return 0, fmt.Errorf("upsert publication tag: %w", err)
	}
	var id int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM tags WHERE name = ?`, name).Scan(&id); err != nil {
		return 0, fmt.Errorf("find publication tag: %w", err)
	}
	return id, nil
}

func nullableText(value *string) sql.NullString {
	if value == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: *value, Valid: true}
}

func nullableInt(value *int64) sql.NullInt64 {
	if value == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: *value, Valid: true}
}

func nullableFloat(value *float64) sql.NullFloat64 {
	if value == nil {
		return sql.NullFloat64{}
	}
	return sql.NullFloat64{Float64: *value, Valid: true}
}
