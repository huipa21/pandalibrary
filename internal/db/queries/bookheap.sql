-- name: BookheapInsert :one
INSERT INTO bookheap_items (rel_path, file_name, size_bytes, mtime_ns, sha256, format, title, authors,
    language, series, series_index, cover_sha256, source, status, error, duplicate_of_book_id,
    duplicate_of_item_id, added_by, created_at, updated_at, visibility, approval_state)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (rel_path) DO NOTHING
RETURNING *;

-- name: BookheapGet :one
SELECT * FROM bookheap_items
WHERE id = sqlc.arg(id)
  AND visibility = sqlc.arg(visibility)
  AND (added_by = sqlc.arg(uploader_id)
    OR (CAST(sqlc.arg(include_legacy) AS INTEGER) = 1 AND added_by IS NULL));

-- name: BookheapByPath :one
SELECT * FROM bookheap_items WHERE rel_path = ?;

-- name: BookheapScanEntries :many
SELECT id, rel_path, size_bytes, mtime_ns, status FROM bookheap_items
WHERE id > sqlc.arg(after_id) AND visibility = 'library' AND rel_path NOT GLOB 'private/*'
ORDER BY id LIMIT sqlc.arg(page_limit);

-- name: BookheapUpdateScanned :execrows
UPDATE bookheap_items SET file_name = sqlc.arg(file_name), size_bytes = sqlc.arg(size_bytes),
    mtime_ns = sqlc.arg(mtime_ns), sha256 = sqlc.arg(sha256), format = sqlc.arg(format), title = sqlc.arg(title),
    authors = sqlc.arg(authors), language = sqlc.arg(language), series = sqlc.arg(series),
    series_index = sqlc.arg(series_index), cover_sha256 = sqlc.arg(cover_sha256), status = sqlc.arg(status),
    error = sqlc.arg(error), duplicate_of_book_id = sqlc.arg(duplicate_of_book_id),
    duplicate_of_item_id = sqlc.arg(duplicate_of_item_id),
    decision_state = CASE WHEN bookheap_items.sha256 IS NOT sqlc.arg(sha256) THEN 'none'
        ELSE bookheap_items.decision_state END,
    proposed_book_ids = CASE WHEN bookheap_items.sha256 IS NOT sqlc.arg(sha256) THEN '[]'
        ELSE bookheap_items.proposed_book_ids END,
    updated_at = sqlc.arg(updated_at)
WHERE id = sqlc.arg(id) AND status NOT IN ('queued', 'importing');

-- name: BookheapDeleteIdle :execrows
DELETE FROM bookheap_items
WHERE id = sqlc.arg(id) AND visibility = sqlc.arg(visibility)
  AND status NOT IN ('queued', 'importing');

-- name: BookheapDuplicateItem :one
SELECT id FROM bookheap_items
WHERE sha256 = sqlc.arg(sha256) AND id < sqlc.arg(before_id)
  AND visibility = sqlc.arg(visibility)
  AND (added_by = sqlc.arg(uploader_id)
    OR (CAST(sqlc.arg(include_legacy) AS INTEGER) = 1 AND added_by IS NULL))
  AND status NOT IN ('queued', 'importing')
  AND approval_state <> 'rejected'
ORDER BY id LIMIT 1;

-- name: BookheapList :many
SELECT * FROM bookheap_items
WHERE visibility = sqlc.arg(visibility)
  AND (added_by = sqlc.arg(uploader_id)
    OR (CAST(sqlc.arg(include_legacy) AS INTEGER) = 1 AND added_by IS NULL))
  AND (CAST(sqlc.arg(status) AS TEXT) = '' OR status = sqlc.arg(status))
  AND (CAST(sqlc.arg(query) AS TEXT) = ''
    OR instr(lower(title), lower(sqlc.arg(query))) > 0
    OR instr(lower(file_name), lower(sqlc.arg(query))) > 0
    OR EXISTS (SELECT 1 FROM json_each(bookheap_items.authors) a
        WHERE instr(lower(a.value), lower(sqlc.arg(query))) > 0))
  AND (CAST(sqlc.arg(cursor_id) AS INTEGER) = 0
    OR created_at < sqlc.arg(cursor_created)
    OR (created_at = sqlc.arg(cursor_created) AND id < sqlc.arg(cursor_id)))
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(page_limit);

