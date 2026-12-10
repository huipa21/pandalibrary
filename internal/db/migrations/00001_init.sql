-- PandaLibrary baseline schema.
-- Migrations are immutable once merged; change the schema by adding a new migration
-- (see docs/architecture/migrations.md).
-- Conventions: see docs/architecture/database.md (timestamps = INTEGER unix milliseconds UTC,
-- booleans = INTEGER 0/1, JSON = TEXT checked with json_valid).
--
-- Model: exactly one public library (kind = 'public') seeded below, plus one
-- personal library per account (kind = 'personal', personal_owner_id = owner).
-- Collections live on `shelves` (kind = 'private'). There are no membership roles.

-- +goose Up

-- ---------------------------------------------------------------------------
-- Users & authentication
-- ---------------------------------------------------------------------------

CREATE TABLE users (
    id            INTEGER PRIMARY KEY,
    username      TEXT    NOT NULL COLLATE NOCASE UNIQUE CHECK (length(username) BETWEEN 1 AND 64),
    display_name  TEXT    NOT NULL DEFAULT '',
    password_hash TEXT    NOT NULL,                       -- argon2id PHC string
    role          TEXT    NOT NULL DEFAULT 'user' CHECK (role IN ('admin', 'user')),
    locale        TEXT    NOT NULL DEFAULT 'en',          -- UI language: 'en' | 'zh'
    disabled      INTEGER NOT NULL DEFAULT 0 CHECK (disabled IN (0, 1)),
    created_at    INTEGER NOT NULL,
    updated_at    INTEGER NOT NULL,
    email         TEXT    NOT NULL DEFAULT '' CHECK (length(email) <= 254),
    must_change_password INTEGER NOT NULL DEFAULT 0 CHECK (must_change_password IN (0, 1))
);

-- Browser login sessions. Only sha256(token) is stored; the raw token lives in the cookie.
CREATE TABLE sessions (
    token_hash   BLOB    PRIMARY KEY CHECK (length(token_hash) = 32),
    user_id      INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at   INTEGER NOT NULL,
    expires_at   INTEGER NOT NULL,
    last_seen_at INTEGER NOT NULL,
    user_agent   TEXT    NOT NULL DEFAULT '',
    ip           TEXT    NOT NULL DEFAULT '',
    private_shelf_unlocked INTEGER NOT NULL DEFAULT 0 CHECK (private_shelf_unlocked IN (0, 1))
) WITHOUT ROWID;
CREATE INDEX sessions_user_id ON sessions (user_id);
CREATE INDEX sessions_expires_at ON sessions (expires_at);

-- Per-device credentials for OPDS (HTTP Basic) and KOReader sync.
-- Secrets are server-generated (>= 80 bits), so a fast hash is sufficient:
--   opds:   secret_hash = sha256(secret)
--   kosync: secret_hash = sha256(lower(hex(md5(secret))))   (KOReader sends md5(password))
CREATE TABLE app_passwords (
    id           INTEGER PRIMARY KEY,
    user_id      INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind         TEXT    NOT NULL CHECK (kind IN ('opds', 'kosync')),
    label        TEXT    NOT NULL,
    secret_hash  BLOB    NOT NULL UNIQUE CHECK (length(secret_hash) = 32),
    created_at   INTEGER NOT NULL,
    last_used_at INTEGER
);
CREATE INDEX app_passwords_user_kind ON app_passwords (user_id, kind);

-- ---------------------------------------------------------------------------
-- Server configuration
-- ---------------------------------------------------------------------------

CREATE TABLE server_settings (
    key        TEXT    PRIMARY KEY,
    value      TEXT    NOT NULL CHECK (json_valid(value)),
    updated_at INTEGER NOT NULL
) WITHOUT ROWID;

CREATE TABLE metadata_providers (
    provider   TEXT    PRIMARY KEY CHECK (provider IN (
        'openlibrary', 'googlebooks', 'neodb', 'hardcover', 'crossref', 'openbd', 'douban', 'amazon', 'goodreads'
    )),
    enabled    INTEGER NOT NULL CHECK (enabled IN (0, 1)),
    api_token  TEXT,                                       -- write-only via API; required for neodb/hardcover
    base_url   TEXT,                                       -- override, e.g. a self-chosen NeoDB instance
    priority   INTEGER NOT NULL,                           -- lower = shown first
    updated_at INTEGER NOT NULL,
    CHECK (enabled = 0 OR provider IN (
        'openlibrary', 'googlebooks', 'crossref', 'openbd', 'douban', 'amazon', 'goodreads'
    ) OR api_token IS NOT NULL)
) WITHOUT ROWID;

INSERT INTO metadata_providers (provider, enabled, api_token, base_url, priority, updated_at) VALUES
    ('openlibrary', 1, NULL, NULL, 10, CAST(unixepoch('subsec') * 1000 AS INTEGER)),
    ('googlebooks', 1, NULL, NULL, 20, CAST(unixepoch('subsec') * 1000 AS INTEGER)),
    ('neodb',       0, NULL, NULL, 30, CAST(unixepoch('subsec') * 1000 AS INTEGER)),
    ('hardcover',   0, NULL, NULL, 40, CAST(unixepoch('subsec') * 1000 AS INTEGER)),
    ('crossref',    0, NULL, NULL, 50, CAST(unixepoch('subsec') * 1000 AS INTEGER)),
    ('openbd',      0, NULL, NULL, 60, CAST(unixepoch('subsec') * 1000 AS INTEGER)),
    ('douban',      0, NULL, NULL, 70, CAST(unixepoch('subsec') * 1000 AS INTEGER)),
    ('amazon',      1, NULL, NULL,  5, CAST(unixepoch('subsec') * 1000 AS INTEGER)),
    ('goodreads',   1, NULL, NULL, 15, CAST(unixepoch('subsec') * 1000 AS INTEGER));

