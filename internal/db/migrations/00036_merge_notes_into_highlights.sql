-- +goose Up
-- A highlight now carries its own comment body, so one annotation is one sync entity.
ALTER TABLE highlights ADD COLUMN body_md TEXT NOT NULL DEFAULT '';

-- A live note is the newest comment; it also owns the reader's sticky-note tint.
UPDATE highlights SET
    body_md = COALESCE((
        SELECT n.body_md FROM notes n
        WHERE n.highlight_id = highlights.id AND n.deleted_at IS NULL
        ORDER BY n.updated_at DESC, n.id DESC LIMIT 1
    ), ''),
    color = COALESCE((
        SELECT n.color FROM notes n
        WHERE n.highlight_id = highlights.id AND n.deleted_at IS NULL
        ORDER BY n.updated_at DESC, n.id DESC LIMIT 1
    ), color);

-- Comments tombstoned by the highlight cascade are recorded in the trash bridge;
-- independently deleted notes are absent from it and stay deleted. The fallback
-- keeps the highlight's own colour because a trashed comment owns no tint.
UPDATE highlights SET body_md = COALESCE((
    SELECT n.body_md FROM notes n
    JOIN trash_highlight_notes t ON t.note_id = n.id
    WHERE t.highlight_id = highlights.id AND n.highlight_id = highlights.id
    AND n.deleted_at IS NOT NULL AND n.purged = 0
    ORDER BY n.updated_at DESC, n.id DESC LIMIT 1
), body_md)
WHERE NOT EXISTS (
    SELECT 1 FROM notes n WHERE n.highlight_id = highlights.id AND n.deleted_at IS NULL
);

DROP TABLE highlights_fts;
CREATE VIRTUAL TABLE highlights_fts USING fts5 (
    text, body, user_id UNINDEXED, book_id UNINDEXED,
    content = '', contentless_delete = 1,
    tokenize = 'trigram remove_diacritics 1'
);
INSERT INTO highlights_fts (rowid, text, body, user_id, book_id)
SELECT seq, text, body_md, user_id, book_id FROM highlights WHERE deleted_at IS NULL;

DROP TABLE notes;
DROP TABLE notes_fts;
DROP TABLE trash_highlight_notes;

-- +goose Down
-- Comments on trashed highlights cannot return without resurrecting deleted text.
CREATE TEMP TABLE merge_notes_down_guard (n INTEGER CHECK (n = 0));
INSERT INTO merge_notes_down_guard
SELECT count(*) FROM highlights WHERE deleted_at IS NOT NULL AND body_md <> '';
DROP TABLE merge_notes_down_guard;

CREATE TABLE notes (
    seq          INTEGER PRIMARY KEY,
    id           TEXT    NOT NULL UNIQUE CHECK (length(id) = 36),
    user_id      INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    book_id      INTEGER NOT NULL REFERENCES books (id) ON DELETE CASCADE,
    highlight_id TEXT REFERENCES highlights (id) ON DELETE CASCADE,
    body_md      TEXT    NOT NULL DEFAULT '',
    color        TEXT    NOT NULL DEFAULT 'yellow' CHECK (length(color) BETWEEN 1 AND 32),
    created_at   INTEGER NOT NULL,
    updated_at   INTEGER NOT NULL,
    deleted_at   INTEGER,
    rev          INTEGER NOT NULL,
    purged       INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX notes_user_book ON notes (user_id, book_id) WHERE deleted_at IS NULL;
CREATE INDEX notes_highlight_id ON notes (highlight_id) WHERE highlight_id IS NOT NULL;
CREATE INDEX notes_user_rev ON notes (user_id, rev);

CREATE TABLE trash_highlight_notes (
    highlight_id TEXT NOT NULL REFERENCES highlights(id) ON DELETE CASCADE,
    note_id TEXT NOT NULL REFERENCES notes(id) ON DELETE CASCADE,
    deleted_rev INTEGER NOT NULL,
    PRIMARY KEY (highlight_id, note_id)
) WITHOUT ROWID;

-- Best effort: one note per merged highlight, with a generated UUIDv7-shaped ID.
INSERT INTO notes (id, user_id, book_id, highlight_id, body_md, color, created_at, updated_at, deleted_at, rev)
SELECT printf('%08x-%04x-7%03x-8%03x-%012x',
              random() & 4294967295, random() & 65535, random() & 4095,
              random() & 4095, random() & 281474976710655),
       h.user_id, h.book_id, h.id, h.body_md, h.color, h.created_at, h.updated_at, NULL, h.rev
FROM highlights h
WHERE h.body_md <> '';

DROP TABLE highlights_fts;
ALTER TABLE highlights DROP COLUMN body_md;
CREATE VIRTUAL TABLE highlights_fts USING fts5 (
    text, user_id UNINDEXED, book_id UNINDEXED,
    tokenize = 'trigram remove_diacritics 1'
);
INSERT INTO highlights_fts (rowid, text, user_id, book_id)
SELECT seq, text, user_id, book_id FROM highlights WHERE deleted_at IS NULL;

CREATE VIRTUAL TABLE notes_fts USING fts5 (
    body, highlight_text, user_id UNINDEXED, book_id UNINDEXED,
    tokenize = 'trigram remove_diacritics 1'
);
INSERT INTO notes_fts (rowid, body, highlight_text, user_id, book_id)
SELECT n.seq, n.body_md, COALESCE(h.text, ''), n.user_id, n.book_id
FROM notes n LEFT JOIN highlights h ON h.id = n.highlight_id;
