-- name: CatalogListLibraries :many
SELECT l.*, (
    SELECT count(*) FROM active_books b
    WHERE b.library_id = l.id
    AND (CAST(sqlc.arg(user_id) AS INTEGER) > 0 AND (b.visibility = 'public' OR b.owner_id = sqlc.arg(user_id)
        OR b.visibility = 'library'))
    AND (CAST(sqlc.arg(include_hidden) AS INTEGER) = 1 OR NOT EXISTS (SELECT 1 FROM book_hidden h WHERE h.book_id = b.id AND h.user_id = sqlc.arg(user_id)))
) AS visible_book_count FROM libraries l
WHERE l.deleted_at IS NULL
AND (l.kind = 'public' OR l.personal_owner_id = CAST(sqlc.arg(user_id) AS INTEGER))
AND (CAST(sqlc.arg(after_id) AS INTEGER) = 0
    OR l.name COLLATE NOCASE > CAST(sqlc.arg(after_name) AS TEXT) COLLATE NOCASE
    OR (l.name COLLATE NOCASE = CAST(sqlc.arg(after_name) AS TEXT) COLLATE NOCASE
        AND l.id > sqlc.arg(after_id)))
ORDER BY l.name COLLATE NOCASE, l.id
LIMIT CAST(sqlc.arg(page_size) AS INTEGER);

-- name: CatalogGetLibrary :one
SELECT l.* FROM libraries l
WHERE l.id = sqlc.arg(library_id) AND l.deleted_at IS NULL
AND (l.kind = 'public' OR l.personal_owner_id = CAST(sqlc.arg(user_id) AS INTEGER));

-- name: CatalogUpdateLibrary :one
UPDATE libraries SET name = ?, slug = ?, icon = ?, updated_at = ? WHERE id = ?
RETURNING *;

-- name: CatalogPurgeLibrary :execrows
DELETE FROM libraries WHERE id = ? AND deleted_at IS NOT NULL AND kind = 'public';

-- name: CatalogLibraryNameTaken :one
SELECT count(*) FROM libraries
WHERE name = sqlc.arg(name) COLLATE NOCASE AND id != sqlc.arg(exclude_id);

-- name: CatalogLibrarySlugTaken :one
SELECT count(*) FROM libraries
WHERE slug = sqlc.arg(slug) AND id != sqlc.arg(exclude_id);

-- name: CatalogLibraryBookCount :one
SELECT count(*) FROM books WHERE library_id = ?;

-- name: CatalogLibraryCount :one
SELECT count(*) FROM libraries WHERE deleted_at IS NULL AND kind = 'public';

-- name: CatalogMoveLibraryBooks :exec
UPDATE books SET library_id = sqlc.arg(destination_id), updated_at = sqlc.arg(updated_at)
WHERE library_id = sqlc.arg(source_id);

-- name: CatalogMoveLibraryImports :exec
UPDATE import_jobs SET library_id = sqlc.arg(destination_id)
WHERE library_id = sqlc.arg(source_id);

-- name: CatalogMoveLibraryHeapTargets :exec
UPDATE bookheap_items SET target_library_id = sqlc.arg(destination_id)
WHERE target_library_id = sqlc.arg(source_id);

-- name: CatalogReplaceDefaultLibrary :exec
UPDATE server_settings SET value = sqlc.arg(value), updated_at = sqlc.arg(updated_at)
WHERE key = 'default_library_id';

-- name: CatalogLibraryVisibleBookCount :one
SELECT count(*) FROM active_books b
WHERE b.library_id = sqlc.arg(library_id)
AND (CAST(sqlc.arg(user_id) AS INTEGER) > 0 AND (b.visibility = 'public' OR b.owner_id = sqlc.arg(user_id)
    OR b.visibility = 'library'))
AND (CAST(sqlc.arg(include_hidden) AS INTEGER) = 1 OR NOT EXISTS (SELECT 1 FROM book_hidden h WHERE h.book_id = b.id AND h.user_id = sqlc.arg(user_id)));

-- name: CatalogDefaultLibrarySetting :one
SELECT value FROM server_settings
WHERE key = 'default_library_id'
AND CAST(value AS INTEGER) IN (SELECT id FROM libraries WHERE deleted_at IS NULL);

-- name: CatalogBookExists :one
SELECT count(*) FROM active_books WHERE id = ?;

-- name: CatalogLibraryIdentity :one
SELECT kind, personal_owner_id FROM libraries
WHERE id = sqlc.arg(library_id) AND deleted_at IS NULL;

-- name: CatalogPersonalLibraryID :one
SELECT id FROM libraries WHERE personal_owner_id = CAST(sqlc.arg(user_id) AS INTEGER);

-- name: CatalogCreatePersonalLibrary :one
INSERT INTO libraries (name, slug, kind, personal_owner_id, icon, created_at, updated_at)
VALUES (?, ?, 'personal', ?, '', ?, ?)
RETURNING id;

-- name: CatalogListHiddenBooks :many
SELECT h.book_id, h.created_at AS hidden_at
FROM book_hidden h
JOIN active_books b ON b.id = h.book_id
JOIN libraries l ON l.id = b.library_id
    AND l.kind = 'personal' AND l.personal_owner_id = CAST(sqlc.arg(user_id) AS INTEGER)
WHERE h.user_id = sqlc.arg(user_id)
AND (CAST(sqlc.arg(user_id) AS INTEGER) > 0 AND (b.visibility = 'public' OR b.owner_id = sqlc.arg(user_id)
    OR b.visibility = 'library'))
AND h.book_id > sqlc.arg(after_id)
ORDER BY h.book_id
LIMIT CAST(sqlc.arg(page_size) AS INTEGER);

-- name: CatalogVisibleBookForHidden :one
SELECT b.* FROM active_books b
WHERE b.id = sqlc.arg(book_id)
AND (CAST(sqlc.arg(user_id) AS INTEGER) > 0 AND (b.visibility = 'public' OR b.owner_id = sqlc.arg(user_id) OR b.visibility = 'library'));

-- name: CatalogBookRowExists :one
SELECT count(*) FROM books WHERE id = sqlc.arg(book_id);

