-- +goose Up
-- One row per distinct word or phrase the viewer looked up in a book.
-- Dictionary snapshots from every language pair/source live in the child table.
CREATE TABLE dictionary_words (
    id             INTEGER PRIMARY KEY,
    user_id        INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    book_id        INTEGER NOT NULL REFERENCES books (id) ON DELETE CASCADE,
    text           TEXT    NOT NULL CHECK (length(trim(text)) BETWEEN 1 AND 64),
    text_key       TEXT    NOT NULL CHECK (length(text_key) BETWEEN 1 AND 256),
    kind           TEXT    NOT NULL CHECK (kind IN ('word', 'phrase')),
    lookup_count   INTEGER NOT NULL DEFAULT 1 CHECK (lookup_count > 0),
    status         TEXT    NOT NULL CHECK (status IN ('ok', 'no_result')),
    book_file_id   INTEGER REFERENCES book_files (id) ON DELETE SET NULL,
    locator        TEXT    NOT NULL DEFAULT '{}' CHECK (json_valid(locator)),
    fraction       REAL    NOT NULL DEFAULT 0 CHECK (fraction >= 0 AND fraction <= 1),
    chapter        TEXT    NOT NULL DEFAULT '' CHECK (length(chapter) <= 2000),
    first_looked_at INTEGER NOT NULL,
    last_looked_at  INTEGER NOT NULL,
    updated_at      INTEGER NOT NULL,
    UNIQUE (user_id, book_id, text_key)
);
CREATE INDEX dictionary_words_book_last ON dictionary_words (user_id, book_id, last_looked_at DESC, id DESC);

CREATE TABLE dictionary_word_entries (
    id                 INTEGER PRIMARY KEY,
    word_id            INTEGER NOT NULL REFERENCES dictionary_words (id) ON DELETE CASCADE,
    entry_key          TEXT    NOT NULL CHECK (length(entry_key) = 64),
    from_lang          TEXT    NOT NULL CHECK (from_lang IN ('en', 'zh', 'ja')),
    to_lang            TEXT    NOT NULL CHECK (to_lang IN ('en', 'zh', 'ja')),
    source             TEXT    NOT NULL CHECK (length(source) BETWEEN 1 AND 200),
    source_name        TEXT    NOT NULL CHECK (length(source_name) <= 1000),
    headword           TEXT    NOT NULL CHECK (length(headword) BETWEEN 1 AND 2000),
    reading            TEXT    NOT NULL DEFAULT '' CHECK (length(reading) <= 2000),
    part_of_speech     TEXT    NOT NULL DEFAULT '' CHECK (length(part_of_speech) <= 1000),
    definitions        TEXT    NOT NULL CHECK (json_valid(definitions)),
    hidden_definitions TEXT    NOT NULL DEFAULT '[]' CHECK (json_valid(hidden_definitions)),
    audio_url          TEXT    NOT NULL DEFAULT '' CHECK (length(audio_url) <= 2000),
    match_kind         TEXT    NOT NULL CHECK (match_kind IN ('exact', 'lemma', 'prefix')),
    last_seen_at       INTEGER NOT NULL,
    UNIQUE (word_id, entry_key)
);
CREATE INDEX dictionary_word_entries_word ON dictionary_word_entries (word_id, from_lang, to_lang, source, headword, id);

-- +goose Down
DROP TABLE dictionary_word_entries;
DROP TABLE dictionary_words;
