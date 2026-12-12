-- Storage reporting and private-shelf quota queries.

-- name: StorageLimitsSetting :one
SELECT value FROM server_settings WHERE key = 'storage.private_limits.v1';

-- name: StorageReplaceLimits :exec
INSERT INTO server_settings (key, value, updated_at)
VALUES ('storage.private_limits.v1', sqlc.arg(value), sqlc.arg(updated_at))
ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at;

-- name: StorageUserRole :one
SELECT role FROM users WHERE id = sqlc.arg(user_id);

-- name: StoragePersonalUsage :one
SELECT
    (SELECT count(*) FROM books b JOIN libraries l ON l.id = b.library_id
        WHERE l.kind = 'personal' AND l.personal_owner_id = CAST(sqlc.arg(user_id) AS INTEGER)
          AND b.purged_at IS NULL) AS books,
    (SELECT count(*) FROM books b JOIN libraries l ON l.id = b.library_id
        WHERE l.kind = 'personal' AND l.personal_owner_id = CAST(sqlc.arg(user_id) AS INTEGER)
          AND b.deleted_at IS NOT NULL AND b.purged_at IS NULL) AS trashed_books,
    (SELECT count(*) FROM book_files f JOIN books b ON b.id = f.book_id
        JOIN libraries l ON l.id = b.library_id
        WHERE l.kind = 'personal' AND l.personal_owner_id = CAST(sqlc.arg(user_id) AS INTEGER)
          AND f.blob_purged_at IS NULL) AS files,
    (SELECT count(*) FROM book_files f JOIN books b ON b.id = f.book_id
        JOIN libraries l ON l.id = b.library_id
        WHERE l.kind = 'personal' AND l.personal_owner_id = CAST(sqlc.arg(user_id) AS INTEGER)
          AND (f.deleted_at IS NOT NULL OR b.deleted_at IS NOT NULL)
          AND f.blob_purged_at IS NULL AND b.purged_at IS NULL) AS trashed_files,
    (SELECT CAST(coalesce(sum(f.size_bytes), 0) AS INTEGER) FROM book_files f JOIN books b ON b.id = f.book_id
        JOIN libraries l ON l.id = b.library_id
        WHERE l.kind = 'personal' AND l.personal_owner_id = CAST(sqlc.arg(user_id) AS INTEGER)
          AND f.blob_purged_at IS NULL) AS bytes,
    (SELECT CAST(coalesce(sum(f.size_bytes), 0) AS INTEGER) FROM book_files f JOIN books b ON b.id = f.book_id
        JOIN libraries l ON l.id = b.library_id
        WHERE l.kind = 'personal' AND l.personal_owner_id = CAST(sqlc.arg(user_id) AS INTEGER)
          AND (f.deleted_at IS NOT NULL OR b.deleted_at IS NOT NULL)
          AND f.blob_purged_at IS NULL AND b.purged_at IS NULL) AS trashed_bytes,
    (SELECT count(*) FROM bookheap_items
        WHERE visibility = 'private' AND added_by = CAST(sqlc.arg(user_id) AS INTEGER)) AS staging_files,
    (SELECT CAST(coalesce(sum(size_bytes), 0) AS INTEGER) FROM bookheap_items
        WHERE visibility = 'private' AND added_by = CAST(sqlc.arg(user_id) AS INTEGER)) AS staging_bytes;

-- name: StorageLibraryUsage :many
SELECT l.id, l.name, l.kind, l.personal_owner_id, u.username AS owner_username,
    (SELECT count(*) FROM books b WHERE b.library_id = l.id AND b.purged_at IS NULL) AS books,
    (SELECT count(*) FROM books b WHERE b.library_id = l.id AND b.deleted_at IS NOT NULL
        AND b.purged_at IS NULL) AS trashed_books,
    (SELECT count(*) FROM book_files f JOIN books b ON b.id = f.book_id WHERE b.library_id = l.id
        AND f.blob_purged_at IS NULL) AS files,
    (SELECT count(*) FROM book_files f JOIN books b ON b.id = f.book_id
        WHERE b.library_id = l.id AND (f.deleted_at IS NOT NULL OR b.deleted_at IS NOT NULL)
          AND f.blob_purged_at IS NULL AND b.purged_at IS NULL) AS trashed_files,
    (SELECT CAST(coalesce(sum(f.size_bytes), 0) AS INTEGER) FROM book_files f JOIN books b ON b.id = f.book_id
        WHERE b.library_id = l.id AND f.blob_purged_at IS NULL) AS bytes,
    (SELECT CAST(coalesce(sum(f.size_bytes), 0) AS INTEGER) FROM book_files f JOIN books b ON b.id = f.book_id
        WHERE b.library_id = l.id AND (f.deleted_at IS NOT NULL OR b.deleted_at IS NOT NULL)
          AND f.blob_purged_at IS NULL AND b.purged_at IS NULL) AS trashed_bytes
