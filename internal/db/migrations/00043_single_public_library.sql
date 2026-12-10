-- +goose Up

-- PandaLibrary keeps a single public library. This migration chooses a survivor,
-- re-binds every public-library book, import job and heap target to it, removes
-- the other public libraries and makes the invariant impossible to break again.
--
-- The merge is irreversible: Down drops the guard triggers but never recreates
-- the collapsed libraries. Back up the database before upgrading.

-- Survivor preference: the configured default library, then the oldest live
-- public library, then the oldest trashed public library (which is restored).
CREATE TEMP TABLE library_survivor AS
SELECT COALESCE(
    (SELECT CAST(s.value AS INTEGER) FROM server_settings s
     WHERE s.key = 'default_library_id'
       AND json_valid(s.value) AND json_type(s.value) = 'integer'
       AND CAST(s.value AS INTEGER) IN (SELECT id FROM libraries WHERE kind = 'public')),
    (SELECT id FROM libraries WHERE kind = 'public' AND deleted_at IS NULL ORDER BY created_at, id LIMIT 1),
    (SELECT id FROM libraries WHERE kind = 'public' ORDER BY created_at, id LIMIT 1)
) AS id;

-- A trashed survivor is brought back; the product no longer archives the public
-- library.
UPDATE libraries SET deleted_at = NULL, updated_at = updated_at
WHERE id IN (SELECT id FROM library_survivor) AND deleted_at IS NOT NULL;

-- Re-bind every row that points at another public library, trashed data included.
UPDATE books SET library_id = (SELECT id FROM library_survivor)
WHERE library_id IN (SELECT id FROM libraries WHERE kind = 'public')
  AND library_id <> (SELECT id FROM library_survivor);

UPDATE import_jobs SET library_id = (SELECT id FROM library_survivor)
WHERE library_id IN (SELECT id FROM libraries WHERE kind = 'public')
  AND library_id <> (SELECT id FROM library_survivor);

UPDATE bookheap_items SET target_library_id = (SELECT id FROM library_survivor)
WHERE target_library_id IN (SELECT id FROM libraries WHERE kind = 'public')
  AND target_library_id <> (SELECT id FROM library_survivor);

-- Access rows for the merged libraries would cascade away with their library
-- row; public visibility is now "every signed-in user can read", so the
-- survivor keeps no membership rows either.
DELETE FROM library_access
WHERE library_id IN (SELECT id FROM libraries WHERE kind = 'public');

DELETE FROM libraries
WHERE kind = 'public' AND id <> (SELECT id FROM library_survivor);

UPDATE server_settings SET value = CAST((SELECT id FROM library_survivor) AS TEXT),
    updated_at = updated_at
WHERE key = 'default_library_id' AND (SELECT id FROM library_survivor) IS NOT NULL;

-- The default library setting is optional; point it at the survivor when it exists.
INSERT INTO server_settings (key, value, updated_at)
SELECT 'default_library_id', CAST(id AS TEXT), CAST(unixepoch('subsec') * 1000 AS INTEGER)
FROM library_survivor
WHERE id IS NOT NULL
ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at;

DROP TABLE library_survivor;

-- Invariant: at most one public library exists, it can never be deleted,
-- archived or turned into a personal shelf.
-- +goose StatementBegin
CREATE TRIGGER libraries_single_public_insert
BEFORE INSERT ON libraries
FOR EACH ROW WHEN NEW.kind = 'public'
    AND EXISTS (SELECT 1 FROM libraries WHERE kind = 'public')
BEGIN
    SELECT RAISE(ABORT, 'only one public library is allowed');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER libraries_single_public_update
BEFORE UPDATE OF kind ON libraries
FOR EACH ROW WHEN NEW.kind = 'public' AND OLD.kind <> 'public'
    AND EXISTS (SELECT 1 FROM libraries WHERE kind = 'public' AND id <> OLD.id)
BEGIN
    SELECT RAISE(ABORT, 'only one public library is allowed');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER libraries_public_no_delete
BEFORE DELETE ON libraries
FOR EACH ROW WHEN OLD.kind = 'public'
BEGIN
    SELECT RAISE(ABORT, 'the public library cannot be deleted');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER libraries_public_no_trash
BEFORE UPDATE OF deleted_at ON libraries
FOR EACH ROW WHEN OLD.kind = 'public' AND NEW.deleted_at IS NOT NULL AND OLD.deleted_at IS NULL
BEGIN
    SELECT RAISE(ABORT, 'the public library cannot be deleted');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER libraries_public_kind_update
BEFORE UPDATE OF kind ON libraries
FOR EACH ROW WHEN OLD.kind = 'public' AND NEW.kind <> 'public'
BEGIN
    SELECT RAISE(ABORT, 'the public library cannot change kind');
END;
-- +goose StatementEnd

-- +goose Down

DROP TRIGGER IF EXISTS libraries_public_kind_update;
DROP TRIGGER IF EXISTS libraries_public_no_trash;
DROP TRIGGER IF EXISTS libraries_public_no_delete;
DROP TRIGGER IF EXISTS libraries_single_public_update;
DROP TRIGGER IF EXISTS libraries_single_public_insert;

-- Data restoration is impossible by design.