-- name: BookheapCount :one
SELECT count(*) FROM bookheap_items
WHERE visibility = sqlc.arg(visibility)
  AND (added_by = sqlc.arg(uploader_id)
    OR (CAST(sqlc.arg(include_legacy) AS INTEGER) = 1 AND added_by IS NULL))
  AND (CAST(sqlc.arg(status) AS TEXT) = '' OR status = sqlc.arg(status))
  AND (CAST(sqlc.arg(query) AS TEXT) = ''
    OR instr(lower(title), lower(sqlc.arg(query))) > 0
    OR instr(lower(file_name), lower(sqlc.arg(query))) > 0
    OR EXISTS (SELECT 1 FROM json_each(bookheap_items.authors) a
        WHERE instr(lower(a.value), lower(sqlc.arg(query))) > 0));

-- name: BookheapSubmissionGet :one
SELECT * FROM bookheap_items WHERE id = sqlc.arg(id);

-- name: BookheapSubmissionList :many
SELECT * FROM bookheap_items
WHERE approval_state = sqlc.arg(approval_state)
  AND (CAST(sqlc.arg(query) AS TEXT) = ''
    OR instr(lower(title), lower(sqlc.arg(query))) > 0
    OR instr(lower(file_name), lower(sqlc.arg(query))) > 0)
  AND (CAST(sqlc.arg(cursor_id) AS INTEGER) = 0 OR id < sqlc.arg(cursor_id))
ORDER BY id DESC
LIMIT sqlc.arg(page_limit);

-- name: BookheapSubmissionMarkApproving :execrows
UPDATE bookheap_items
SET approval_state = 'approving', approved_by = ?, approved_at = ?, updated_at = ?
WHERE id = ? AND approval_state = 'pending_review';

-- name: BookheapSetDecision :exec
UPDATE bookheap_items SET decision_state = 'pending', proposed_book_ids = sqlc.arg(proposed_book_ids),
    target_library_id = sqlc.arg(target_library_id), updated_at = sqlc.arg(updated_at)
WHERE id = sqlc.arg(id);

-- name: BookheapSubmissionQueue :execrows
UPDATE bookheap_items
SET status = 'queued', target_library_id = ?, target_shelf_ids = '[]', import_job_id = ?, error = NULL, updated_at = ?
WHERE id = ? AND approval_state = 'approving' AND status IN ('ready', 'failed', 'duplicate')
  AND decision_state = 'none';

-- name: BookheapSubmissionReject :execrows
UPDATE bookheap_items
SET approval_state = 'rejected', rejected_reason = ?, approved_by = ?, approved_at = ?, updated_at = ?
WHERE id = ? AND approval_state = 'pending_review';

-- name: BookheapSubmissionReset :execrows
UPDATE bookheap_items
SET approval_state = 'pending_review'
WHERE import_job_id = ? AND approval_state = 'approving';

-- name: BookheapSubmissionReopen :execrows
UPDATE bookheap_items
SET approval_state = 'pending_review', approved_by = NULL, approved_at = NULL, updated_at = ?
WHERE id = ? AND approval_state = 'approving';

-- name: BookheapPendingCount :one
SELECT count(*) FROM bookheap_items
WHERE approval_state = 'pending_review' AND added_by = sqlc.arg(user_id);

-- name: BookheapSubmissionDelete :execrows
DELETE FROM bookheap_items
WHERE id = sqlc.arg(id) AND approval_state <> 'approving' AND status NOT IN ('queued', 'importing');