-- name: CatalogHideBook :exec
INSERT INTO book_hidden (user_id, book_id, hidden_by, created_at)
VALUES (?, ?, ?, ?)
ON CONFLICT (user_id, book_id) DO NOTHING;

-- name: CatalogUnhideBook :exec
DELETE FROM book_hidden WHERE user_id = ? AND book_id = ?;

-- name: CatalogBookHiddenByViewer :one
SELECT EXISTS (
    SELECT 1 FROM book_hidden
    WHERE book_id = sqlc.arg(book_id) AND user_id = sqlc.arg(user_id)
);

-- name: CatalogReadingProgressTimes :many
SELECT book_id, updated_at FROM reading_progress
WHERE user_id = sqlc.arg(user_id)
AND book_id IN (SELECT value FROM json_each(CAST(sqlc.arg(book_ids) AS TEXT)));

-- name: CatalogGetBook :one
SELECT b.* FROM active_books b
WHERE b.id = sqlc.arg(book_id)
AND (CAST(sqlc.arg(user_id) AS INTEGER) > 0 AND (b.visibility = 'public' OR b.owner_id = sqlc.arg(user_id) OR b.visibility = 'library'))
AND NOT EXISTS (
    SELECT 1 FROM book_hidden h WHERE h.book_id = b.id AND h.user_id = sqlc.arg(user_id)
);

-- name: CatalogGetBookIncludingHidden :one
SELECT b.* FROM active_books b
WHERE b.id = sqlc.arg(book_id)
AND (CAST(sqlc.arg(user_id) AS INTEGER) > 0 AND (b.visibility = 'public' OR b.owner_id = sqlc.arg(user_id) OR b.visibility = 'library'));

-- name: CatalogGetBookUnavailable :one
SELECT b.* FROM books b
WHERE b.id = sqlc.arg(book_id)
AND b.deleted_at IS NULL
AND b.library_id NOT IN (SELECT id FROM libraries WHERE deleted_at IS NOT NULL)
AND (b.archived_at IS NOT NULL OR b.purged_at IS NOT NULL)
AND (CAST(sqlc.arg(user_id) AS INTEGER) > 0 AND (b.visibility = 'public' OR b.owner_id = sqlc.arg(user_id) OR b.visibility = 'library'))
AND (CAST(sqlc.arg(include_hidden) AS INTEGER) = 1 OR NOT EXISTS (
    SELECT 1 FROM book_hidden h WHERE h.book_id = b.id AND h.user_id = sqlc.arg(user_id)
));

-- name: CatalogListBooksByTitle :many
SELECT b.* FROM active_books b
WHERE (CAST(sqlc.arg(user_id) AS INTEGER) > 0 AND (b.visibility = 'public' OR b.owner_id = sqlc.arg(user_id) OR b.visibility = 'library'))
AND (CAST(sqlc.arg(include_hidden) AS INTEGER) = 1 OR NOT EXISTS (
    SELECT 1 FROM book_hidden h WHERE h.book_id = b.id AND h.user_id = sqlc.arg(user_id)
))
AND (CAST(sqlc.arg(library_id) AS INTEGER) = 0 OR b.library_id = sqlc.arg(library_id))
AND (CAST(sqlc.arg(series_id) AS INTEGER) = 0 OR b.series_id = sqlc.arg(series_id))
AND (CAST(sqlc.arg(author_id) AS INTEGER) = 0 OR EXISTS (
    SELECT 1 FROM book_authors ba WHERE ba.book_id = b.id AND ba.author_id = sqlc.arg(author_id)
))
AND (CAST(sqlc.arg(tag_id) AS INTEGER) = 0 OR EXISTS (
    SELECT 1 FROM book_tags bt WHERE bt.book_id = b.id AND bt.tag_id = sqlc.arg(tag_id)
))
AND (CAST(sqlc.arg(reading_status) AS TEXT) = '' OR EXISTS (
    SELECT 1 FROM json_each(CASE WHEN CAST(sqlc.arg(reading_status) AS TEXT) = ''
        THEN '[]' ELSE CAST(sqlc.arg(reading_status) AS TEXT) END) rs
    WHERE rs.value = COALESCE((SELECT ub.status FROM user_books ub
        WHERE ub.user_id = sqlc.arg(user_id) AND ub.book_id = b.id), 'unread')
))
AND (CAST(sqlc.arg(after_id) AS INTEGER) = 0
    OR b.sort_title > CAST(sqlc.arg(after_title) AS TEXT)
    OR (b.sort_title = CAST(sqlc.arg(after_title) AS TEXT) AND b.id > sqlc.arg(after_id)))
ORDER BY b.sort_title, b.id
LIMIT CAST(sqlc.arg(page_size) AS INTEGER);

-- name: CatalogListBooksByTitleDesc :many
SELECT b.* FROM active_books b
WHERE (CAST(sqlc.arg(user_id) AS INTEGER) > 0 AND (b.visibility = 'public' OR b.owner_id = sqlc.arg(user_id) OR b.visibility = 'library'))
AND (CAST(sqlc.arg(include_hidden) AS INTEGER) = 1 OR NOT EXISTS (
    SELECT 1 FROM book_hidden h WHERE h.book_id = b.id AND h.user_id = sqlc.arg(user_id)
))
AND (CAST(sqlc.arg(library_id) AS INTEGER) = 0 OR b.library_id = sqlc.arg(library_id))
AND (CAST(sqlc.arg(series_id) AS INTEGER) = 0 OR b.series_id = sqlc.arg(series_id))
AND (CAST(sqlc.arg(author_id) AS INTEGER) = 0 OR EXISTS (
    SELECT 1 FROM book_authors ba WHERE ba.book_id = b.id AND ba.author_id = sqlc.arg(author_id)
))
AND (CAST(sqlc.arg(tag_id) AS INTEGER) = 0 OR EXISTS (
    SELECT 1 FROM book_tags bt WHERE bt.book_id = b.id AND bt.tag_id = sqlc.arg(tag_id)
))
AND (CAST(sqlc.arg(reading_status) AS TEXT) = '' OR EXISTS (
    SELECT 1 FROM json_each(CASE WHEN CAST(sqlc.arg(reading_status) AS TEXT) = ''
        THEN '[]' ELSE CAST(sqlc.arg(reading_status) AS TEXT) END) rs
    WHERE rs.value = COALESCE((SELECT ub.status FROM user_books ub
        WHERE ub.user_id = sqlc.arg(user_id) AND ub.book_id = b.id), 'unread')
))
AND (CAST(sqlc.arg(after_id) AS INTEGER) = 0
    OR b.sort_title < CAST(sqlc.arg(after_title) AS TEXT)
    OR (b.sort_title = CAST(sqlc.arg(after_title) AS TEXT) AND b.id < sqlc.arg(after_id)))
