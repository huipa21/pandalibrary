-- +goose Up

-- Library membership roles. Existing grants become readers; public-library
-- owners are intentionally not backfilled (ownerless libraries stay admin-managed).
ALTER TABLE library_access ADD COLUMN role TEXT NOT NULL DEFAULT 'reader'
    CHECK (role IN ('owner', 'editor', 'reader'));

-- At most one owner per library. Admin is an implicit owner and has no row.
CREATE UNIQUE INDEX library_access_one_owner ON library_access (library_id)
    WHERE role = 'owner';

-- Personal libraries: exactly one per user, always private to that user.
ALTER TABLE libraries ADD COLUMN kind TEXT NOT NULL DEFAULT 'public'
    CHECK (kind IN ('public', 'personal'));
ALTER TABLE libraries ADD COLUMN personal_owner_id INTEGER REFERENCES users (id) ON DELETE SET NULL;

CREATE UNIQUE INDEX libraries_personal_owner ON libraries (personal_owner_id)
    WHERE personal_owner_id IS NOT NULL;

-- A personal library has an owner and a public library does not.
-- +goose StatementBegin
CREATE TRIGGER libraries_personal_owner_insert
BEFORE INSERT ON libraries
FOR EACH ROW WHEN (NEW.kind = 'personal') <> (NEW.personal_owner_id IS NOT NULL)
BEGIN
    SELECT RAISE(ABORT, 'personal library owner constraint failed');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER libraries_personal_owner_update
BEFORE UPDATE OF kind, personal_owner_id ON libraries
FOR EACH ROW WHEN (NEW.kind = 'personal') <> (NEW.personal_owner_id IS NOT NULL)
    -- Tolerate the FK's ON DELETE SET NULL when the owning account is deleted.
    AND NOT (NEW.kind = 'personal'
        AND NEW.personal_owner_id IS NULL
        AND OLD.personal_owner_id IS NOT NULL
        AND NOT EXISTS (SELECT 1 FROM users WHERE id = OLD.personal_owner_id))
BEGIN
    SELECT RAISE(ABORT, 'personal library owner constraint failed');
END;
-- +goose StatementEnd

-- Provision one personal library per existing user. The internal name/slug are
-- deterministic because libraries.name and libraries.slug are globally unique.
INSERT INTO libraries (name, slug, kind, personal_owner_id, icon, created_at, updated_at)
SELECT 'Private Shelf ' || u.id,
       'personal-' || u.id,
       'personal',
       u.id,
       '',
       CAST((julianday('now') - 2440587.5) * 86400000 AS INTEGER),
       CAST((julianday('now') - 2440587.5) * 86400000 AS INTEGER)
FROM users u
WHERE u.id > 0
ORDER BY u.id
-- Re-running after a schema-only Down finds the previous personal library rows
-- still present as public libraries; restore their identity instead of failing.
ON CONFLICT (slug) DO UPDATE SET
    kind = 'personal',
    personal_owner_id = excluded.personal_owner_id;

INSERT INTO library_access (library_id, user_id, granted_at, role)
SELECT l.id,
       l.personal_owner_id,
       CAST((julianday('now') - 2440587.5) * 86400000 AS INTEGER),
       'owner'
FROM libraries l
WHERE l.kind = 'personal' AND l.personal_owner_id IS NOT NULL
ON CONFLICT (library_id, user_id) DO UPDATE SET role = 'owner';

-- Move owned private books into their owner's personal library. Hidden rows for
-- these books are kept because the destination library is personal.
UPDATE books
SET library_id = (
    SELECT l.id FROM libraries l
    WHERE l.kind = 'personal' AND l.personal_owner_id = books.owner_id
)
WHERE visibility = 'private'
  AND owner_id IS NOT NULL
  AND EXISTS (
      SELECT 1 FROM libraries l
      WHERE l.kind = 'personal' AND l.personal_owner_id = books.owner_id
  );

-- Private books without an owner can never be reached; remove them and let the
-- dependent rows cascade.
DELETE FROM books WHERE visibility = 'private' AND owner_id IS NULL;

-- Hidden rows only matter for books still in public libraries; personal-library
-- hidden rows were kept above.
DELETE FROM book_hidden
WHERE book_id IN (
    SELECT b.id FROM books b JOIN libraries l ON l.id = b.library_id
    WHERE l.kind = 'public'
);

-- New API "public" is represented internally as 'library' (members/admin only).
-- Keep the existing visibility predicates unchanged.
UPDATE books SET visibility = 'library' WHERE visibility = 'public';
UPDATE bookheap_items SET visibility = 'library' WHERE visibility = 'public';

-- Shared collections are superseded; shelf_books cascades. The kind column stays.
DELETE FROM shelves WHERE kind = 'shared';

-- Uploader scoping for later bookheap lanes.
CREATE INDEX bookheap_items_added_by ON bookheap_items (added_by, created_at, id);

-- Session-level private-shelf unlock; re-entry uses the account password.
ALTER TABLE sessions ADD COLUMN private_shelf_unlocked INTEGER NOT NULL DEFAULT 0
    CHECK (private_shelf_unlocked IN (0, 1));

-- +goose Down

-- Data migrations above (moved/deleted books, deleted hidden rows and shared
-- shelves, rewritten visibility) are irreversible. This Down only restores the
-- previous schema, for development databases.
DROP TRIGGER libraries_personal_owner_update;
DROP TRIGGER libraries_personal_owner_insert;
DROP INDEX libraries_personal_owner;
DROP INDEX bookheap_items_added_by;
DROP INDEX library_access_one_owner;
ALTER TABLE sessions DROP COLUMN private_shelf_unlocked;
ALTER TABLE libraries DROP COLUMN personal_owner_id;
ALTER TABLE libraries DROP COLUMN kind;
ALTER TABLE library_access DROP COLUMN role;
