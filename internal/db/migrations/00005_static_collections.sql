-- Collections become manual-only: the automatic rule columns are dropped.
-- Before rebuilding `shelves` (DROP TABLE cascades into shelf_books), current
-- rule matches are snapshotted as manual members and all membership rows are
-- copied into a TEMP table without foreign keys.
--
-- +goose Up
DROP TABLE IF EXISTS shelf_books_backup;
CREATE TEMP TABLE shelf_books_backup AS
SELECT shelf_id, book_id, position, added_by, added_at FROM shelf_books;

-- Snapshot current rule matches for automatic collections as manual members.
-- The rule evaluation mirrors the retired ShelfAutomaticBooks query, scoped to
-- the collection owner as the viewer; books already present are kept as-is.
INSERT OR IGNORE INTO shelf_books (shelf_id, book_id, position, added_by, added_at)
WITH candidates AS (
    SELECT s.id, s.owner_id,
        CASE
            WHEN s.rule_groups <> '[]' THEN s.rule_groups
            WHEN s.rules IS NOT NULL THEN json_array(json_object('rules', json(s.rules)))
            ELSE '[]'
        END AS rule_json
    FROM shelves s
    WHERE s.kind = 'private'
    AND (s.mode = 'automatic' OR s.rule_groups <> '[]')
)
SELECT c.id, b.id,
    COALESCE((SELECT MAX(sb.position) FROM shelf_books sb WHERE sb.shelf_id = c.id), -1)
        + ROW_NUMBER() OVER (PARTITION BY c.id ORDER BY b.sort_title, b.id),
    c.owner_id,
    CAST(unixepoch('subsec') * 1000 AS INTEGER)
FROM candidates c
JOIN active_books b
    ON c.owner_id > 0
    AND (b.visibility = 'public' OR b.owner_id = c.owner_id OR b.visibility = 'library')
WHERE EXISTS (
    SELECT 1 FROM json_each(c.rule_json) g
    WHERE (CASE json_extract(g.value, '$.rules.match')
        WHEN 'all' THEN NOT EXISTS (
            SELECT 1 FROM json_each(g.value, '$.rules.conditions') c
            WHERE COALESCE(CASE json_extract(c.value, '$.field')
                WHEN 'title' THEN instr(lower(b.title), lower(json_extract(c.value, '$.value'))) > 0
                WHEN 'author_id' THEN EXISTS (SELECT 1 FROM book_authors ba
                    WHERE ba.book_id = b.id AND ba.author_id = json_extract(c.value, '$.value'))
                WHEN 'tag_id' THEN EXISTS (SELECT 1 FROM book_tags bt
                    WHERE bt.book_id = b.id AND bt.tag_id = json_extract(c.value, '$.value'))
                WHEN 'series_id' THEN b.series_id = json_extract(c.value, '$.value')
                WHEN 'language' THEN lower(b.language) = lower(json_extract(c.value, '$.value'))
                WHEN 'format' THEN EXISTS (SELECT 1 FROM book_files bf
                    WHERE bf.book_id = b.id AND bf.deleted_at IS NULL AND bf.format = json_extract(c.value, '$.value'))
                WHEN 'reading_status' THEN COALESCE((SELECT ub.status FROM user_books ub
                    WHERE ub.user_id = c.owner_id AND ub.book_id = b.id), 'unread') = json_extract(c.value, '$.value')
                ELSE 0 END, 0) != (CASE WHEN json_extract(c.value, '$.not') = 1 THEN 0 ELSE 1 END))
        WHEN 'any' THEN EXISTS (
            SELECT 1 FROM json_each(g.value, '$.rules.conditions') c
            WHERE COALESCE(CASE json_extract(c.value, '$.field')
                WHEN 'title' THEN instr(lower(b.title), lower(json_extract(c.value, '$.value'))) > 0
                WHEN 'author_id' THEN EXISTS (SELECT 1 FROM book_authors ba
                    WHERE ba.book_id = b.id AND ba.author_id = json_extract(c.value, '$.value'))
                WHEN 'tag_id' THEN EXISTS (SELECT 1 FROM book_tags bt
                    WHERE bt.book_id = b.id AND bt.tag_id = json_extract(c.value, '$.value'))
                WHEN 'series_id' THEN b.series_id = json_extract(c.value, '$.value')
                WHEN 'language' THEN lower(b.language) = lower(json_extract(c.value, '$.value'))
                WHEN 'format' THEN EXISTS (SELECT 1 FROM book_files bf
                    WHERE bf.book_id = b.id AND bf.deleted_at IS NULL AND bf.format = json_extract(c.value, '$.value'))
                WHEN 'reading_status' THEN COALESCE((SELECT ub.status FROM user_books ub
                    WHERE ub.user_id = c.owner_id AND ub.book_id = b.id), 'unread') = json_extract(c.value, '$.value')
                ELSE 0 END, 0) = (CASE WHEN json_extract(c.value, '$.not') = 1 THEN 0 ELSE 1 END))
        ELSE 0 END) = 1
);

