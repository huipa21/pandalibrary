-- Cloud backup queue and tiered-storage bookkeeping.
--
-- book_files.last_access_at records the last time a book file was served so the
-- tier sweep can decide which local blobs are cold. It is deliberately
-- nullable: imported files have no access yet and fall back to created_at.
--
-- cloud_objects is a per-target upload queue keyed by the data-dir-relative
-- path, which is also the remote path. Content-addressed local paths make the
-- queue idempotent: re-running the reconciler never creates duplicates.

-- +goose Up
ALTER TABLE book_files ADD COLUMN last_access_at INTEGER;

CREATE TABLE cloud_objects (
    target      TEXT    NOT NULL CHECK (target IN ('onedrive', 'baidu')),
    rel_path    TEXT    NOT NULL,
    kind        TEXT    NOT NULL CHECK (kind IN ('book', 'cover', 'asset', 'db')),
    sha256      TEXT    NOT NULL CHECK (length(sha256) = 64),
    size_bytes  INTEGER NOT NULL CHECK (size_bytes > 0),
    status      TEXT    NOT NULL DEFAULT 'pending'
                CHECK (status IN ('pending', 'uploading', 'done', 'failed', 'unsupported')),
    attempts    INTEGER NOT NULL DEFAULT 0,
    error       TEXT,
    updated_at  INTEGER NOT NULL,
    uploaded_at INTEGER,
    PRIMARY KEY (target, rel_path)
) WITHOUT ROWID;

CREATE INDEX cloud_objects_queue ON cloud_objects (target, status, updated_at);
CREATE INDEX cloud_objects_sha ON cloud_objects (sha256);

-- +goose Down
DROP TABLE cloud_objects;
ALTER TABLE book_files DROP COLUMN last_access_at;