CREATE TABLE dictionary_providers (
    id         INTEGER PRIMARY KEY,
    kind       TEXT    NOT NULL CHECK (length(kind) BETWEEN 1 AND 64),
    name       TEXT    NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
    base_url   TEXT,
    api_key    TEXT,
    enabled    INTEGER NOT NULL CHECK (enabled IN (0, 1)),
    verified   INTEGER NOT NULL DEFAULT 0 CHECK (verified IN (0, 1)),
    priority   INTEGER NOT NULL,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);
CREATE UNIQUE INDEX dictionary_providers_preset ON dictionary_providers(kind) WHERE kind <> 'custom';

INSERT INTO dictionary_providers (kind, name, base_url, api_key, enabled, verified, priority, created_at, updated_at) VALUES
    ('mw-collegiate', 'Merriam-Webster''s Collegiate Dictionary', NULL, NULL, 0, 0, 10,
     CAST(unixepoch('subsec') * 1000 AS INTEGER), CAST(unixepoch('subsec') * 1000 AS INTEGER)),
    ('mw-thesaurus', 'Merriam-Webster''s Collegiate Thesaurus', NULL, NULL, 0, 0, 20,
     CAST(unixepoch('subsec') * 1000 AS INTEGER), CAST(unixepoch('subsec') * 1000 AS INTEGER));

-- ---------------------------------------------------------------------------
-- Libraries
-- ---------------------------------------------------------------------------

-- Exactly one public library (seeded below) plus one personal library per account.
-- Public libraries are readable by every signed-in user; personal libraries are
-- visible only to their owner.
CREATE TABLE libraries (
    id                INTEGER PRIMARY KEY,
    name              TEXT    NOT NULL COLLATE NOCASE UNIQUE,
    slug              TEXT    NOT NULL UNIQUE CHECK (slug GLOB '[a-z0-9]*' AND slug NOT GLOB '*[^a-z0-9-]*'),
    created_at        INTEGER NOT NULL,
    updated_at        INTEGER NOT NULL,
    icon              TEXT    NOT NULL DEFAULT '' CHECK (length(icon) <= 64),
    deleted_at        INTEGER,
    kind              TEXT    NOT NULL DEFAULT 'public' CHECK (kind IN ('public', 'personal')),
    personal_owner_id INTEGER REFERENCES users (id) ON DELETE SET NULL
);
CREATE UNIQUE INDEX libraries_personal_owner ON libraries (personal_owner_id)
    WHERE personal_owner_id IS NOT NULL;

-- ---------------------------------------------------------------------------
-- Catalog
-- ---------------------------------------------------------------------------

CREATE TABLE authors (
    id         INTEGER PRIMARY KEY,
    name       TEXT    NOT NULL COLLATE NOCASE UNIQUE,
    sort_name  TEXT    NOT NULL,
    created_at INTEGER NOT NULL
);

CREATE TABLE series (
    id          INTEGER PRIMARY KEY,
    name        TEXT    NOT NULL COLLATE NOCASE UNIQUE,
    description TEXT,
    created_at  INTEGER NOT NULL
);

CREATE TABLE tags (
    id         INTEGER PRIMARY KEY,
    name       TEXT    NOT NULL COLLATE NOCASE UNIQUE,
    created_at INTEGER NOT NULL
);

CREATE TABLE books (
    id             INTEGER PRIMARY KEY,
    library_id     INTEGER NOT NULL REFERENCES libraries (id) ON DELETE RESTRICT,
    title          TEXT    NOT NULL,
    sort_title     TEXT    NOT NULL,
    subtitle       TEXT,
    description    TEXT,                                   -- may contain HTML; sanitized on render
    language       TEXT,                                   -- BCP 47, e.g. 'zh-Hans', 'en'
    publisher      TEXT,
    published_date TEXT CHECK (published_date IS NULL OR published_date GLOB '[0-9][0-9][0-9][0-9]*'),
    page_count     INTEGER CHECK (page_count IS NULL OR page_count > 0),
    series_id      INTEGER REFERENCES series (id) ON DELETE SET NULL,
    series_index   REAL CHECK (series_index IS NULL OR series_index >= 0),  -- decimal, e.g. 1.5
    cover_sha256   TEXT CHECK (cover_sha256 IS NULL OR length(cover_sha256) = 64),
    cover_source   TEXT,                                   -- 'file' | 'pdfjs' | 'upload' | provider name
    added_by       INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at     INTEGER NOT NULL,
    updated_at     INTEGER NOT NULL,
    owner_id       INTEGER REFERENCES users (id) ON DELETE SET NULL,
    visibility     TEXT    NOT NULL DEFAULT 'library' CHECK (visibility IN ('public', 'private', 'library')),
    age_rating     INTEGER CHECK (age_rating IS NULL OR age_rating BETWEEN 0 AND 21),
    content_rating TEXT    CHECK (content_rating IS NULL OR content_rating IN ('everyone', 'teen', 'mature', 'adult')),
    series_total   INTEGER CHECK (series_total IS NULL OR series_total >= 1),
    deleted_at     INTEGER
);
CREATE INDEX books_library_sort_title ON books (library_id, sort_title);
CREATE INDEX books_library_created_at ON books (library_id, created_at);
CREATE INDEX books_series ON books (series_id, series_index) WHERE series_id IS NOT NULL;
CREATE INDEX idx_books_owner ON books(owner_id);