ORDER BY b.sort_title DESC, b.id DESC
LIMIT CAST(sqlc.arg(page_size) AS INTEGER);

-- name: CatalogListBooksByAdded :many
SELECT b.* FROM active_books b
WHERE (CAST(sqlc.arg(user_id) AS INTEGER) > 0 AND (b.visibility = 'public' OR b.owner_id = sqlc.arg(user_id) OR b.visibility = 'library'))
AND (CAST(sqlc.arg(include_hidden) AS INTEGER) = 1 OR NOT EXISTS (
    SELECT 1 FROM book_hidden h WHERE h.book_id = b.id AND h.user_id = sqlc.arg(user_id)
))
AND (CAST(sqlc.arg(library_id) AS INTEGER) = 0 OR b.library_id = sqlc.arg(library_id))
AND (CAST(sqlc.arg(series_id) AS INTEGER) = 0 OR b.series_id = sqlc.arg(series_id))
AND (CAST(sqlc.arg(author_id) AS INTEGER) = 0 OR EXISTS (
    SELECT 1 FROM book_authors ba WHERE ba.book_id = b.id AND ba.author_id = sqlc.arg(author_id)
))
AND (CAST(sqlc.arg(tag_id) AS INTEGER) = 0 OR EXISTS (
    SELECT 1 FROM book_tags bt WHERE bt.book_id = b.id AND bt.tag_id = sqlc.arg(tag_id)
))
AND (CAST(sqlc.arg(reading_status) AS TEXT) = '' OR EXISTS (
    SELECT 1 FROM json_each(CASE WHEN CAST(sqlc.arg(reading_status) AS TEXT) = ''
        THEN '[]' ELSE CAST(sqlc.arg(reading_status) AS TEXT) END) rs
    WHERE rs.value = COALESCE((SELECT ub.status FROM user_books ub
        WHERE ub.user_id = sqlc.arg(user_id) AND ub.book_id = b.id), 'unread')
))
AND (CAST(sqlc.arg(after_id) AS INTEGER) = 0
    OR b.created_at < CAST(sqlc.arg(after_created_at) AS INTEGER)
    OR (b.created_at = CAST(sqlc.arg(after_created_at) AS INTEGER) AND b.id < sqlc.arg(after_id)))
ORDER BY b.created_at DESC, b.id DESC
LIMIT CAST(sqlc.arg(page_size) AS INTEGER);

-- name: CatalogListBooksBySeries :many
SELECT b.* FROM active_books b
WHERE (CAST(sqlc.arg(user_id) AS INTEGER) > 0 AND (b.visibility = 'public' OR b.owner_id = sqlc.arg(user_id) OR b.visibility = 'library'))
AND (CAST(sqlc.arg(include_hidden) AS INTEGER) = 1 OR NOT EXISTS (
    SELECT 1 FROM book_hidden h WHERE h.book_id = b.id AND h.user_id = sqlc.arg(user_id)
))
AND (CAST(sqlc.arg(library_id) AS INTEGER) = 0 OR b.library_id = sqlc.arg(library_id))
AND b.series_id = sqlc.arg(series_id)
AND (CAST(sqlc.arg(author_id) AS INTEGER) = 0 OR EXISTS (
    SELECT 1 FROM book_authors ba WHERE ba.book_id = b.id AND ba.author_id = sqlc.arg(author_id)
))
AND (CAST(sqlc.arg(tag_id) AS INTEGER) = 0 OR EXISTS (
    SELECT 1 FROM book_tags bt WHERE bt.book_id = b.id AND bt.tag_id = sqlc.arg(tag_id)
))
AND (CAST(sqlc.arg(reading_status) AS TEXT) = '' OR EXISTS (
    SELECT 1 FROM json_each(CASE WHEN CAST(sqlc.arg(reading_status) AS TEXT) = ''
        THEN '[]' ELSE CAST(sqlc.arg(reading_status) AS TEXT) END) rs
    WHERE rs.value = COALESCE((SELECT ub.status FROM user_books ub
        WHERE ub.user_id = sqlc.arg(user_id) AND ub.book_id = b.id), 'unread')
))
AND (CAST(sqlc.arg(after_id) AS INTEGER) = 0
    OR (CAST(sqlc.arg(after_null) AS INTEGER) = 0 AND (
        b.series_index IS NULL
        OR b.series_index > CAST(sqlc.arg(after_index) AS REAL)
        OR (b.series_index = CAST(sqlc.arg(after_index) AS REAL) AND b.id > sqlc.arg(after_id))
    ))
    OR (CAST(sqlc.arg(after_null) AS INTEGER) = 1
        AND b.series_index IS NULL AND b.id > sqlc.arg(after_id)))
ORDER BY (b.series_index IS NULL), b.series_index, b.id
LIMIT CAST(sqlc.arg(page_size) AS INTEGER);

