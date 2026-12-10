-- +goose Up
ALTER TABLE highlights ADD COLUMN asset_sha256 TEXT;
DROP TABLE page_annotations;

-- +goose Down
CREATE TABLE page_annotations (
    seq          INTEGER PRIMARY KEY,
    id           TEXT    NOT NULL UNIQUE CHECK (length(id) = 36),
    user_id      INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    book_id      INTEGER NOT NULL REFERENCES books (id) ON DELETE CASCADE,
    book_file_id INTEGER REFERENCES book_files (id) ON DELETE SET NULL,
    kind         TEXT    NOT NULL CHECK (kind IN ('text', 'ink', 'image')),
    locator      TEXT    NOT NULL CHECK (json_valid(locator)),
    position     REAL    NOT NULL DEFAULT 0 CHECK (position BETWEEN 0 AND 1),
    data         TEXT    NOT NULL CHECK (json_valid(data)),
    asset_sha256 TEXT,
    created_at   INTEGER NOT NULL,
    updated_at   INTEGER NOT NULL,
    deleted_at   INTEGER,
    rev          INTEGER NOT NULL,
    purged       INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX page_annotations_user_book ON page_annotations (user_id, book_id, position) WHERE deleted_at IS NULL;
CREATE INDEX page_annotations_user_rev ON page_annotations (user_id, rev);
CREATE INDEX page_annotations_asset ON page_annotations (user_id, asset_sha256) WHERE asset_sha256 IS NOT NULL;
ALTER TABLE highlights DROP COLUMN asset_sha256;