CREATE TABLE book_authors (
    book_id   INTEGER NOT NULL REFERENCES books (id) ON DELETE CASCADE,
    author_id INTEGER NOT NULL REFERENCES authors (id) ON DELETE RESTRICT,
    role      TEXT    NOT NULL DEFAULT 'author' CHECK (role IN ('author', 'translator', 'editor', 'illustrator')),
    position  INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (book_id, author_id, role)
) WITHOUT ROWID;
CREATE INDEX book_authors_author_id ON book_authors (author_id, book_id);

CREATE TABLE book_tags (
    book_id INTEGER NOT NULL REFERENCES books (id) ON DELETE CASCADE,
    tag_id  INTEGER NOT NULL REFERENCES tags (id) ON DELETE CASCADE,
    PRIMARY KEY (book_id, tag_id)
) WITHOUT ROWID;
CREATE INDEX book_tags_tag_id ON book_tags (tag_id, book_id);

CREATE TABLE book_identifiers (
    book_id INTEGER NOT NULL REFERENCES books (id) ON DELETE CASCADE,
    scheme  TEXT    NOT NULL CHECK (scheme IN ('isbn13', 'isbn10', 'asin', 'doi', 'uuid',
                                               'openlibrary', 'googlebooks', 'neodb', 'hardcover', 'douban',
                                               'goodreads')),
    value   TEXT    NOT NULL,
    PRIMARY KEY (book_id, scheme, value)
) WITHOUT ROWID;
CREATE INDEX book_identifiers_lookup ON book_identifiers (scheme, value);

-- Which source each edited field was taken from (per-field merge in the edit UI).
CREATE TABLE book_field_sources (
    book_id      INTEGER NOT NULL REFERENCES books (id) ON DELETE CASCADE,
    field        TEXT    NOT NULL CHECK (field IN ('title', 'subtitle', 'authors', 'description', 'language',
                                                   'publisher', 'published_date', 'page_count', 'series',
                                                   'tags', 'genres', 'moods', 'age_rating', 'content_rating',
                                                   'ratings', 'identifiers', 'cover')),
    source       TEXT    NOT NULL,                         -- 'file' | 'manual' | provider name
    source_ref   TEXT,                                     -- provider's record id
    chosen_by    INTEGER REFERENCES users (id) ON DELETE SET NULL,
    chosen_at    INTEGER NOT NULL,
    PRIMARY KEY (book_id, field)
) WITHOUT ROWID;

-- One row per physical file. Content-addressed: stored at files/<sha[0:2]>/<sha>.<format>.
-- (book_id, sha256) is unique => duplicate uploads are detected before insert.
CREATE TABLE book_files (
    id                INTEGER PRIMARY KEY,
    book_id           INTEGER NOT NULL REFERENCES books (id) ON DELETE CASCADE,
    sha256            TEXT    NOT NULL CHECK (length(sha256) = 64),
    format            TEXT    NOT NULL CHECK (format IN ('epub', 'pdf', 'mobi', 'azw3', 'fb2', 'fbz', 'cbz')),
    size_bytes        INTEGER NOT NULL CHECK (size_bytes > 0),
    original_filename TEXT    NOT NULL,
    koreader_md5      TEXT    CHECK (koreader_md5 IS NULL OR length(koreader_md5) = 32),  -- KOReader partial MD5
    created_at        INTEGER NOT NULL,
    is_default        INTEGER NOT NULL DEFAULT 0 CHECK (is_default IN (0, 1)),
    deleted_at        INTEGER,
    UNIQUE (book_id, sha256)
);
CREATE INDEX book_files_book_id ON book_files (book_id);
CREATE INDEX book_files_sha256 ON book_files (sha256);
CREATE INDEX book_files_koreader_md5 ON book_files (koreader_md5) WHERE koreader_md5 IS NOT NULL;
CREATE UNIQUE INDEX book_files_default ON book_files (book_id) WHERE is_default = 1;
CREATE INDEX book_files_book_active ON book_files (book_id) WHERE deleted_at IS NULL;

-- Per-user hide list (e.g. a child account), managed by admins.
CREATE TABLE book_hidden (
    user_id    INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    book_id    INTEGER NOT NULL REFERENCES books (id) ON DELETE CASCADE,
    hidden_by  INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at INTEGER NOT NULL,
    PRIMARY KEY (user_id, book_id)
) WITHOUT ROWID;
CREATE INDEX book_hidden_book_id ON book_hidden (book_id);

CREATE TABLE book_terms (
    book_id  INTEGER NOT NULL REFERENCES books (id) ON DELETE CASCADE,
    kind     TEXT    NOT NULL CHECK (kind IN ('genre', 'mood')),
    name     TEXT    NOT NULL COLLATE NOCASE,
    position INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (book_id, kind, name)
) WITHOUT ROWID;