-- name: CatalogListBooksByRead :many
SELECT b.* FROM active_books b
LEFT JOIN reading_progress rp ON rp.book_id = b.id AND rp.user_id = sqlc.arg(user_id)
WHERE (CAST(sqlc.arg(user_id) AS INTEGER) > 0 AND (b.visibility = 'public' OR b.owner_id = sqlc.arg(user_id) OR b.visibility = 'library'))
AND (CAST(sqlc.arg(include_hidden) AS INTEGER) = 1 OR NOT EXISTS (
    SELECT 1 FROM book_hidden h WHERE h.book_id = b.id AND h.user_id = sqlc.arg(user_id)
))
AND (CAST(sqlc.arg(library_id) AS INTEGER) = 0 OR b.library_id = sqlc.arg(library_id))
AND (CAST(sqlc.arg(series_id) AS INTEGER) = 0 OR b.series_id = sqlc.arg(series_id))
AND (CAST(sqlc.arg(author_id) AS INTEGER) = 0 OR EXISTS (
    SELECT 1 FROM book_authors ba WHERE ba.book_id = b.id AND ba.author_id = sqlc.arg(author_id)
))
AND (CAST(sqlc.arg(tag_id) AS INTEGER) = 0 OR EXISTS (
    SELECT 1 FROM book_tags bt WHERE bt.book_id = b.id AND bt.tag_id = sqlc.arg(tag_id)
))
AND (CAST(sqlc.arg(reading_status) AS TEXT) = '' OR EXISTS (
    SELECT 1 FROM json_each(CASE WHEN CAST(sqlc.arg(reading_status) AS TEXT) = ''
        THEN '[]' ELSE CAST(sqlc.arg(reading_status) AS TEXT) END) rs
    WHERE rs.value = COALESCE((SELECT ub.status FROM user_books ub
        WHERE ub.user_id = sqlc.arg(user_id) AND ub.book_id = b.id), 'unread')
))
AND (CAST(sqlc.arg(after_id) AS INTEGER) = 0
    OR COALESCE(rp.updated_at, 0) < CAST(sqlc.arg(after_read_at) AS INTEGER)
    OR (COALESCE(rp.updated_at, 0) = CAST(sqlc.arg(after_read_at) AS INTEGER) AND b.id < sqlc.arg(after_id)))
ORDER BY COALESCE(rp.updated_at, 0) DESC, b.id DESC
LIMIT CAST(sqlc.arg(page_size) AS INTEGER);

-- name: CatalogBookAuthors :many
SELECT a.id, a.name, ba.role, ba.position
FROM book_authors ba
JOIN authors a ON a.id = ba.author_id
JOIN active_books b ON b.id = ba.book_id
WHERE b.id = sqlc.arg(book_id)
AND (CAST(sqlc.arg(user_id) AS INTEGER) > 0 AND (b.visibility = 'public' OR b.owner_id = sqlc.arg(user_id) OR b.visibility = 'library'))
AND (CAST(sqlc.arg(include_hidden) AS INTEGER) = 1 OR NOT EXISTS (
    SELECT 1 FROM book_hidden h WHERE h.book_id = b.id AND h.user_id = sqlc.arg(user_id)
))
ORDER BY ba.position, a.id, ba.role;

-- name: CatalogBookAuthorsAny :many
SELECT a.id, a.name, ba.role, ba.position
FROM book_authors ba
JOIN authors a ON a.id = ba.author_id
WHERE ba.book_id = sqlc.arg(book_id)
ORDER BY ba.position, a.id, ba.role;

-- name: CatalogBookSeries :one
SELECT s.id, s.name, b.series_index, b.series_total
FROM active_books b JOIN series s ON s.id = b.series_id
WHERE b.id = sqlc.arg(book_id)
AND (CAST(sqlc.arg(user_id) AS INTEGER) > 0 AND (b.visibility = 'public' OR b.owner_id = sqlc.arg(user_id) OR b.visibility = 'library'))
AND (CAST(sqlc.arg(include_hidden) AS INTEGER) = 1 OR NOT EXISTS (
    SELECT 1 FROM book_hidden h WHERE h.book_id = b.id AND h.user_id = sqlc.arg(user_id)
));

-- name: CatalogBookTags :many
SELECT t.id, t.name FROM book_tags bt
JOIN tags t ON t.id = bt.tag_id
JOIN active_books b ON b.id = bt.book_id
WHERE b.id = sqlc.arg(book_id)
AND (CAST(sqlc.arg(user_id) AS INTEGER) > 0 AND (b.visibility = 'public' OR b.owner_id = sqlc.arg(user_id) OR b.visibility = 'library'))
AND (CAST(sqlc.arg(include_hidden) AS INTEGER) = 1 OR NOT EXISTS (
    SELECT 1 FROM book_hidden h WHERE h.book_id = b.id AND h.user_id = sqlc.arg(user_id)
))
ORDER BY t.name COLLATE NOCASE, t.id;

-- name: CatalogBookIdentifiers :many
SELECT bi.scheme, bi.value FROM book_identifiers bi
JOIN active_books b ON b.id = bi.book_id
WHERE b.id = sqlc.arg(book_id)
AND (CAST(sqlc.arg(user_id) AS INTEGER) > 0 AND (b.visibility = 'public' OR b.owner_id = sqlc.arg(user_id) OR b.visibility = 'library'))
AND (CAST(sqlc.arg(include_hidden) AS INTEGER) = 1 OR NOT EXISTS (
    SELECT 1 FROM book_hidden h WHERE h.book_id = b.id AND h.user_id = sqlc.arg(user_id)
))
ORDER BY bi.scheme, bi.value;

-- name: CatalogBookTerms :many
SELECT bt.kind, bt.name FROM book_terms bt
JOIN active_books b ON b.id = bt.book_id
WHERE b.id = sqlc.arg(book_id)
AND (CAST(sqlc.arg(user_id) AS INTEGER) > 0 AND (b.visibility = 'public' OR b.owner_id = sqlc.arg(user_id) OR b.visibility = 'library'))
AND (CAST(sqlc.arg(include_hidden) AS INTEGER) = 1 OR NOT EXISTS (
    SELECT 1 FROM book_hidden h WHERE h.book_id = b.id AND h.user_id = sqlc.arg(user_id)
))
ORDER BY bt.kind, bt.position, bt.name;

-- name: CatalogBookRatings :many
SELECT br.provider, br.rating, br.rating_count FROM book_ratings br
JOIN active_books b ON b.id = br.book_id
WHERE b.id = sqlc.arg(book_id)
AND (CAST(sqlc.arg(user_id) AS INTEGER) > 0 AND (b.visibility = 'public' OR b.owner_id = sqlc.arg(user_id) OR b.visibility = 'library'))
AND (CAST(sqlc.arg(include_hidden) AS INTEGER) = 1 OR NOT EXISTS (
    SELECT 1 FROM book_hidden h WHERE h.book_id = b.id AND h.user_id = sqlc.arg(user_id)
))
ORDER BY br.provider;