-- Carry the newly snapshotted rows into the backup as well; the table rebuilt
-- below drops every shelf_books row through the foreign-key cascade.
INSERT INTO shelf_books_backup (shelf_id, book_id, position, added_by, added_at)
SELECT sb.shelf_id, sb.book_id, sb.position, sb.added_by, sb.added_at
FROM shelf_books sb
WHERE NOT EXISTS (
    SELECT 1 FROM shelf_books_backup x
    WHERE x.shelf_id = sb.shelf_id AND x.book_id = sb.book_id
);

CREATE TABLE shelves_new (
    id          INTEGER PRIMARY KEY,
    kind        TEXT    NOT NULL DEFAULT 'private' CHECK (kind = 'private'),
    owner_id    INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name        TEXT    NOT NULL,
    description TEXT,
    created_by  INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL,
    system_key  TEXT    CHECK (system_key IS NULL OR system_key = 'favorites'),
    icon        TEXT    NOT NULL DEFAULT '' CHECK (length(icon) <= 64)
);
INSERT INTO shelves_new (id, kind, owner_id, name, description, created_by, created_at, updated_at, system_key, icon)
SELECT id, kind, owner_id, name, description, created_by, created_at, updated_at, system_key, icon
FROM shelves;
DROP TABLE shelves;
ALTER TABLE shelves_new RENAME TO shelves;
CREATE UNIQUE INDEX shelves_private_name ON shelves (owner_id, name COLLATE NOCASE)
    WHERE kind = 'private' AND system_key IS NULL;
CREATE UNIQUE INDEX shelves_system_key ON shelves (owner_id, system_key) WHERE system_key IS NOT NULL;

INSERT INTO shelf_books (shelf_id, book_id, position, added_by, added_at)
SELECT shelf_id, book_id, position, added_by, added_at FROM shelf_books_backup;
DROP TABLE shelf_books_backup;

-- +goose Down
-- Rule columns are restored with their defaults. The former rule definitions
-- cannot be reconstructed from manual members, so every collection comes back
-- as manual with no rules.
DROP TABLE IF EXISTS shelf_books_backup;
CREATE TEMP TABLE shelf_books_backup AS
SELECT shelf_id, book_id, position, added_by, added_at FROM shelf_books;

CREATE TABLE shelves_new (
    id          INTEGER PRIMARY KEY,
    kind        TEXT    NOT NULL DEFAULT 'private' CHECK (kind = 'private'),
    owner_id    INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name        TEXT    NOT NULL,
    description TEXT,
    created_by  INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL,
    mode        TEXT    NOT NULL DEFAULT 'manual' CHECK (mode IN ('manual', 'automatic')),
    system_key  TEXT    CHECK (system_key IS NULL OR (system_key = 'favorites' AND mode = 'manual')),
    rules       TEXT    CHECK ((rules IS NOT NULL) = (mode = 'automatic')
        AND (rules IS NULL OR json_valid(rules))),
    rule_groups TEXT    NOT NULL DEFAULT '[]'
        CHECK (json_valid(rule_groups) AND json_type(rule_groups) = 'array'),
    icon        TEXT    NOT NULL DEFAULT '' CHECK (length(icon) <= 64)
);
INSERT INTO shelves_new (id, kind, owner_id, name, description, created_by, created_at, updated_at,
    mode, system_key, rules, rule_groups, icon)
SELECT id, kind, owner_id, name, description, created_by, created_at, updated_at,
    'manual', system_key, NULL, '[]', icon
FROM shelves;
DROP TABLE shelves;
ALTER TABLE shelves_new RENAME TO shelves;
CREATE UNIQUE INDEX shelves_private_name ON shelves (owner_id, name COLLATE NOCASE)
    WHERE kind = 'private' AND system_key IS NULL;
CREATE UNIQUE INDEX shelves_system_key ON shelves (owner_id, system_key) WHERE system_key IS NOT NULL;

INSERT INTO shelf_books (shelf_id, book_id, position, added_by, added_at)
SELECT shelf_id, book_id, position, added_by, added_at FROM shelf_books_backup;
DROP TABLE shelf_books_backup;
