-- System shelf and manual collection browse queries. Every book query repeats
-- the catalog visibility predicate (library grant or admin, and not hidden for
-- the viewer). Collections are manual: membership is exactly shelf_books.

-- name: ShelfSystemGet :one
SELECT s.* FROM shelves s
WHERE s.owner_id = sqlc.arg(owner_id) AND s.system_key = sqlc.arg(system_key);

-- name: ShelfSystemEnsure :exec
INSERT OR IGNORE INTO shelves (kind, owner_id, name, description, created_by, created_at, updated_at, system_key)
VALUES ('private', sqlc.arg(owner_id), sqlc.arg(name), NULL, sqlc.arg(owner_id), sqlc.arg(now), sqlc.arg(now),
    sqlc.arg(system_key));

-- name: ShelfBrowseBooks :many
SELECT b.* FROM active_books b
CROSS JOIN (SELECT CAST(sqlc.arg(sort_mode) AS TEXT) AS sort_mode) browse
LEFT JOIN reading_progress rp ON rp.book_id = b.id AND rp.user_id = sqlc.arg(user_id)
WHERE (CAST(sqlc.arg(library_id) AS INTEGER) = 0 OR b.library_id = sqlc.arg(library_id))
AND (CAST(sqlc.arg(user_id) AS INTEGER) > 0 AND (b.visibility = 'public' OR b.owner_id = sqlc.arg(user_id) OR b.visibility = 'library'))
AND (CAST(sqlc.arg(include_hidden) AS INTEGER) = 1 OR NOT EXISTS (
    SELECT 1 FROM book_hidden h WHERE h.book_id = b.id AND h.user_id = sqlc.arg(user_id)
))
AND EXISTS (SELECT 1 FROM shelf_books sb
    WHERE sb.shelf_id = sqlc.arg(shelf_id) AND sb.book_id = b.id)
AND (CAST(sqlc.arg(reading_status) AS TEXT) = '' OR EXISTS (
    SELECT 1 FROM json_each(CASE WHEN CAST(sqlc.arg(reading_status) AS TEXT) = ''
        THEN '[]' ELSE CAST(sqlc.arg(reading_status) AS TEXT) END) rs
    WHERE rs.value = COALESCE((SELECT ub.status FROM user_books ub
        WHERE ub.user_id = sqlc.arg(user_id) AND ub.book_id = b.id), 'unread')
))
AND (CAST(sqlc.arg(series_id) AS INTEGER) = 0 OR b.series_id = sqlc.arg(series_id))
AND (CAST(sqlc.arg(author_id) AS INTEGER) = 0 OR EXISTS (
    SELECT 1 FROM book_authors ba WHERE ba.book_id = b.id AND ba.author_id = sqlc.arg(author_id)
))
AND (CAST(sqlc.arg(tag_id) AS INTEGER) = 0 OR EXISTS (
    SELECT 1 FROM book_tags bt WHERE bt.book_id = b.id AND bt.tag_id = sqlc.arg(tag_id)
))
AND (CAST(sqlc.arg(after_id) AS INTEGER) = 0
    OR (browse.sort_mode = 'title' AND (
        b.sort_title > CAST(sqlc.arg(after_title) AS TEXT)
        OR (b.sort_title = CAST(sqlc.arg(after_title) AS TEXT) AND b.id > sqlc.arg(after_id))))
    OR (browse.sort_mode = 'title_desc' AND (
        b.sort_title < CAST(sqlc.arg(after_title) AS TEXT)
        OR (b.sort_title = CAST(sqlc.arg(after_title) AS TEXT) AND b.id < sqlc.arg(after_id))))
    OR (browse.sort_mode = 'added' AND (
        b.created_at < CAST(sqlc.arg(after_created_at) AS INTEGER)
        OR (b.created_at = CAST(sqlc.arg(after_created_at) AS INTEGER) AND b.id < sqlc.arg(after_id))))
    OR (browse.sort_mode = 'read' AND (
        COALESCE(rp.updated_at, 0) < CAST(sqlc.arg(after_read_at) AS INTEGER)
        OR (COALESCE(rp.updated_at, 0) = CAST(sqlc.arg(after_read_at) AS INTEGER) AND b.id < sqlc.arg(after_id))))
    OR (browse.sort_mode = 'series' AND (
        (CAST(sqlc.arg(after_null) AS INTEGER) = 0 AND (
            b.series_index IS NULL
            OR b.series_index > CAST(sqlc.arg(after_index) AS REAL)
            OR (b.series_index = CAST(sqlc.arg(after_index) AS REAL) AND b.id > sqlc.arg(after_id))))
        OR (CAST(sqlc.arg(after_null) AS INTEGER) = 1
            AND b.series_index IS NULL AND b.id > sqlc.arg(after_id)))))
ORDER BY
    CASE WHEN browse.sort_mode = 'title' THEN b.sort_title END,
    CASE WHEN browse.sort_mode = 'title_desc' THEN b.sort_title END DESC,
    CASE WHEN browse.sort_mode = 'added' THEN b.created_at END DESC,
    CASE WHEN browse.sort_mode = 'read' THEN COALESCE(rp.updated_at, 0) END DESC,
    CASE WHEN browse.sort_mode = 'series' THEN b.series_index IS NULL END,
    CASE WHEN browse.sort_mode = 'series' THEN b.series_index END,
    CASE WHEN browse.sort_mode = 'added' THEN b.id END DESC,
    CASE WHEN browse.sort_mode IN ('title_desc', 'read') THEN b.id END DESC,
    b.id
LIMIT CAST(sqlc.arg(page_size) AS INTEGER);