CREATE TABLE book_ratings (
    book_id      INTEGER NOT NULL REFERENCES books (id) ON DELETE CASCADE,
    provider     TEXT    NOT NULL,
    rating       REAL    CHECK (rating IS NULL OR (rating >= 0 AND rating <= 5)),
    rating_count INTEGER CHECK (rating_count IS NULL OR rating_count >= 0),
    PRIMARY KEY (book_id, provider)
) WITHOUT ROWID;

-- ---------------------------------------------------------------------------
-- Shelves (collections)
-- ---------------------------------------------------------------------------

CREATE TABLE shelves (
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
CREATE UNIQUE INDEX shelves_private_name ON shelves (owner_id, name COLLATE NOCASE)
    WHERE kind = 'private' AND system_key IS NULL;
CREATE UNIQUE INDEX shelves_system_key ON shelves (owner_id, system_key) WHERE system_key IS NOT NULL;

CREATE TABLE shelf_books (
    shelf_id INTEGER NOT NULL REFERENCES shelves (id) ON DELETE CASCADE,
    book_id  INTEGER NOT NULL REFERENCES books (id) ON DELETE CASCADE,
    position INTEGER NOT NULL DEFAULT 0,
    added_by INTEGER REFERENCES users (id) ON DELETE SET NULL,
    added_at INTEGER NOT NULL,
    PRIMARY KEY (shelf_id, book_id)
) WITHOUT ROWID;
CREATE INDEX shelf_books_book_id ON shelf_books (book_id);

-- ---------------------------------------------------------------------------
-- Per-user reading data (synced; last-write-wins on updated_at)
-- ---------------------------------------------------------------------------

-- Global monotonic change counter. Every synced write takes the next value as its `rev`;
-- clients pull "everything for me with rev > cursor".
CREATE TABLE sync_counter (
    id    INTEGER PRIMARY KEY CHECK (id = 1),
    value INTEGER NOT NULL
);
INSERT INTO sync_counter (id, value) VALUES (1, 0);

CREATE TABLE user_books (
    user_id       INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    book_id       INTEGER NOT NULL REFERENCES books (id) ON DELETE CASCADE,
    status        TEXT    NOT NULL DEFAULT 'unread'
                  CHECK (status IN ('unread', 'want_to_read', 'reading', 'on_hold', 'rereading', 'finished', 'skimmed', 'abandoned')),
    rating        INTEGER CHECK (rating IS NULL OR rating BETWEEN 1 AND 10),  -- half-stars: 7 = 3.5 stars
    started_at    INTEGER,
    finished_at   INTEGER,
    updated_at    INTEGER NOT NULL,                          -- LWW clock (client time, clamped)
    rev           INTEGER NOT NULL,
    reading_cycle INTEGER NOT NULL DEFAULT 1,
    PRIMARY KEY (user_id, book_id)
) WITHOUT ROWID;
CREATE INDEX user_books_user_rev ON user_books (user_id, rev);
CREATE INDEX user_books_user_status ON user_books (user_id, status);

-- Latest position per user+book across all devices (web and KOReader).
-- locator is only meaningful for book_file_id; other formats/devices fall back to percentage.
--   web EPUB-like: {"cfi": "...", "spine": 11}
--   web PDF:       {"page": 42}
--   koreader:      {"xpointer": "/body/DocFragment[12]/..."} or {"page": 42}
CREATE TABLE reading_progress (
    user_id      INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    book_id      INTEGER NOT NULL REFERENCES books (id) ON DELETE CASCADE,
    book_file_id INTEGER REFERENCES book_files (id) ON DELETE SET NULL,
    source       TEXT    NOT NULL CHECK (source IN ('web', 'koreader')),
    locator      TEXT CHECK (locator IS NULL OR json_valid(locator)),
    percentage   REAL    NOT NULL CHECK (percentage BETWEEN 0 AND 1),
    device       TEXT    NOT NULL DEFAULT '',
    device_id    TEXT    NOT NULL DEFAULT '',
    updated_at   INTEGER NOT NULL,
    rev          INTEGER NOT NULL,
    PRIMARY KEY (user_id, book_id)
) WITHOUT ROWID;
CREATE INDEX reading_progress_user_rev ON reading_progress (user_id, rev);
CREATE INDEX reading_progress_user_updated ON reading_progress (user_id, updated_at DESC);

-- Raw KOReader sync records, keyed exactly as KOReader keys them (document digest).
-- Kept so KOReader<->KOReader sync round-trips byte-for-byte, and so unknown documents
-- (digest not in book_files) still sync like a plain kosync server.
CREATE TABLE kosync_progress (
    user_id    INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    document   TEXT    NOT NULL CHECK (length(document) BETWEEN 1 AND 64),
    progress   TEXT    NOT NULL,
    percentage REAL    NOT NULL,
    device     TEXT    NOT NULL DEFAULT '',
    device_id  TEXT    NOT NULL DEFAULT '',
    updated_at INTEGER NOT NULL,
    PRIMARY KEY (user_id, document)
) WITHOUT ROWID;

-- Client-created entities use a client-generated UUIDv7 `id` so offline creates are idempotent.
-- `seq` is a stable integer rowid for FTS external content.
CREATE TABLE highlights (
    seq          INTEGER PRIMARY KEY,
    id           TEXT    NOT NULL UNIQUE CHECK (length(id) = 36),
    user_id      INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    book_id      INTEGER NOT NULL REFERENCES books (id) ON DELETE CASCADE,
    book_file_id INTEGER REFERENCES book_files (id) ON DELETE SET NULL,
    locator      TEXT    NOT NULL CHECK (json_valid(locator)),   -- {"cfi": ...} or {"page": n, "rects": [...]}
    position     REAL    NOT NULL DEFAULT 0 CHECK (position BETWEEN 0 AND 1),  -- book fraction, for ordering
    text         TEXT    NOT NULL DEFAULT '',
    color        TEXT    NOT NULL DEFAULT 'yellow',
    chapter      TEXT,
    created_at   INTEGER NOT NULL,
    updated_at   INTEGER NOT NULL,
    deleted_at   INTEGER,                                       -- tombstone for sync
    rev          INTEGER NOT NULL,
    style        TEXT    NOT NULL DEFAULT 'highlight' CHECK (style IN ('highlight', 'underline', 'strikeout')),
    purged       INTEGER NOT NULL DEFAULT 0,
    body_md      TEXT    NOT NULL DEFAULT ''                    -- inline comment body
);
CREATE INDEX highlights_user_book ON highlights (user_id, book_id, position) WHERE deleted_at IS NULL;
CREATE INDEX highlights_user_rev ON highlights (user_id, rev);

-- Synced reader/UI preferences. key examples: 'reader.epub', 'reader.pdf', 'reader.book.123', 'ui'.
CREATE TABLE user_settings (
    user_id    INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    key        TEXT    NOT NULL,
    value      TEXT    NOT NULL CHECK (json_valid(value)),
    updated_at INTEGER NOT NULL,
    rev        INTEGER NOT NULL,
    PRIMARY KEY (user_id, key)
) WITHOUT ROWID;
CREATE INDEX user_settings_user_rev ON user_settings (user_id, rev);

-- Append-only reading sessions for statistics (upload-only from clients; INSERT OR IGNORE on id).
CREATE TABLE reading_sessions (
    seq              INTEGER PRIMARY KEY,
    id               TEXT    NOT NULL UNIQUE CHECK (length(id) = 36),
    user_id          INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    book_id          INTEGER NOT NULL REFERENCES books (id) ON DELETE CASCADE,
    source           TEXT    NOT NULL CHECK (source IN ('web', 'koreader')),
    device           TEXT    NOT NULL DEFAULT '',
    started_at       INTEGER NOT NULL,
    ended_at         INTEGER NOT NULL,
    active_seconds   INTEGER NOT NULL CHECK (active_seconds >= 0),
    start_percentage REAL CHECK (start_percentage IS NULL OR start_percentage BETWEEN 0 AND 1),
    end_percentage   REAL CHECK (end_percentage IS NULL OR end_percentage BETWEEN 0 AND 1),
    pages_turned     INTEGER,
    created_at       INTEGER NOT NULL,
    CHECK (ended_at >= started_at)
);
CREATE INDEX reading_sessions_user_started ON reading_sessions (user_id, started_at);
CREATE INDEX reading_sessions_user_book ON reading_sessions (user_id, book_id, started_at);

CREATE TABLE reading_cycles (
    id         INTEGER PRIMARY KEY,
    user_id    INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    book_id    INTEGER NOT NULL REFERENCES books (id) ON DELETE CASCADE,
    started_at INTEGER NOT NULL,
    ended_at   INTEGER NOT NULL,
    status     TEXT    NOT NULL CHECK (status IN ('finished', 'skimmed', 'abandoned')),
    percentage REAL    NOT NULL CHECK (percentage BETWEEN 0 AND 1),
    UNIQUE (user_id, book_id, ended_at)
);

CREATE TABLE bookmarks (
    seq          INTEGER PRIMARY KEY,
    id           TEXT    NOT NULL UNIQUE CHECK (length(id) = 36),       -- UUIDv7
    user_id      INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    book_id      INTEGER NOT NULL REFERENCES books (id) ON DELETE CASCADE,
    book_file_id INTEGER REFERENCES book_files (id) ON DELETE SET NULL, -- file the bookmark was taken from
    locator      TEXT    NOT NULL CHECK (json_valid(locator)),          -- {"cfi": ...} or {"page": n, "rects": [...]}
    position     REAL    NOT NULL DEFAULT 0 CHECK (position BETWEEN 0 AND 1), -- book fraction, for ordering
    label        TEXT    NOT NULL DEFAULT '',                           -- optional short label (e.g., "Chapter 5 start")
    chapter      TEXT,                                                  -- optional chapter title
    created_at   INTEGER NOT NULL,
    updated_at   INTEGER NOT NULL,
    deleted_at   INTEGER,                                              -- tombstone for sync
    rev          INTEGER NOT NULL
);
CREATE INDEX bookmarks_user_book ON bookmarks (user_id, book_id, position) WHERE deleted_at IS NULL;
CREATE INDEX bookmarks_user_rev ON bookmarks (user_id, rev);
CREATE INDEX bookmarks_user_created ON bookmarks (user_id, created_at DESC) WHERE deleted_at IS NULL;

-- PDF page annotations (text notes, ink, and images).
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

CREATE TABLE annotation_assets (
    user_id    INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    sha256     TEXT    NOT NULL CHECK (length(sha256) = 64),
    media_type TEXT    NOT NULL CHECK (media_type IN ('image/png', 'image/jpeg', 'image/webp')),
    size       INTEGER NOT NULL CHECK (size BETWEEN 1 AND 5242880),
    width      INTEGER NOT NULL CHECK (width BETWEEN 1 AND 8192),
    height     INTEGER NOT NULL CHECK (height BETWEEN 1 AND 8192),
    created_at INTEGER NOT NULL,
    PRIMARY KEY (user_id, sha256)
) WITHOUT ROWID;

-- ---------------------------------------------------------------------------
-- Import & metadata lookup
-- ---------------------------------------------------------------------------

CREATE TABLE import_jobs (
    id                   INTEGER PRIMARY KEY,
    source               TEXT    NOT NULL CHECK (source IN ('upload', 'drop_folder', 'bookheap')),
    library_id           INTEGER NOT NULL REFERENCES libraries (id) ON DELETE CASCADE,
    user_id              INTEGER REFERENCES users (id) ON DELETE SET NULL,
    original_name        TEXT    NOT NULL,
    sha256               TEXT CHECK (sha256 IS NULL OR length(sha256) = 64),
    status               TEXT    NOT NULL DEFAULT 'pending'
                         CHECK (status IN ('pending', 'processing', 'imported', 'duplicate', 'failed')),
    error                TEXT,
    book_id              INTEGER REFERENCES books (id) ON DELETE SET NULL,
    duplicate_of_book_id INTEGER REFERENCES books (id) ON DELETE SET NULL,
    created_at           INTEGER NOT NULL,
    finished_at          INTEGER
);
CREATE INDEX import_jobs_status_created ON import_jobs (status, created_at);
CREATE INDEX import_jobs_created ON import_jobs (created_at);

-- Normalized provider responses. request_key examples: 'isbn:9787536692930', 'q:三体|刘慈欣', 'id:OL123M'.
-- status: 200 = hit, 404 = negative cache, other = transient error (short TTL).
CREATE TABLE metadata_cache (
    provider       TEXT    NOT NULL,
    request_key    TEXT    NOT NULL,
    status         INTEGER NOT NULL,
    schema_version INTEGER NOT NULL,                       -- bump to invalidate after normalizer changes
    response       TEXT    NOT NULL CHECK (json_valid(response)),
    fetched_at     INTEGER NOT NULL,
    expires_at     INTEGER NOT NULL,
    PRIMARY KEY (provider, request_key)
) WITHOUT ROWID;
CREATE INDEX metadata_cache_expires_at ON metadata_cache (expires_at);

-- Staged files awaiting review/import (the "Bookheap").
CREATE TABLE bookheap_items (
    id                   INTEGER PRIMARY KEY,
    rel_path             TEXT    NOT NULL UNIQUE CHECK (length(rel_path) > 0),
    file_name            TEXT    NOT NULL,
    size_bytes           INTEGER NOT NULL CHECK (size_bytes >= 0),
    mtime_ns             INTEGER NOT NULL,
    sha256               TEXT CHECK (sha256 IS NULL OR length(sha256) = 64),   -- NULL only when unreadable
    format               TEXT CHECK (format IS NULL OR format IN ('epub', 'pdf', 'mobi', 'azw3', 'fb2', 'fbz', 'cbz')),
    title                TEXT    NOT NULL,
    authors              TEXT    NOT NULL DEFAULT '[]' CHECK (json_valid(authors) AND json_type(authors) = 'array'),
    language             TEXT,
    series               TEXT,
    series_index         REAL,
    cover_sha256         TEXT CHECK (cover_sha256 IS NULL OR length(cover_sha256) = 64),
    source               TEXT    NOT NULL CHECK (source IN ('upload', 'scan')),
    status               TEXT    NOT NULL DEFAULT 'ready'
                         CHECK (status IN ('ready', 'duplicate', 'invalid', 'queued', 'importing', 'failed')),
    error                TEXT,
    duplicate_of_book_id INTEGER REFERENCES books (id) ON DELETE SET NULL,
    duplicate_of_item_id INTEGER REFERENCES bookheap_items (id) ON DELETE SET NULL,
    target_library_id    INTEGER REFERENCES libraries (id) ON DELETE SET NULL,
    target_shelf_ids     TEXT    NOT NULL DEFAULT '[]' CHECK (json_valid(target_shelf_ids) AND json_type(target_shelf_ids) = 'array'),
    import_job_id        INTEGER REFERENCES import_jobs (id) ON DELETE SET NULL,
    added_by             INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at           INTEGER NOT NULL,
    updated_at           INTEGER NOT NULL,
    visibility           TEXT    NOT NULL DEFAULT 'library'
                         CHECK (visibility IN ('public', 'private', 'library')),
    approval_state       TEXT    NOT NULL DEFAULT 'legacy'
                         CHECK (approval_state IN ('legacy', 'pending_review', 'approving', 'approved', 'rejected')),
    approved_by          INTEGER REFERENCES users (id) ON DELETE SET NULL,
    approved_at          INTEGER,
    rejected_reason      TEXT
);
CREATE INDEX bookheap_items_created ON bookheap_items (created_at, id);
CREATE INDEX bookheap_items_sha256 ON bookheap_items (sha256) WHERE sha256 IS NOT NULL;
CREATE INDEX bookheap_items_status ON bookheap_items (status);
CREATE INDEX bookheap_items_cover ON bookheap_items (cover_sha256) WHERE cover_sha256 IS NOT NULL;
CREATE INDEX bookheap_items_duplicate_item ON bookheap_items (duplicate_of_item_id) WHERE duplicate_of_item_id IS NOT NULL;
CREATE INDEX bookheap_items_import_job ON bookheap_items (import_job_id) WHERE import_job_id IS NOT NULL;
CREATE INDEX bookheap_items_added_by ON bookheap_items (added_by, created_at, id);
CREATE INDEX bookheap_items_pending_review ON bookheap_items (created_at, id)
    WHERE approval_state = 'pending_review';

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

-- ---------------------------------------------------------------------------
-- Messages & reviews
-- ---------------------------------------------------------------------------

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

CREATE TABLE book_reviews (
    id         INTEGER PRIMARY KEY,
    book_id    INTEGER NOT NULL REFERENCES books (id) ON DELETE CASCADE,
    user_id    INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    body       TEXT NOT NULL CHECK (length(trim(body)) BETWEEN 1 AND 10000),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    UNIQUE (book_id, user_id)
);
CREATE INDEX book_reviews_book_updated ON book_reviews (book_id, updated_at DESC, id DESC);

CREATE TABLE trash_reviews (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    original_id INTEGER NOT NULL,
    book_id     INTEGER NOT NULL REFERENCES books (id) ON DELETE CASCADE,
    user_id     INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    deleted_by  INTEGER REFERENCES users (id) ON DELETE SET NULL,
    body        TEXT NOT NULL,
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL,
    deleted_at  INTEGER NOT NULL
);
CREATE INDEX trash_reviews_owner ON trash_reviews(user_id);

-- ---------------------------------------------------------------------------
-- Dictionaries & wordbooks
-- ---------------------------------------------------------------------------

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

CREATE TABLE wordbooks (
    id                  INTEGER PRIMARY KEY,
    user_id             INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name                TEXT NOT NULL CHECK(length(trim(name)) BETWEEN 1 AND 200),
    is_default          INTEGER NOT NULL DEFAULT 0 CHECK(is_default IN (0, 1)),
    archived            INTEGER NOT NULL DEFAULT 0 CHECK(archived IN (0, 1)),
    created_at          TEXT NOT NULL,
    updated_at          TEXT NOT NULL,
    description         TEXT NOT NULL DEFAULT '' CHECK(length(description) <= 2000),
    cover_image         TEXT NOT NULL DEFAULT '' CHECK(length(cover_image) <= 819223),
    deleted_at          INTEGER,
    language            TEXT NOT NULL DEFAULT '' CHECK(length(language) <= 35),
    meaning_language    TEXT NOT NULL DEFAULT '' CHECK(length(meaning_language) <= 35),
    meaning_languages   TEXT NOT NULL DEFAULT '[]'
        CHECK(json_valid(meaning_languages) AND json_type(meaning_languages) = 'array'
            AND json_array_length(meaning_languages) <= 20 AND length(meaning_languages) <= 761),
    cover_color         TEXT NOT NULL DEFAULT '' CHECK(cover_color IN ('', 'navy', 'forest', 'ochre', 'khaki', 'rust', 'taupe', 'burgundy', 'slate-teal', 'crimson', 'coral', 'orange', 'amber', 'olive', 'emerald', 'turquoise', 'sky', 'cobalt', 'violet', 'plum', 'charcoal')),
    CHECK(is_default = 0 OR archived = 0)
);
CREATE UNIQUE INDEX wordbooks_user_default ON wordbooks(user_id) WHERE is_default = 1;
CREATE INDEX wordbooks_user ON wordbooks(user_id, id);

CREATE TABLE wordbook_entries (
    id                 INTEGER PRIMARY KEY,
    wordbook_id        INTEGER NOT NULL REFERENCES wordbooks(id) ON DELETE CASCADE,
    kind               TEXT NOT NULL CHECK(kind IN ('word', 'phrase', 'sentence', 'passage')),
    text               TEXT NOT NULL CHECK(length(trim(text)) BETWEEN 1 AND 100000),
    definition         TEXT NOT NULL DEFAULT '',
    note               TEXT NOT NULL DEFAULT '',
    dictionary_entries TEXT NOT NULL CHECK(json_valid(dictionary_entries)),
    source             TEXT NOT NULL CHECK(json_valid(source)),
    created_at         TEXT NOT NULL,
    updated_at         TEXT NOT NULL,
    deleted_at         INTEGER
);
CREATE INDEX wordbook_entries_book ON wordbook_entries(wordbook_id, id);
CREATE INDEX wordbook_entries_source_book ON wordbook_entries(json_extract(source, '$.book_id'));

-- ---------------------------------------------------------------------------
-- Full-text search (trigram => CJK substring search; MATCH needs >= 3 chars,
-- shorter queries fall back to LIKE on the same tables). Maintained by the
-- application in the same transaction as the source rows (see docs/architecture/database.md).
-- ---------------------------------------------------------------------------

-- rowid = books.id
CREATE VIRTUAL TABLE books_fts USING fts5 (
    title, authors, series, tags, publisher, identifiers, description,
    tokenize = 'trigram remove_diacritics 1'
);
-- Persistent default ranking: title > identifiers > authors > series > tags > publisher = description.
INSERT INTO books_fts (books_fts, rank) VALUES ('rank', 'bm25(10.0, 6.0, 4.0, 3.0, 1.0, 8.0, 1.0)');

-- rowid = highlights.seq; user_id/book_id unindexed for filtering.
CREATE VIRTUAL TABLE highlights_fts USING fts5 (
    text, body, user_id UNINDEXED, book_id UNINDEXED,
    content = '', contentless_delete = 1,
    tokenize = 'trigram remove_diacritics 1'
);

-- ---------------------------------------------------------------------------
-- Views & invariants
-- ---------------------------------------------------------------------------

CREATE VIEW active_books AS
SELECT id, library_id, title, sort_title, subtitle, description, language, publisher,
       published_date, page_count, series_id, series_index, cover_sha256, cover_source,
       added_by, created_at, updated_at, owner_id, visibility, age_rating, content_rating, series_total
FROM books
WHERE deleted_at IS NULL
  AND library_id NOT IN (SELECT id FROM libraries WHERE deleted_at IS NOT NULL);

-- book_hidden only makes sense for a private book in the owner's personal library.
-- +goose StatementBegin
CREATE TRIGGER book_hidden_private_owner_insert
BEFORE INSERT ON book_hidden
FOR EACH ROW
WHEN NOT EXISTS (
    SELECT 1
    FROM books b
    JOIN libraries l ON l.id = b.library_id
    WHERE b.id = NEW.book_id
      AND b.visibility = 'private'
      AND l.kind = 'personal'
      AND b.owner_id = NEW.user_id
)
BEGIN
    SELECT RAISE(ABORT, 'book_hidden requires a private book in the owner''s personal library');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER book_hidden_private_owner_update
BEFORE UPDATE OF book_id, user_id ON book_hidden
FOR EACH ROW
WHEN NOT EXISTS (
    SELECT 1
    FROM books b
    JOIN libraries l ON l.id = b.library_id
    WHERE b.id = NEW.book_id
      AND b.visibility = 'private'
      AND l.kind = 'personal'
      AND b.owner_id = NEW.user_id
)
BEGIN
    SELECT RAISE(ABORT, 'book_hidden requires a private book in the owner''s personal library');
END;
-- +goose StatementEnd

-- A personal library always has an owner; a public library never does.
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

-- Invariant: at most one public library exists, it can never be deleted,
-- archived or turned into a personal shelf.
-- The public library row itself is provisioned at startup by
-- catalog.Service.EnsurePublicLibrary (idempotent), so a database migrated
-- without application startup has no orphaned seed to reconcile.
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
DROP VIEW active_books;
DROP TABLE IF EXISTS highlights_fts;
DROP TABLE IF EXISTS books_fts;
DROP TABLE IF EXISTS wordbook_entries;
DROP TABLE IF EXISTS wordbooks;
DROP TABLE IF EXISTS dictionary_word_entries;
DROP TABLE IF EXISTS dictionary_words;
DROP TABLE IF EXISTS dictionary_providers;
DROP TABLE IF EXISTS trash_reviews;
DROP TABLE IF EXISTS book_reviews;
DROP TABLE IF EXISTS message_recipients;
DROP TABLE IF EXISTS messages;
DROP TABLE IF EXISTS upload_events;
DROP TABLE IF EXISTS bookheap_items;
DROP TABLE IF EXISTS metadata_cache;
DROP TABLE IF EXISTS import_jobs;
DROP TABLE IF EXISTS annotation_assets;
DROP TABLE IF EXISTS page_annotations;
DROP TABLE IF EXISTS bookmarks;
DROP TABLE IF EXISTS reading_cycles;
DROP TABLE IF EXISTS reading_sessions;
DROP TABLE IF EXISTS user_settings;
DROP TABLE IF EXISTS highlights;
DROP TABLE IF EXISTS kosync_progress;
DROP TABLE IF EXISTS reading_progress;
DROP TABLE IF EXISTS user_books;
DROP TABLE IF EXISTS sync_counter;
DROP TABLE IF EXISTS shelf_books;
DROP TABLE IF EXISTS shelves;
DROP TABLE IF EXISTS book_ratings;
DROP TABLE IF EXISTS book_terms;
DROP TABLE IF EXISTS book_hidden;
DROP TABLE IF EXISTS book_files;
DROP TABLE IF EXISTS book_field_sources;
DROP TABLE IF EXISTS book_identifiers;
DROP TABLE IF EXISTS book_tags;
DROP TABLE IF EXISTS book_authors;
DROP TABLE IF EXISTS books;
DROP TABLE IF EXISTS tags;
DROP TABLE IF EXISTS series;
DROP TABLE IF EXISTS authors;
DROP TABLE IF EXISTS libraries;
DROP TABLE IF EXISTS metadata_providers;
DROP TABLE IF EXISTS server_settings;
DROP TABLE IF EXISTS app_passwords;
DROP TABLE IF EXISTS sessions;
DROP TABLE IF EXISTS users;
