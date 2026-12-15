-- Cloud backup queue, tier sweep, and cloud backup settings.

-- name: CloudEnqueueObject :exec
INSERT INTO cloud_objects (target, rel_path, kind, sha256, size_bytes, status, updated_at)
VALUES (?, ?, ?, ?, ?, 'pending', ?)
ON CONFLICT (target, rel_path) DO NOTHING;

-- name: CloudNextPending :one
SELECT target, rel_path, kind, sha256, size_bytes, attempts
FROM cloud_objects
WHERE target = ? AND status = 'pending'
ORDER BY updated_at, rel_path
LIMIT 1;

-- name: CloudMarkUploading :execrows
UPDATE cloud_objects
SET status = 'uploading', attempts = attempts + 1, updated_at = ?
WHERE target = ? AND rel_path = ? AND status = 'pending';

-- name: CloudMarkDone :exec
UPDATE cloud_objects
SET status = 'done', error = NULL, updated_at = ?, uploaded_at = ?
WHERE target = ? AND rel_path = ?;

-- name: CloudMarkFailed :exec
UPDATE cloud_objects
SET status = 'failed', error = ?, updated_at = ?
WHERE target = ? AND rel_path = ?;

-- name: CloudMarkUnsupported :exec
UPDATE cloud_objects
SET status = 'unsupported', error = ?, updated_at = ?
WHERE target = ? AND rel_path = ?;

-- name: CloudReschedule :exec
UPDATE cloud_objects
SET status = 'pending', error = ?, updated_at = ?
WHERE target = ? AND rel_path = ?;

-- name: CloudResetUploading :exec
UPDATE cloud_objects SET status = 'pending' WHERE status = 'uploading';

-- name: CloudRetryFailed :exec
UPDATE cloud_objects
SET status = 'pending', attempts = 0, error = NULL, updated_at = ?
WHERE target = ? AND status = 'failed';

-- name: CloudCounts :many
SELECT target, status, count(*) AS objects,
    CAST(coalesce(sum(size_bytes), 0) AS INTEGER) AS bytes
FROM cloud_objects
GROUP BY target, status
ORDER BY target, status;

-- name: CloudExistingPaths :many
SELECT rel_path FROM cloud_objects WHERE target = ?;

-- name: CloudDeleteObject :exec
DELETE FROM cloud_objects WHERE target = ? AND rel_path = ?;

-- name: CloudObjectStatus :one
SELECT status FROM cloud_objects WHERE target = ? AND rel_path = ?;

-- name: CloudDoneObjects :many
SELECT rel_path, kind, sha256, size_bytes
FROM cloud_objects
WHERE target = ? AND status = 'done'
ORDER BY rel_path;

-- name: CloudDbSnapshots :many
SELECT rel_path, uploaded_at
FROM cloud_objects
WHERE target = ? AND kind = 'db' AND status = 'done'
ORDER BY rel_path DESC;

-- name: CloudTouchBookFile :exec
UPDATE book_files SET last_access_at = ?
WHERE id = ? AND (last_access_at IS NULL OR last_access_at < ?);

-- name: CloudEvictionCandidates :many
SELECT f.id, f.sha256, f.format, f.size_bytes
FROM book_files f
JOIN books b ON b.id = f.book_id
WHERE f.blob_purged_at IS NULL AND f.deleted_at IS NULL AND b.purged_at IS NULL
  AND coalesce(f.last_access_at, f.created_at) < sqlc.arg(cutoff)
ORDER BY coalesce(f.last_access_at, f.created_at)
LIMIT sqlc.arg(page_limit);

-- name: CloudBackupSettings :one
SELECT value FROM server_settings WHERE key = 'cloud.backup.v1';

-- name: CloudSaveBackupSettings :exec
INSERT INTO server_settings (key, value, updated_at)
VALUES ('cloud.backup.v1', sqlc.arg(value), sqlc.arg(updated_at))
ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at;