-- name: ShelfUnshelvedBookCount :one
SELECT count(*) FROM active_books b
WHERE (CAST(sqlc.arg(library_id) AS INTEGER) = 0 OR b.library_id = sqlc.arg(library_id))
AND (CAST(sqlc.arg(user_id) AS INTEGER) > 0 AND (b.visibility = 'public' OR b.owner_id = sqlc.arg(user_id) OR b.visibility = 'library'))
AND (CAST(sqlc.arg(include_hidden) AS INTEGER) = 1 OR NOT EXISTS (
    SELECT 1 FROM book_hidden h WHERE h.book_id = b.id AND h.user_id = sqlc.arg(user_id)
))
AND NOT EXISTS (
    SELECT 1 FROM shelf_books sb JOIN shelves s ON s.id = sb.shelf_id
    WHERE sb.book_id = b.id AND s.kind = 'private' AND s.owner_id = sqlc.arg(user_id)
    AND s.system_key IS NULL
);

-- name: ShelfUnshelvedBooks :many
SELECT b.* FROM active_books b
CROSS JOIN (SELECT CAST(sqlc.arg(sort_mode) AS TEXT) AS sort_mode) browse
LEFT JOIN reading_progress rp ON rp.book_id = b.id AND rp.user_id = sqlc.arg(user_id)
WHERE (CAST(sqlc.arg(library_id) AS INTEGER) = 0 OR b.library_id = sqlc.arg(library_id))
AND (CAST(sqlc.arg(user_id) AS INTEGER) > 0 AND (b.visibility = 'public' OR b.owner_id = sqlc.arg(user_id) OR b.visibility = 'library'))
AND (CAST(sqlc.arg(include_hidden) AS INTEGER) = 1 OR NOT EXISTS (
    SELECT 1 FROM book_hidden h WHERE h.book_id = b.id AND h.user_id = sqlc.arg(user_id)
))
AND NOT EXISTS (
    SELECT 1 FROM shelf_books sb JOIN shelves s ON s.id = sb.shelf_id
    WHERE sb.book_id = b.id AND s.kind = 'private' AND s.owner_id = sqlc.arg(user_id)
    AND s.system_key IS NULL
)
AND (CAST(sqlc.arg(reading_status) AS TEXT) = '' OR EXISTS (
    SELECT 1 FROM json_each(CASE WHEN CAST(sqlc.arg(reading_status) AS TEXT) = ''
        THEN '[]' ELSE CAST(sqlc.arg(reading_status) AS TEXT) END) rs
    WHERE rs.value = COALESCE((SELECT ub.status FROM user_books ub
        WHERE ub.user_id = sqlc.arg(user_id) AND ub.book_id = b.id), 'unread')
))
AND (CAST(sqlc.arg(series_id) AS INTEGER) = 0 OR b.series_id = sqlc.arg(series_id))
AND (CAST(sqlc.arg(author_id) AS INTEGER) = 0 OR EXISTS (
    SELECT 1 FROM book_authors ba WHERE ba.book_id = b.id AND ba.author_id = sqlc.arg(author_id)
))
AND (CAST(sqlc.arg(tag_id) AS INTEGER) = 0 OR EXISTS (
    SELECT 1 FROM book_tags bt WHERE bt.book_id = b.id AND bt.tag_id = sqlc.arg(tag_id)
))
AND (CAST(sqlc.arg(after_id) AS INTEGER) = 0
    OR (browse.sort_mode = 'title' AND (
        b.sort_title > CAST(sqlc.arg(after_title) AS TEXT)
        OR (b.sort_title = CAST(sqlc.arg(after_title) AS TEXT) AND b.id > sqlc.arg(after_id))))
    OR (browse.sort_mode = 'title_desc' AND (
        b.sort_title < CAST(sqlc.arg(after_title) AS TEXT)
        OR (b.sort_title = CAST(sqlc.arg(after_title) AS TEXT) AND b.id < sqlc.arg(after_id))))
    OR (browse.sort_mode = 'added' AND (
        b.created_at < CAST(sqlc.arg(after_created_at) AS INTEGER)
        OR (b.created_at = CAST(sqlc.arg(after_created_at) AS INTEGER) AND b.id < sqlc.arg(after_id))))
    OR (browse.sort_mode = 'read' AND (
        COALESCE(rp.updated_at, 0) < CAST(sqlc.arg(after_read_at) AS INTEGER)
        OR (COALESCE(rp.updated_at, 0) = CAST(sqlc.arg(after_read_at) AS INTEGER) AND b.id < sqlc.arg(after_id))))
    OR (browse.sort_mode = 'series' AND (
        (CAST(sqlc.arg(after_null) AS INTEGER) = 0 AND (
            b.series_index IS NULL
            OR b.series_index > CAST(sqlc.arg(after_index) AS REAL)
            OR (b.series_index = CAST(sqlc.arg(after_index) AS REAL) AND b.id > sqlc.arg(after_id))))
        OR (CAST(sqlc.arg(after_null) AS INTEGER) = 1
            AND b.series_index IS NULL AND b.id > sqlc.arg(after_id)))))
ORDER BY
    CASE WHEN browse.sort_mode = 'title' THEN b.sort_title END,
    CASE WHEN browse.sort_mode = 'title_desc' THEN b.sort_title END DESC,
    CASE WHEN browse.sort_mode = 'added' THEN b.created_at END DESC,
    CASE WHEN browse.sort_mode = 'read' THEN COALESCE(rp.updated_at, 0) END DESC,
    CASE WHEN browse.sort_mode = 'series' THEN b.series_index IS NULL END,
    CASE WHEN browse.sort_mode = 'series' THEN b.series_index END,
    CASE WHEN browse.sort_mode = 'added' THEN b.id END DESC,
    CASE WHEN browse.sort_mode IN ('title_desc', 'read') THEN b.id END DESC,
    b.id
LIMIT CAST(sqlc.arg(page_size) AS INTEGER);