-- name: CatalogBookFiles :many
SELECT f.* FROM book_files f JOIN active_books b ON b.id = f.book_id
WHERE b.id = sqlc.arg(book_id) AND f.deleted_at IS NULL AND f.blob_purged_at IS NULL
AND (CAST(sqlc.arg(user_id) AS INTEGER) > 0 AND (b.visibility = 'public' OR b.owner_id = sqlc.arg(user_id) OR b.visibility = 'library'))
AND (CAST(sqlc.arg(include_hidden) AS INTEGER) = 1 OR NOT EXISTS (
    SELECT 1 FROM book_hidden h WHERE h.book_id = b.id AND h.user_id = sqlc.arg(user_id)
))
ORDER BY f.id;

-- name: CatalogBookFile :one
SELECT f.* FROM book_files f JOIN active_books b ON b.id = f.book_id
WHERE b.id = sqlc.arg(book_id) AND f.id = sqlc.arg(file_id)
AND f.deleted_at IS NULL AND f.blob_purged_at IS NULL
AND (CAST(sqlc.arg(user_id) AS INTEGER) > 0 AND (b.visibility = 'public' OR b.owner_id = sqlc.arg(user_id) OR b.visibility = 'library'))
AND (CAST(sqlc.arg(include_hidden) AS INTEGER) = 1 OR NOT EXISTS (
    SELECT 1 FROM book_hidden h WHERE h.book_id = b.id AND h.user_id = sqlc.arg(user_id)
));

-- name: CatalogBookFieldSources :many
SELECT fs.* FROM book_field_sources fs JOIN active_books b ON b.id = fs.book_id
WHERE b.id = sqlc.arg(book_id)
AND (CAST(sqlc.arg(user_id) AS INTEGER) > 0 AND (b.visibility = 'public' OR b.owner_id = sqlc.arg(user_id) OR b.visibility = 'library'))
AND (CAST(sqlc.arg(include_hidden) AS INTEGER) = 1 OR NOT EXISTS (
    SELECT 1 FROM book_hidden h WHERE h.book_id = b.id AND h.user_id = sqlc.arg(user_id)
))
ORDER BY fs.field;

-- name: CatalogListAuthors :many
SELECT a.id, a.name, a.sort_name, CAST(count(DISTINCT b.id) AS INTEGER) AS visible_book_count
FROM authors a JOIN book_authors ba ON ba.author_id = a.id JOIN active_books b ON b.id = ba.book_id
WHERE (CAST(sqlc.arg(user_id) AS INTEGER) > 0 AND (b.visibility = 'public' OR b.owner_id = sqlc.arg(user_id) OR b.visibility = 'library'))
AND (CAST(sqlc.arg(include_hidden) AS INTEGER) = 1 OR NOT EXISTS (SELECT 1 FROM book_hidden h WHERE h.book_id = b.id AND h.user_id = sqlc.arg(user_id)))
AND (CAST(sqlc.arg(after_id) AS INTEGER) = 0
    OR a.sort_name COLLATE NOCASE > CAST(sqlc.arg(after_name) AS TEXT) COLLATE NOCASE
    OR (a.sort_name COLLATE NOCASE = CAST(sqlc.arg(after_name) AS TEXT) COLLATE NOCASE
        AND a.id > sqlc.arg(after_id)))
GROUP BY a.id, a.name, a.sort_name
ORDER BY a.sort_name COLLATE NOCASE, a.id
LIMIT CAST(sqlc.arg(page_size) AS INTEGER);

-- name: CatalogGetAuthor :one
SELECT a.id, a.name, a.sort_name, CAST(count(DISTINCT b.id) AS INTEGER) AS visible_book_count
FROM authors a JOIN book_authors ba ON ba.author_id = a.id JOIN active_books b ON b.id = ba.book_id
WHERE a.id = sqlc.arg(author_id)
AND (CAST(sqlc.arg(user_id) AS INTEGER) > 0 AND (b.visibility = 'public' OR b.owner_id = sqlc.arg(user_id) OR b.visibility = 'library'))
AND (CAST(sqlc.arg(include_hidden) AS INTEGER) = 1 OR NOT EXISTS (SELECT 1 FROM book_hidden h WHERE h.book_id = b.id AND h.user_id = sqlc.arg(user_id)))
GROUP BY a.id, a.name, a.sort_name;

-- name: CatalogListSeries :many
SELECT s.id, s.name, s.description, CAST(count(DISTINCT b.id) AS INTEGER) AS visible_book_count
FROM series s JOIN active_books b ON b.series_id = s.id
WHERE (CAST(sqlc.arg(user_id) AS INTEGER) > 0 AND (b.visibility = 'public' OR b.owner_id = sqlc.arg(user_id) OR b.visibility = 'library'))
AND (CAST(sqlc.arg(include_hidden) AS INTEGER) = 1 OR NOT EXISTS (SELECT 1 FROM book_hidden h WHERE h.book_id = b.id AND h.user_id = sqlc.arg(user_id)))
AND (CAST(sqlc.arg(after_id) AS INTEGER) = 0
    OR s.name COLLATE NOCASE > CAST(sqlc.arg(after_name) AS TEXT) COLLATE NOCASE
    OR (s.name COLLATE NOCASE = CAST(sqlc.arg(after_name) AS TEXT) COLLATE NOCASE
        AND s.id > sqlc.arg(after_id)))
GROUP BY s.id, s.name, s.description
ORDER BY s.name COLLATE NOCASE, s.id
LIMIT CAST(sqlc.arg(page_size) AS INTEGER);

