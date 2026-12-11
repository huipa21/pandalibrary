-- name: ImportCreateJob :one
INSERT INTO import_jobs (source, library_id, user_id, original_name, sha256, created_at)
VALUES (?, ?, ?, ?, ?, ?) RETURNING *;

-- name: ImportResume :exec
UPDATE import_jobs SET status = 'pending' WHERE status = 'processing';

-- name: ImportClaim :one
UPDATE import_jobs SET status = 'processing'
WHERE id = (SELECT id FROM import_jobs WHERE status = 'pending' ORDER BY id LIMIT 1)
RETURNING *;

-- name: ImportJob :one
SELECT * FROM import_jobs WHERE id = ?;

-- name: ImportHistory :many
SELECT j.id, j.source, j.library_id, j.user_id, j.original_name, j.sha256,
    j.status, j.error, j.book_id, j.duplicate_of_book_id, j.created_at, j.finished_at,
    u.username AS uploaded_by,
    b.title AS book_title,
    CASE WHEN b.deleted_at IS NOT NULL THEN 1 ELSE 0 END AS book_deleted
FROM import_jobs j
LEFT JOIN users u ON u.id = j.user_id
LEFT JOIN books b ON b.id = j.book_id
WHERE ((CAST(sqlc.arg(is_admin) AS INTEGER) = 1
        AND j.library_id IN (SELECT l.id FROM libraries l WHERE l.kind = 'public'))
    OR (CAST(sqlc.arg(is_admin) AS INTEGER) = 0 AND j.user_id = sqlc.arg(user_id)))
  AND (CAST(sqlc.arg(before_id) AS INTEGER) = 0 OR j.id < sqlc.arg(before_id))
  AND (CAST(sqlc.arg(search) AS TEXT) = ''
    OR instr(lower(COALESCE(b.title, j.original_name)), lower(sqlc.arg(search))) > 0
    OR instr(lower(j.original_name), lower(sqlc.arg(search))) > 0
    OR instr(lower(COALESCE(u.username, '')), lower(sqlc.arg(search))) > 0
    OR instr(lower(j.status), lower(sqlc.arg(search))) > 0
    OR instr(CAST(j.id AS TEXT), sqlc.arg(search)) > 0)
ORDER BY j.id DESC LIMIT sqlc.arg(page_limit);

-- name: ImportFinish :exec
UPDATE import_jobs SET status = ?, error = ?, book_id = ?, duplicate_of_book_id = ?, finished_at = ? WHERE id = ?;

-- name: ImportDuplicate :one
SELECT f.book_id FROM book_files f JOIN active_books b ON b.id = f.book_id
WHERE f.sha256 = sqlc.arg(sha256) AND b.library_id = sqlc.arg(library_id)
ORDER BY f.book_id LIMIT 1;

-- name: ImportLibrarySlug :one
SELECT id FROM libraries WHERE slug = ? AND deleted_at IS NULL;

-- name: ImportDefaultLibrary :one
SELECT l.id FROM libraries l JOIN server_settings s
ON l.id = CAST(json_extract(s.value, '$') AS INTEGER) WHERE s.key = 'default_library_id'
AND l.deleted_at IS NULL;

-- name: ImportLibraries :many
SELECT id, slug FROM libraries WHERE deleted_at IS NULL ORDER BY id;

-- name: ImportCreateBook :one
INSERT INTO books (library_id, title, sort_title, subtitle, description, language, publisher,
    published_date, page_count, series_id, series_index, cover_sha256, cover_source, added_by, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id;

-- name: ImportTarget :one
SELECT id FROM active_books books WHERE id = sqlc.arg(book_id) AND library_id = sqlc.arg(library_id)
AND (visibility != 'private' OR owner_id = CAST(sqlc.arg(user_id) AS INTEGER))
AND NOT EXISTS (SELECT 1 FROM book_hidden h WHERE h.book_id = books.id
    AND h.user_id = CAST(sqlc.arg(user_id) AS INTEGER));

-- name: ImportAuthor :one
INSERT INTO authors (name, sort_name, created_at) VALUES (?, ?, ?)
ON CONFLICT(name) DO UPDATE SET name = authors.name RETURNING id;

-- name: ImportSeries :one
INSERT INTO series (name, created_at) VALUES (?, ?)
ON CONFLICT(name) DO UPDATE SET name = series.name RETURNING id;

-- name: ImportTag :one
INSERT INTO tags (name, created_at) VALUES (?, ?)
ON CONFLICT(name) DO UPDATE SET name = tags.name RETURNING id;

-- name: ImportLinkAuthor :exec
INSERT INTO book_authors (book_id, author_id, role, position) VALUES (?, ?, ?, ?)
ON CONFLICT DO NOTHING;

-- name: ImportLinkTag :exec
INSERT INTO book_tags (book_id, tag_id) VALUES (?, ?) ON CONFLICT DO NOTHING;

-- name: ImportIdentifier :exec
INSERT INTO book_identifiers (book_id, scheme, value) VALUES (?, ?, ?) ON CONFLICT DO NOTHING;

-- name: ImportFieldSource :exec
INSERT INTO book_field_sources (book_id, field, source, chosen_by, chosen_at) VALUES (?, ?, 'file', ?, ?);

-- name: ImportFile :exec
INSERT INTO book_files (book_id, sha256, format, size_bytes, original_filename, koreader_md5, blank_page_count, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?);