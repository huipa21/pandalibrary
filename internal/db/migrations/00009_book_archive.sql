-- Book tombstones: archived_at hides a book from the catalog while its files
-- stay on disk; purged_at marks content that was withdrawn, keeping the row as
-- a tombstone; book_files.blob_purged_at records a reclaimed blob. Reading
-- read paths (progress, highlights, bookmarks) query readable_books so archived
-- and tombstoned books stay readable; write paths keep using active_books.

-- +goose Up
ALTER TABLE books ADD COLUMN archived_at INTEGER;
ALTER TABLE books ADD COLUMN purged_at INTEGER;
ALTER TABLE book_files ADD COLUMN blob_purged_at INTEGER;

DROP VIEW active_books;
CREATE VIEW active_books AS
SELECT id, library_id, title, sort_title, subtitle, description, language, publisher,
       published_date, page_count, series_id, series_index, cover_sha256, cover_source,
       added_by, created_at, updated_at, owner_id, visibility, age_rating, content_rating, series_total
FROM books
WHERE deleted_at IS NULL
  AND library_id NOT IN (SELECT id FROM libraries WHERE deleted_at IS NOT NULL)
  AND archived_at IS NULL
  AND purged_at IS NULL;

-- readable_books is the source for reading read paths: archived and tombstoned
-- books still expose metadata and reading history. Write paths stay on
-- active_books so archived books cannot be modified or re-added.
CREATE VIEW readable_books AS
SELECT id, library_id, title, sort_title, subtitle, description, language, publisher,
       published_date, page_count, series_id, series_index, cover_sha256, cover_source,
       added_by, created_at, updated_at, owner_id, visibility, age_rating, content_rating, series_total
FROM books
WHERE deleted_at IS NULL
  AND library_id NOT IN (SELECT id FROM libraries WHERE deleted_at IS NOT NULL);

-- +goose Down
DROP VIEW readable_books;
DROP VIEW active_books;
ALTER TABLE book_files DROP COLUMN blob_purged_at;
ALTER TABLE books DROP COLUMN purged_at;
ALTER TABLE books DROP COLUMN archived_at;

CREATE VIEW active_books AS
SELECT id, library_id, title, sort_title, subtitle, description, language, publisher,
       published_date, page_count, series_id, series_index, cover_sha256, cover_source,
       added_by, created_at, updated_at, owner_id, visibility, age_rating, content_rating, series_total
FROM books
WHERE deleted_at IS NULL
  AND library_id NOT IN (SELECT id FROM libraries WHERE deleted_at IS NOT NULL);