-- name: CatalogGetSeries :one
SELECT s.id, s.name, s.description, CAST(count(DISTINCT b.id) AS INTEGER) AS visible_book_count
FROM series s JOIN active_books b ON b.series_id = s.id
WHERE s.id = sqlc.arg(series_id)
AND (CAST(sqlc.arg(user_id) AS INTEGER) > 0 AND (b.visibility = 'public' OR b.owner_id = sqlc.arg(user_id) OR b.visibility = 'library'))
AND (CAST(sqlc.arg(include_hidden) AS INTEGER) = 1 OR NOT EXISTS (SELECT 1 FROM book_hidden h WHERE h.book_id = b.id AND h.user_id = sqlc.arg(user_id)))
GROUP BY s.id, s.name, s.description;

-- name: CatalogListTags :many
SELECT t.id, t.name, CAST(count(DISTINCT b.id) AS INTEGER) AS visible_book_count
FROM tags t JOIN book_tags bt ON bt.tag_id = t.id JOIN active_books b ON b.id = bt.book_id
WHERE (CAST(sqlc.arg(user_id) AS INTEGER) > 0 AND (b.visibility = 'public' OR b.owner_id = sqlc.arg(user_id) OR b.visibility = 'library'))
AND (CAST(sqlc.arg(include_hidden) AS INTEGER) = 1 OR NOT EXISTS (SELECT 1 FROM book_hidden h WHERE h.book_id = b.id AND h.user_id = sqlc.arg(user_id)))
AND (CAST(sqlc.arg(after_id) AS INTEGER) = 0
    OR t.name COLLATE NOCASE > CAST(sqlc.arg(after_name) AS TEXT) COLLATE NOCASE
    OR (t.name COLLATE NOCASE = CAST(sqlc.arg(after_name) AS TEXT) COLLATE NOCASE
        AND t.id > sqlc.arg(after_id)))
GROUP BY t.id, t.name
ORDER BY t.name COLLATE NOCASE, t.id
LIMIT CAST(sqlc.arg(page_size) AS INTEGER);

-- name: CatalogGetTag :one
SELECT t.id, t.name, CAST(count(DISTINCT b.id) AS INTEGER) AS visible_book_count
FROM tags t JOIN book_tags bt ON bt.tag_id = t.id JOIN active_books b ON b.id = bt.book_id
WHERE t.id = sqlc.arg(tag_id)
AND (CAST(sqlc.arg(user_id) AS INTEGER) > 0 AND (b.visibility = 'public' OR b.owner_id = sqlc.arg(user_id) OR b.visibility = 'library'))
AND (CAST(sqlc.arg(include_hidden) AS INTEGER) = 1 OR NOT EXISTS (SELECT 1 FROM book_hidden h WHERE h.book_id = b.id AND h.user_id = sqlc.arg(user_id)))
GROUP BY t.id, t.name;

-- name: CatalogUpdateBook :exec
UPDATE books SET library_id = ?, title = ?, sort_title = ?, subtitle = ?, original_title = ?, description = ?,
    language = ?, publisher = ?, published_date = ?, page_count = ?, series_id = ?,
    series_index = ?, series_total = ?, age_rating = ?, content_rating = ?, updated_at = ?
WHERE id = ?;

-- name: CatalogUpdateCover :exec
UPDATE books SET cover_sha256 = ?, cover_source = ?, updated_at = ? WHERE id = ?;

-- name: CatalogDeleteBook :execrows
DELETE FROM books WHERE id = ?;

-- name: CatalogUpsertFieldSource :exec
INSERT INTO book_field_sources (book_id, field, source, source_ref, chosen_by, chosen_at)
VALUES (?, ?, 'manual', NULL, ?, ?)
ON CONFLICT (book_id, field) DO UPDATE SET
    source = 'manual', source_ref = NULL, chosen_by = excluded.chosen_by, chosen_at = excluded.chosen_at;

-- name: CatalogInsertAuthor :exec
INSERT INTO authors (name, sort_name, created_at) VALUES (?, ?, ?)
ON CONFLICT (name) DO NOTHING;

-- name: CatalogAuthorByName :one
SELECT id FROM authors WHERE name = ? COLLATE NOCASE;

-- name: CatalogClearBookAuthors :exec
DELETE FROM book_authors WHERE book_id = ?;

-- name: CatalogInsertBookAuthor :exec
INSERT INTO book_authors (book_id, author_id, role, position) VALUES (?, ?, ?, ?);

-- name: CatalogDeleteOrphanAuthor :exec
DELETE FROM authors WHERE id = ? AND NOT EXISTS (
    SELECT 1 FROM book_authors WHERE author_id = authors.id
);

-- name: CatalogInsertSeries :exec
INSERT INTO series (name, created_at) VALUES (?, ?)
ON CONFLICT (name) DO NOTHING;

-- name: CatalogSeriesByName :one
SELECT id FROM series WHERE name = ? COLLATE NOCASE;

-- name: CatalogInsertTag :exec
INSERT INTO tags (name, created_at) VALUES (?, ?)
ON CONFLICT (name) DO NOTHING;

-- name: CatalogTagByName :one
SELECT id FROM tags WHERE name = ? COLLATE NOCASE;

-- name: CatalogClearBookTags :exec
DELETE FROM book_tags WHERE book_id = ?;

-- name: CatalogInsertBookTag :exec
INSERT INTO book_tags (book_id, tag_id) VALUES (?, ?);

-- name: CatalogClearBookIdentifiers :exec
DELETE FROM book_identifiers WHERE book_id = ?;

-- name: CatalogInsertBookIdentifier :exec
INSERT INTO book_identifiers (book_id, scheme, value) VALUES (?, ?, ?);

-- name: CatalogClearBookTerms :exec
DELETE FROM book_terms WHERE book_id = ? AND kind = ?;

-- name: CatalogInsertBookTerm :exec
INSERT INTO book_terms (book_id, kind, name, position) VALUES (?, ?, ?, ?);

-- name: CatalogClearBookRatings :exec
DELETE FROM book_ratings WHERE book_id = ?;

-- name: CatalogUpsertBookRating :exec
INSERT INTO book_ratings (book_id, provider, rating, rating_count) VALUES (?, ?, ?, ?)
ON CONFLICT (book_id, provider) DO UPDATE SET
    rating = excluded.rating, rating_count = excluded.rating_count;

