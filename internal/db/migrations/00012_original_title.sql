-- Books gain original_title (the work's title in its original language). The
-- column sits right after subtitle, so both book views are rebuilt with the
-- explicit column list. book_field_sources gets the matching field name; SQLite
-- cannot alter a CHECK constraint, so the table is rebuilt in place.

-- +goose Up
ALTER TABLE books ADD COLUMN original_title TEXT;

DROP VIEW readable_books;
DROP VIEW active_books;
CREATE VIEW active_books AS
SELECT id, library_id, title, sort_title, subtitle, original_title, description, language, publisher,
       published_date, page_count, series_id, series_index, cover_sha256, cover_source,
       added_by, created_at, updated_at, owner_id, visibility, age_rating, content_rating, series_total
FROM books
WHERE deleted_at IS NULL
  AND library_id NOT IN (SELECT id FROM libraries WHERE deleted_at IS NOT NULL)
  AND archived_at IS NULL
  AND purged_at IS NULL;

CREATE VIEW readable_books AS
SELECT id, library_id, title, sort_title, subtitle, original_title, description, language, publisher,
       published_date, page_count, series_id, series_index, cover_sha256, cover_source,
       added_by, created_at, updated_at, owner_id, visibility, age_rating, content_rating, series_total
FROM books
WHERE deleted_at IS NULL
  AND library_id NOT IN (SELECT id FROM libraries WHERE deleted_at IS NOT NULL);

CREATE TABLE book_field_sources_new (
    book_id      INTEGER NOT NULL REFERENCES books (id) ON DELETE CASCADE,
    field        TEXT    NOT NULL CHECK (field IN ('title', 'subtitle', 'original_title', 'authors', 'description', 'language',
                                                   'publisher', 'published_date', 'page_count', 'series',
                                                   'tags', 'genres', 'moods', 'age_rating', 'content_rating',
                                                   'ratings', 'identifiers', 'cover')),
    source       TEXT    NOT NULL,                         -- 'file' | 'manual' | provider name
    source_ref   TEXT,                                     -- provider's record id
    chosen_by    INTEGER REFERENCES users (id) ON DELETE SET NULL,
    chosen_at    INTEGER NOT NULL,
    PRIMARY KEY (book_id, field)
) WITHOUT ROWID;

INSERT INTO book_field_sources_new SELECT * FROM book_field_sources;
DROP TABLE book_field_sources;
ALTER TABLE book_field_sources_new RENAME TO book_field_sources;

-- +goose Down
-- Stored provenance for the dropped field cannot survive the narrower CHECK.
DELETE FROM book_field_sources WHERE field = 'original_title';

CREATE TABLE book_field_sources_old (
    book_id      INTEGER NOT NULL REFERENCES books (id) ON DELETE CASCADE,
    field        TEXT    NOT NULL CHECK (field IN ('title', 'subtitle', 'authors', 'description', 'language',
                                                   'publisher', 'published_date', 'page_count', 'series',
                                                   'tags', 'genres', 'moods', 'age_rating', 'content_rating',
                                                   'ratings', 'identifiers', 'cover')),
    source       TEXT    NOT NULL,
    source_ref   TEXT,
    chosen_by    INTEGER REFERENCES users (id) ON DELETE SET NULL,
    chosen_at    INTEGER NOT NULL,
    PRIMARY KEY (book_id, field)
) WITHOUT ROWID;

INSERT INTO book_field_sources_old SELECT * FROM book_field_sources;
DROP TABLE book_field_sources;
ALTER TABLE book_field_sources_old RENAME TO book_field_sources;

-- SQLite refuses to drop a column a view still references: drop both views,
-- drop the column, then restore the pre-00012 definitions.
DROP VIEW readable_books;
DROP VIEW active_books;
ALTER TABLE books DROP COLUMN original_title;

CREATE VIEW active_books AS
SELECT id, library_id, title, sort_title, subtitle, description, language, publisher,
       published_date, page_count, series_id, series_index, cover_sha256, cover_source,
       added_by, created_at, updated_at, owner_id, visibility, age_rating, content_rating, series_total
FROM books
WHERE deleted_at IS NULL
  AND library_id NOT IN (SELECT id FROM libraries WHERE deleted_at IS NOT NULL)
  AND archived_at IS NULL
  AND purged_at IS NULL;

CREATE VIEW readable_books AS
SELECT id, library_id, title, sort_title, subtitle, description, language, publisher,
       published_date, page_count, series_id, series_index, cover_sha256, cover_source,
       added_by, created_at, updated_at, owner_id, visibility, age_rating, content_rating, series_total
FROM books
WHERE deleted_at IS NULL
  AND library_id NOT IN (SELECT id FROM libraries WHERE deleted_at IS NOT NULL);
