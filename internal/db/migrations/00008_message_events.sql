-- 00001 widened the messages CHECK constraints, but goose never re-runs an
-- applied migration, so a database created before that edit still rejects the
-- new event and entity_kind values. Rebuild messages with the definition that
-- 00001 carries today. Recreating the table also requires reloading
-- message_recipients, because foreign_keys is ON and DROP TABLE messages fires
-- the ON DELETE CASCADE of its child rows.

-- +goose Up
-- defer_foreign_keys does not suppress the cascade triggered by DROP TABLE, so
-- snapshot the recipients in a TEMP table inside this transaction and restore
-- them once the new messages table is in place.
CREATE TEMP TABLE message_recipients_backup AS
    SELECT message_id, user_id, read_at FROM message_recipients;

CREATE TABLE messages_new (
    id          INTEGER PRIMARY KEY,
    kind        TEXT NOT NULL CHECK (kind IN ('system')),
    event       TEXT NOT NULL
                CHECK (event IN ('submission_pending', 'submission_approved', 'submission_rejected',
                                 'import_failed', 'backup_failed', 'role_changed')),
    title       TEXT NOT NULL,
    body        TEXT NOT NULL DEFAULT '',
    entity_kind TEXT CHECK (entity_kind IS NULL OR entity_kind IN ('submission', 'book', 'import')),
    entity_id   INTEGER,
    created_at  INTEGER NOT NULL
);

INSERT INTO messages_new (id, kind, event, title, body, entity_kind, entity_id, created_at)
    SELECT id, kind, event, title, body, entity_kind, entity_id, created_at
    FROM messages;

DROP TABLE messages;

ALTER TABLE messages_new RENAME TO messages;

INSERT INTO message_recipients (message_id, user_id, read_at)
    SELECT message_id, user_id, read_at FROM message_recipients_backup;

DROP TABLE message_recipients_backup;

-- +goose Down
-- Roll back to the narrow 00007 constraints. Events and entity kinds that only
-- the widened CHECK accepts cannot be stored again, so remove those rows before
-- the rebuild; their recipients stay in the backup and are dropped at the end.
CREATE TEMP TABLE message_recipients_backup AS
    SELECT message_id, user_id, read_at FROM message_recipients;

DELETE FROM messages
    WHERE event IN ('import_failed', 'backup_failed', 'role_changed')
       OR entity_kind = 'import';

CREATE TABLE messages_old (
    id          INTEGER PRIMARY KEY,
    kind        TEXT NOT NULL CHECK (kind IN ('system')),
    event       TEXT NOT NULL
                CHECK (event IN ('submission_pending', 'submission_approved', 'submission_rejected')),
    title       TEXT NOT NULL,
    body        TEXT NOT NULL DEFAULT '',
    entity_kind TEXT CHECK (entity_kind IS NULL OR entity_kind IN ('submission', 'book')),
    entity_id   INTEGER,
    created_at  INTEGER NOT NULL
);

INSERT INTO messages_old (id, kind, event, title, body, entity_kind, entity_id, created_at)
    SELECT id, kind, event, title, body, entity_kind, entity_id, created_at
    FROM messages;

DROP TABLE messages;

ALTER TABLE messages_old RENAME TO messages;

-- Only messages that survived the delete above may keep their recipients.
INSERT INTO message_recipients (message_id, user_id, read_at)
    SELECT message_id, user_id, read_at FROM message_recipients_backup
    WHERE message_id IN (SELECT id FROM messages);

DROP TABLE message_recipients_backup;