-- name: CatalogVisibleBookCount :one
SELECT count(*) FROM active_books b
WHERE (CAST(sqlc.arg(user_id) AS INTEGER) > 0 AND (b.visibility = 'public' OR b.owner_id = sqlc.arg(user_id) OR b.visibility = 'library'))
AND (CAST(sqlc.arg(include_hidden) AS INTEGER) = 1 OR NOT EXISTS (
    SELECT 1 FROM book_hidden h WHERE h.book_id = b.id AND h.user_id = sqlc.arg(user_id)
));

-- name: CatalogMoveFileConflict :one
SELECT EXISTS (
    SELECT 1 FROM book_files source
    JOIN book_files destination ON destination.sha256 = source.sha256
    JOIN active_books b ON b.id = destination.book_id
    WHERE source.book_id = sqlc.arg(book_id)
      AND source.deleted_at IS NULL AND destination.deleted_at IS NULL
      AND b.library_id = sqlc.arg(library_id) AND b.id != sqlc.arg(book_id)
);

-- name: CatalogMoveBookToPublic :exec
UPDATE books SET library_id = sqlc.arg(library_id), visibility = 'library', owner_id = NULL,
    updated_at = sqlc.arg(updated_at)
WHERE id = sqlc.arg(book_id);

-- name: CatalogMoveBookToPersonal :exec
UPDATE books SET library_id = sqlc.arg(library_id), visibility = 'private', owner_id = sqlc.arg(owner_id),
    updated_at = sqlc.arg(updated_at)
WHERE id = sqlc.arg(book_id);

-- name: CatalogDeleteBookHidden :exec
DELETE FROM book_hidden WHERE book_id = sqlc.arg(book_id);

-- name: BookBySHA256 :one
SELECT b.id AS book_id, f.id AS book_file_id, b.title, b.library_id, l.name AS library_name,
    f.format, b.cover_sha256,
    CAST(COALESCE((
        SELECT json_group_array(name) FROM (
            SELECT a.name FROM book_authors ba
            JOIN authors a ON a.id = ba.author_id
            WHERE ba.book_id = b.id ORDER BY ba.position, a.id, ba.role
        )
    ), '[]') AS TEXT) AS authors_json
FROM book_files f
JOIN active_books b ON b.id = f.book_id
JOIN libraries l ON l.id = b.library_id AND l.deleted_at IS NULL
WHERE f.sha256 = sqlc.arg(sha256) AND f.deleted_at IS NULL
AND (CAST(sqlc.arg(user_id) AS INTEGER) > 0 AND (b.visibility = 'public' OR b.owner_id = sqlc.arg(user_id)
    OR b.visibility = 'library'))
AND (CAST(sqlc.arg(include_hidden) AS INTEGER) = 1 OR NOT EXISTS (
    SELECT 1 FROM book_hidden h WHERE h.book_id = b.id AND h.user_id = sqlc.arg(user_id)
))
ORDER BY f.id
LIMIT 1;

-- name: MatchBooks :many
SELECT b.id AS book_id, b.title, b.library_id, l.name AS library_name, l.kind AS library_kind,
    CAST(COALESCE((
        SELECT f.format FROM book_files f
        WHERE f.book_id = b.id AND f.deleted_at IS NULL
        ORDER BY f.is_default DESC, f.id LIMIT 1
    ), '') AS TEXT) AS format,
    b.cover_sha256,
    CAST(COALESCE((
        SELECT json_group_array(name) FROM (
            SELECT a.name FROM book_authors ba
            JOIN authors a ON a.id = ba.author_id
            WHERE ba.book_id = b.id ORDER BY ba.position, a.id, ba.role
        )
    ), '[]') AS TEXT) AS authors_json
FROM active_books b
JOIN libraries l ON l.id = b.library_id AND l.deleted_at IS NULL
WHERE (CAST(sqlc.arg(user_id) AS INTEGER) > 0 AND (b.visibility = 'public' OR b.owner_id = sqlc.arg(user_id)
    OR b.visibility = 'library'))
