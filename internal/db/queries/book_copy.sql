-- Copy support: one live book row is cloned into another library. The clone keeps
-- its bibliographic data but takes the destination library and the copying viewer
-- as owner and originating user.

-- name: CatalogBookIDWithFileInLibrary :one
SELECT b.id FROM book_files source
JOIN book_files destination ON destination.sha256 = source.sha256
JOIN active_books b ON b.id = destination.book_id
WHERE source.book_id = sqlc.arg(book_id)
  AND source.deleted_at IS NULL AND destination.deleted_at IS NULL
  AND b.library_id = sqlc.arg(library_id) AND b.id != sqlc.arg(book_id)
ORDER BY b.id
LIMIT 1;

-- name: CatalogCopyBook :one
INSERT INTO books (library_id, title, sort_title, subtitle, original_title, description, language, publisher,
    published_date, page_count, series_id, series_index, cover_sha256, cover_source, added_by, created_at, updated_at,
    owner_id, visibility, age_rating, content_rating, series_total)
SELECT sqlc.arg(library_id), b.title, b.sort_title, b.subtitle, b.original_title, b.description, b.language,
    b.publisher, b.published_date, b.page_count, b.series_id, b.series_index, b.cover_sha256, b.cover_source,
    sqlc.arg(added_by), sqlc.arg(created_at), sqlc.arg(updated_at), sqlc.arg(owner_id), 'private', b.age_rating,
    b.content_rating, b.series_total
FROM active_books b
WHERE b.id = sqlc.arg(book_id) AND b.library_id = sqlc.arg(source_library_id)
RETURNING id;

-- name: CatalogCopyBookFiles :exec
INSERT INTO book_files (book_id, sha256, format, size_bytes, original_filename, koreader_md5, created_at,
    is_default, blank_page_count)
SELECT sqlc.arg(new_book_id), f.sha256, f.format, f.size_bytes, f.original_filename, f.koreader_md5,
    sqlc.arg(created_at), f.is_default, f.blank_page_count
FROM book_files f
WHERE f.book_id = sqlc.arg(source_book_id) AND f.deleted_at IS NULL AND f.blob_purged_at IS NULL;

-- name: CatalogCopyBookAuthors :exec
INSERT INTO book_authors (book_id, author_id, role, position)
SELECT sqlc.arg(new_book_id), a.author_id, a.role, a.position
FROM book_authors a
WHERE a.book_id = sqlc.arg(source_book_id);

-- name: CatalogCopyBookTags :exec
INSERT INTO book_tags (book_id, tag_id)
SELECT sqlc.arg(new_book_id), t.tag_id
FROM book_tags t
WHERE t.book_id = sqlc.arg(source_book_id);

-- name: CatalogCopyBookIdentifiers :exec
INSERT INTO book_identifiers (book_id, scheme, value)
SELECT sqlc.arg(new_book_id), i.scheme, i.value
FROM book_identifiers i
WHERE i.book_id = sqlc.arg(source_book_id);

-- name: CatalogCopyBookTerms :exec
INSERT INTO book_terms (book_id, kind, name, position)
SELECT sqlc.arg(new_book_id), t.kind, t.name, t.position
FROM book_terms t
WHERE t.book_id = sqlc.arg(source_book_id);

-- name: CatalogCopyBookRatings :exec
INSERT INTO book_ratings (book_id, provider, rating, rating_count)
SELECT sqlc.arg(new_book_id), r.provider, r.rating, r.rating_count
FROM book_ratings r
WHERE r.book_id = sqlc.arg(source_book_id);

-- name: CatalogCopyBookFieldSources :exec
INSERT INTO book_field_sources (book_id, field, source, source_ref, chosen_by, chosen_at)
SELECT sqlc.arg(new_book_id), s.field, s.source, s.source_ref, s.chosen_by, s.chosen_at
FROM book_field_sources s
WHERE s.book_id = sqlc.arg(source_book_id);
