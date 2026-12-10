-- +goose Up

-- Public submissions wait in the bookheap sandbox until an administrator
-- reviews them; personal and administrator uploads are 'legacy' (no review).
ALTER TABLE bookheap_items ADD COLUMN approval_state TEXT NOT NULL DEFAULT 'legacy'
    CHECK (approval_state IN ('legacy', 'pending_review', 'approving', 'approved', 'rejected'));
ALTER TABLE bookheap_items ADD COLUMN approved_by INTEGER REFERENCES users (id) ON DELETE SET NULL;
ALTER TABLE bookheap_items ADD COLUMN approved_at INTEGER;
ALTER TABLE bookheap_items ADD COLUMN rejected_reason TEXT;

CREATE INDEX bookheap_items_pending_review ON bookheap_items (created_at, id)
    WHERE approval_state = 'pending_review';

-- Immutable ledger of accepted uploads. Limits are sliding windows over this
-- table; rejected or later-deleted submissions never refund their entry.
CREATE TABLE upload_events (
    id            INTEGER PRIMARY KEY,
    user_id       INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    scope         TEXT    NOT NULL CHECK (scope IN ('public', 'personal')),
    size_bytes    INTEGER NOT NULL CHECK (size_bytes >= 0),
    title         TEXT    NOT NULL DEFAULT '',
    file_name     TEXT    NOT NULL DEFAULT '',
    item_id       INTEGER REFERENCES bookheap_items (id) ON DELETE SET NULL,
    import_job_id INTEGER REFERENCES import_jobs (id) ON DELETE SET NULL,
    created_at    INTEGER NOT NULL
);
CREATE INDEX upload_events_user_scope_created ON upload_events (user_id, scope, created_at);

CREATE TABLE messages (
    id          INTEGER PRIMARY KEY,
    kind        TEXT NOT NULL CHECK (kind IN ('system', 'admin')),
    event       TEXT NOT NULL DEFAULT ''
                CHECK (event IN ('', 'submission_pending', 'submission_approved', 'submission_rejected', 'announcement')),
    title       TEXT NOT NULL,
    body        TEXT NOT NULL DEFAULT '',
    sender_id   INTEGER REFERENCES users (id) ON DELETE SET NULL,
    entity_kind TEXT CHECK (entity_kind IS NULL OR entity_kind IN ('submission', 'book')),
    entity_id   INTEGER,
    created_at  INTEGER NOT NULL
);
CREATE INDEX messages_created ON messages (created_at, id);

CREATE TABLE message_recipients (
    message_id INTEGER NOT NULL REFERENCES messages (id) ON DELETE CASCADE,
    user_id    INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    read_at    INTEGER,
    PRIMARY KEY (message_id, user_id)
) WITHOUT ROWID;
CREATE INDEX message_recipients_user ON message_recipients (user_id, message_id);

-- +goose Down

DROP INDEX message_recipients_user;
DROP TABLE message_recipients;
DROP INDEX messages_created;
DROP TABLE messages;
DROP INDEX upload_events_user_scope_created;
DROP TABLE upload_events;
DROP INDEX bookheap_items_pending_review;
ALTER TABLE bookheap_items DROP COLUMN rejected_reason;
ALTER TABLE bookheap_items DROP COLUMN approved_at;
ALTER TABLE bookheap_items DROP COLUMN approved_by;
ALTER TABLE bookheap_items DROP COLUMN approval_state;
