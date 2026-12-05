-- +goose Up
-- Libraries are trashed with a plain additive column instead of a table rebuild:
-- rebuilding would cascade library_access, bookheap_items, and import_jobs, and the
-- books.library_id foreign key uses ON DELETE RESTRICT.
ALTER TABLE libraries ADD COLUMN deleted_at INTEGER;

DROP VIEW active_books;
CREATE VIEW active_books AS
SELECT id, library_id, title, sort_title, subtitle, description, language, publisher,
       published_date, page_count, series_id, series_index, cover_sha256, cover_source,
       added_by, created_at, updated_at, owner_id, visibility, age_rating, content_rating, series_total
FROM books
WHERE deleted_at IS NULL
  AND library_id NOT IN (SELECT id FROM libraries WHERE deleted_at IS NOT NULL);

-- +goose Down
DROP VIEW active_books;
CREATE VIEW active_books AS
SELECT id, library_id, title, sort_title, subtitle, description, language, publisher,
       published_date, page_count, series_id, series_index, cover_sha256, cover_source,
       added_by, created_at, updated_at, owner_id, visibility, age_rating, content_rating, series_total
FROM books WHERE deleted_at IS NULL;
CREATE TEMP TABLE library_trash_down_guard (n INTEGER CHECK (n = 0));
INSERT INTO library_trash_down_guard SELECT count(*) FROM libraries WHERE deleted_at IS NOT NULL;
DROP TABLE library_trash_down_guard;
ALTER TABLE libraries DROP COLUMN deleted_at;