AND (CAST(sqlc.arg(include_hidden) AS INTEGER) = 1 OR NOT EXISTS (
    SELECT 1 FROM book_hidden h WHERE h.book_id = b.id AND h.user_id = sqlc.arg(user_id)
))
AND (
    (pandalibrary_normalize(b.title) LIKE pandalibrary_normalize(sqlc.arg(pattern)) ESCAPE '\')
    OR (pandalibrary_normalize(b.sort_title) LIKE pandalibrary_normalize(sqlc.arg(pattern)) ESCAPE '\')
    OR EXISTS (
        SELECT 1 FROM book_authors ba JOIN authors a ON a.id = ba.author_id
        WHERE ba.book_id = b.id AND (pandalibrary_normalize(a.name) LIKE pandalibrary_normalize(sqlc.arg(pattern)) ESCAPE '\')
    )
    OR EXISTS (
        SELECT 1 FROM book_identifiers bi
        WHERE bi.book_id = b.id
        AND (pandalibrary_normalize(replace(replace(bi.value, '-', ''), ' ', ''))
            LIKE replace(replace(pandalibrary_normalize(sqlc.arg(pattern)), '-', ''), ' ', '') ESCAPE '\')
    )
)
ORDER BY b.sort_title COLLATE NOCASE, b.id
LIMIT 20;

-- name: CatalogPublicLibraryID :one
SELECT id FROM libraries
WHERE kind = 'public' AND deleted_at IS NULL
ORDER BY id
LIMIT 1;

-- name: CatalogEnsurePublicLibrary :exec
INSERT INTO libraries (name, slug, kind, icon, created_at, updated_at)
SELECT 'Public Library', 'public', 'public', '',
       CAST(unixepoch('subsec') * 1000 AS INTEGER), CAST(unixepoch('subsec') * 1000 AS INTEGER)
WHERE NOT EXISTS (SELECT 1 FROM libraries WHERE kind = 'public');

-- name: AdminArchivedBooks :many
SELECT b.id, b.title, b.library_id, l.name AS library_name, b.archived_at,
    CAST(COALESCE((
        SELECT json_group_array(name) FROM (
            SELECT a.name FROM book_authors ba
            JOIN authors a ON a.id = ba.author_id
            WHERE ba.book_id = b.id ORDER BY ba.position, a.id, ba.role
        )
    ), '[]') AS TEXT) AS authors_json
FROM books b
JOIN libraries l ON l.id = b.library_id
WHERE b.archived_at IS NOT NULL AND b.deleted_at IS NULL
AND (
    CAST(sqlc.arg(after_archived_at) AS INTEGER) = 0
    OR b.archived_at < CAST(sqlc.arg(after_archived_at) AS INTEGER)
    OR (b.archived_at = CAST(sqlc.arg(after_archived_at) AS INTEGER) AND b.id < CAST(sqlc.arg(after_id) AS INTEGER))
)
ORDER BY b.archived_at DESC, b.id DESC
LIMIT CAST(sqlc.arg(page_limit) AS INTEGER);

-- name: AdminCountArchivedBooks :one
SELECT COUNT(*) FROM books WHERE archived_at IS NOT NULL AND deleted_at IS NULL;

-- name: AdminArchiveBook :execrows
UPDATE books SET archived_at = sqlc.arg(archived_at), updated_at = sqlc.arg(updated_at)
WHERE id = sqlc.arg(book_id) AND deleted_at IS NULL AND archived_at IS NULL AND purged_at IS NULL;

-- name: AdminUnarchiveBook :execrows
UPDATE books SET archived_at = NULL, updated_at = sqlc.arg(updated_at)
WHERE id = sqlc.arg(book_id) AND archived_at IS NOT NULL AND deleted_at IS NULL;

-- name: CatalogBookCandidates :many
SELECT c.book_id, c.title, c.library_id, c.library_name, c.score FROM (
  SELECT b.id AS book_id, b.title, b.library_id, l.name AS library_name,
    CAST(
      CASE WHEN CAST(sqlc.arg(title) AS TEXT) <> '' AND pandalibrary_normalize(b.title) = pandalibrary_normalize(CAST(sqlc.arg(title) AS TEXT)) THEN 100
           WHEN CAST(sqlc.arg(title) AS TEXT) <> '' AND pandalibrary_normalize(b.title) LIKE '%' || pandalibrary_normalize(CAST(sqlc.arg(title) AS TEXT)) || '%' THEN 60
           ELSE 0 END
    + CASE WHEN CAST(sqlc.arg(author) AS TEXT) <> '' AND EXISTS (SELECT 1 FROM book_authors ba JOIN authors a ON a.id = ba.author_id
             WHERE ba.book_id = b.id AND pandalibrary_normalize(a.name) = pandalibrary_normalize(CAST(sqlc.arg(author) AS TEXT))) THEN 40
           WHEN CAST(sqlc.arg(author) AS TEXT) <> '' AND EXISTS (SELECT 1 FROM book_authors ba JOIN authors a ON a.id = ba.author_id
             WHERE ba.book_id = b.id AND pandalibrary_normalize(a.name) LIKE '%' || pandalibrary_normalize(CAST(sqlc.arg(author) AS TEXT)) || '%') THEN 20
           ELSE 0 END
    + CASE WHEN CAST(sqlc.arg(isbn) AS TEXT) <> '' AND EXISTS (SELECT 1 FROM book_identifiers bi
             WHERE bi.book_id = b.id AND bi.scheme IN ('isbn13', 'isbn10')
               AND replace(replace(pandalibrary_normalize(bi.value), '-', ''), ' ', '') = replace(replace(pandalibrary_normalize(CAST(sqlc.arg(isbn) AS TEXT)), '-', ''), ' ', '')) THEN 80
           ELSE 0 END
    AS INTEGER) AS score
  FROM active_books b
  JOIN libraries l ON l.id = b.library_id AND l.deleted_at IS NULL
  WHERE (b.visibility IN ('public', 'library') OR b.owner_id = sqlc.arg(user_id))
    AND (CAST(sqlc.arg(library_id) AS INTEGER) = 0 OR b.library_id = CAST(sqlc.arg(library_id) AS INTEGER))
    AND (CAST(sqlc.arg(include_hidden) AS INTEGER) = 1 OR NOT EXISTS (
        SELECT 1 FROM book_hidden h WHERE h.book_id = b.id AND h.user_id = sqlc.arg(user_id)))
) c
WHERE c.score >= 20
ORDER BY c.score DESC, c.book_id
LIMIT CAST(sqlc.arg(page_limit) AS INTEGER);

-- name: BookFilesBySHAIncludingDeleted :many
SELECT f.id AS book_file_id, f.book_id, f.sha256, f.format,
    f.deleted_at AS file_deleted_at, f.blob_purged_at,
    b.title, b.library_id, b.owner_id, b.visibility,
    b.deleted_at AS book_deleted_at, b.archived_at, b.purged_at,
    l.name AS library_name, l.kind AS library_kind, l.deleted_at AS library_deleted_at
FROM book_files f
JOIN books b ON b.id = f.book_id
JOIN libraries l ON l.id = b.library_id
WHERE f.sha256 = sqlc.arg(sha256)
  AND (CAST(sqlc.arg(user_id) AS INTEGER) > 0 AND (b.visibility = 'public' OR b.owner_id = sqlc.arg(user_id) OR b.visibility = 'library'))
ORDER BY f.id;

-- name: BookRestoreTombstone :execrows
UPDATE books SET deleted_at = NULL, archived_at = NULL, purged_at = NULL, updated_at = sqlc.arg(updated_at)
WHERE id = sqlc.arg(book_id)
  AND (deleted_at IS NOT NULL OR archived_at IS NOT NULL OR purged_at IS NOT NULL);

-- name: BookFileRestoreTombstone :execrows
UPDATE book_files SET deleted_at = NULL, blob_purged_at = NULL,
    is_default = CASE WHEN EXISTS (
        SELECT 1 FROM book_files d
        WHERE d.book_id = book_files.book_id AND d.id <> book_files.id
          AND d.deleted_at IS NULL AND d.blob_purged_at IS NULL AND d.is_default = 1
    ) THEN 0 ELSE 1 END
WHERE book_files.id = sqlc.arg(book_file_id)
  AND (book_files.deleted_at IS NOT NULL OR book_files.blob_purged_at IS NOT NULL);
