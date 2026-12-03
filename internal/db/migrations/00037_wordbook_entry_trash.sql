-- +goose Up

-- Deleting one wordbook entry parks it in Trash instead of destroying it.
ALTER TABLE wordbook_entries ADD COLUMN deleted_at INTEGER;

-- +goose Down

CREATE TEMP TABLE wordbook_entry_trash_down_guard (n INTEGER CHECK (n = 0));
INSERT INTO wordbook_entry_trash_down_guard SELECT count(*) FROM wordbook_entries WHERE deleted_at IS NOT NULL;
DROP TABLE wordbook_entry_trash_down_guard;
ALTER TABLE wordbook_entries DROP COLUMN deleted_at;