FROM libraries l
LEFT JOIN users u ON u.id = l.personal_owner_id
WHERE l.deleted_at IS NULL
ORDER BY l.kind, l.name COLLATE NOCASE;

-- name: StorageLibraryFormats :many
SELECT b.library_id, f.format, count(*) AS files, CAST(coalesce(sum(f.size_bytes), 0) AS INTEGER) AS bytes
FROM book_files f
JOIN books b ON b.id = f.book_id
JOIN libraries l ON l.id = b.library_id
WHERE l.deleted_at IS NULL
AND f.blob_purged_at IS NULL
GROUP BY b.library_id, f.format
ORDER BY b.library_id, f.format;

-- name: StorageTotals :one
SELECT
    (SELECT count(*) FROM libraries WHERE deleted_at IS NULL) AS libraries,
    (SELECT count(*) FROM books b JOIN libraries l ON l.id = b.library_id
        WHERE l.deleted_at IS NULL AND b.purged_at IS NULL) AS books,
    (SELECT count(*) FROM book_files f JOIN books b ON b.id = f.book_id
        JOIN libraries l ON l.id = b.library_id WHERE l.deleted_at IS NULL
          AND f.blob_purged_at IS NULL) AS files,
    (SELECT CAST(coalesce(sum(f.size_bytes), 0) AS INTEGER) FROM book_files f JOIN books b ON b.id = f.book_id
        JOIN libraries l ON l.id = b.library_id WHERE l.deleted_at IS NULL
          AND f.blob_purged_at IS NULL) AS bytes,
    (SELECT CAST(coalesce(sum(d.size_bytes), 0) AS INTEGER) FROM
        (SELECT max(f.size_bytes) AS size_bytes FROM book_files f
            WHERE f.blob_purged_at IS NULL GROUP BY f.sha256, f.format) d) AS physical_bytes,
    (SELECT count(*) FROM books b JOIN libraries l ON l.id = b.library_id
        WHERE (l.deleted_at IS NOT NULL OR b.deleted_at IS NOT NULL)
          AND b.purged_at IS NULL) AS trashed_books,
    (SELECT count(*) FROM book_files f JOIN books b ON b.id = f.book_id
        JOIN libraries l ON l.id = b.library_id
        WHERE (l.deleted_at IS NOT NULL OR b.deleted_at IS NOT NULL OR f.deleted_at IS NOT NULL)
          AND f.blob_purged_at IS NULL AND b.purged_at IS NULL) AS trashed_files,
    (SELECT CAST(coalesce(sum(f.size_bytes), 0) AS INTEGER) FROM book_files f JOIN books b ON b.id = f.book_id
        JOIN libraries l ON l.id = b.library_id
        WHERE (l.deleted_at IS NOT NULL OR b.deleted_at IS NOT NULL OR f.deleted_at IS NOT NULL)
          AND f.blob_purged_at IS NULL AND b.purged_at IS NULL) AS trashed_bytes,
    (SELECT count(*) FROM bookheap_items WHERE visibility = 'private') AS staging_files,
    (SELECT CAST(coalesce(sum(size_bytes), 0) AS INTEGER) FROM bookheap_items WHERE visibility = 'private') AS staging_bytes;

-- name: StorageHeapUsage :one
SELECT
    (SELECT count(*) FROM bookheap_items WHERE visibility = 'library') AS public_items,
    (SELECT CAST(coalesce(sum(size_bytes), 0) AS INTEGER) FROM bookheap_items WHERE visibility = 'library') AS public_bytes,
    (SELECT count(*) FROM bookheap_items WHERE visibility = 'private') AS private_items,
    (SELECT CAST(coalesce(sum(size_bytes), 0) AS INTEGER) FROM bookheap_items WHERE visibility = 'private') AS private_bytes;

-- name: StoragePrivateHeap :many
SELECT h.added_by AS user_id, coalesce(u.username, '') AS username,
    count(*) AS items, CAST(coalesce(sum(h.size_bytes), 0) AS INTEGER) AS bytes
FROM bookheap_items h
LEFT JOIN users u ON u.id = h.added_by
WHERE h.visibility = 'private' AND h.added_by IS NOT NULL
GROUP BY h.added_by
ORDER BY bytes DESC;
