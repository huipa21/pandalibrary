---
type: concept
title: Database, Schema, and Migrations
description: How PandaLibrary opens SQLite, separates writer and reader pools, layers generated sqlc queries over the schema, and applies embedded goose migrations with checksum verification and pre-migration backups.
tags: [database, sqlite, migrations, schema, sqlc]
verified:
  - by: openwiki/0.9.0
    at: 2026-12-01T04:12:03.490Z
sources:
  - id: openwiki-source-fafe5f6eb5bf8fd633cf652a
    resource: repo://internal/db/db.go
  - id: openwiki-source-896049da7a586f277084938a
    resource: repo://internal/db/migrations/00001_init.sql
  - id: openwiki-source-482aaaa874d248d1926e22d2
    resource: repo://internal/db/migrations/migrations_test.go
  - id: openwiki-source-bda24f0c1ec3b200046ff5e0
    resource: repo://internal/db/migrations/migrations.go
  - id: openwiki-source-6530f189e7843c9148819e30
    resource: repo://internal/db/migrations/sum.go
  - id: openwiki-source-431df2c01affc0aedc251f8d
    resource: repo://internal/db/queries/catalog.sql
  - id: openwiki-source-05df1ba8f9ab964631a9816e
    resource: repo://sqlc.yaml
generated: { by: "pi", at: "2026-12-01T04:12:03.490Z" }
---

# Database, Schema, and Migrations

PandaLibrary stores everything in one SQLite file, `<data-dir>/pandalibrary.db`,
opened through `internal/db`. Queries are generated with sqlc from
`internal/db/queries/*.sql` into `internal/db/sqlc`, and schema evolution is owned
by embedded goose migrations in `internal/db/migrations`.

## Connection Topology

`db.Open` returns a `DB` with two pools over the same file:

- `Writer`: a single connection with `_txlock=immediate`, so every write
  transaction takes the write lock up front instead of upgrading mid-transaction.
- `Reader`: `max(4, NumCPU)` connections with `query_only(ON)`, so a read path
  cannot accidentally mutate data and reads never contend with the writer lock.

Both pools set `journal_mode(WAL)`, `synchronous(NORMAL)`,
`foreign_keys(ON)`, a 5-second `busy_timeout`, `temp_store(MEMORY)`, and a
64 MiB page cache. Connection lifetime is unbounded. `:memory:` paths are
rewritten to a shared-cache URI with a random name so tests in one process get
isolated databases.

Each connection also registers a deterministic scalar function,
`pandalibrary_normalize`, which lowercases, NFKD-folds, and strips combining
marks. SQLite's own `lower()` folds ASCII only, so this function gives
case- and diacritic-insensitive matching (used by catalog search) without a
second normalized index.

`db.WithTx` wraps begin/rollback/commit and returns joined errors, and
`db.NextRev` increments the singleton `sync_counter` row to produce a monotonic
revision. That revision plus `updated_at` implements last-write-wins clocks for
per-user rows such as `user_books`, `reading_progress`, and `user_settings`, which
mobile clients reconcile in the offline sync engine.

## Schema Shape

Migrations define the schema in these groups:

- **Identity** — `users`, `sessions`, `app_passwords` (see
  [Authentication and Access Control](./authentication.md)).
- **Library structure** — `libraries`, `library_access` (explicit grants for
  `role = 'user'`; admins see everything), `books` with a single owning
  `library_id`, `book_files` with one row per edition, plus `authors`, `series`,
  `tags`, and their join tables.
- **Grouping** — `shelves`/`shelf_books` (private or shared collections, later
  extended with rule-based collections) and `book_hidden` per-user hide lists.
- **Per-user reading state** — `user_books` (status, rating, LWW clock and `rev`),
  `reading_progress`, `reading_sessions`, `reading_cycles`, `bookmarks`,
  `page_annotations`, `highlights`, `notes`, and `book_ratings`/`book_reviews`.
- **Ingestion and deletion** — `import_jobs`, `bookheap_items`,
  `trash_highlight_notes`, `trash_reviews`.
- **Search** — `books_fts` and `highlights_fts` FTS5 virtual tables using the
  `trigram remove_diacritics 1` tokenizer, with a persisted `bm25` weight vector
  so ranking defaults live in the schema rather than the query.
- **Dictionary and wordbooks** — `dictionary_settings`, `dictionary_providers`,
  `dictionary_words`, `dictionary_word_entries`, `wordbooks`,
  `wordbook_entries`.
- **Configuration and caches** — `server_settings`, `user_settings`,
  `metadata_cache`, `metadata_providers`.

Conventions are enforced in DDL rather than application code where practical:
timestamps are integer milliseconds since epoch; JSON payloads live in `TEXT`
columns guarded by `CHECK (json_valid(...))`; hashes are constrained to 64
characters; enumerations are `CHECK IN (...)` lists; composite-key tables are
`WITHOUT ROWID`; and cascade/set-null behavior is declared on foreign keys.
`books.library_id` uses `ON DELETE RESTRICT`, which is why library deletion goes
through an explicit reassignment or cleanup path instead of a bare `DELETE`.

## sqlc Layer

`sqlc.yaml` points sqlc at the migrations directory as its schema and at
`internal/db/queries` for named queries, generating package `sqlc` into
`internal/db/sqlc` with empty slices instead of nil. Services call
`sqlc.New(db)` or `sqlc.New(tx)` and never build SQL strings for catalog data;
`Taskfile.yml` exposes `sqlc` (regenerate) and `sqlc:check` (`sqlc diff`) so a
query edit that was not regenerated fails CI-style checks.

## Migration Runner

Migration files are embedded in the binary (`go:embed *.sql *.sum`) and applied
through a goose `Provider` with the global registry disabled. Versions must be
five-digit, sequential, and gap-free; `internal/db/migrations/migrations.sum`
records a SHA-256 per file and is verified before the provider is built, so an
edited historical migration aborts startup instead of silently diverging between
installations.

`DefaultOptions` enables auto-migration and pre-migration backups; both can be
overridden per process with `PANDA_AUTO_MIGRATE` and `PANDA_MIGRATE_BACKUP`. `Run`
behaves as follows:

1. Read current and latest versions. If the database is *newer* than the binary,
   fail with an explicit "database is newer" error rather than attempting work.
2. If migrations are pending and auto-migration is off, fail with an instruction
   to run `pandalibrary migrate up`.
3. Otherwise, when the database is not empty and backups are enabled, write a
   `VACUUM INTO` snapshot named `pre-migrate-v<current>-v<latest>-<UTC
   timestamp>.db` in `<data-dir>/backups` before applying anything.
4. Apply migrations, then run `PRAGMA foreign_key_check` (plus integrity checks)
   and fail with the backup path embedded in the error so an operator can restore.
5. Run post-migration actions and, on success, clear each action's flag row from
   `server_settings` inside the action's transaction. A crashed action keeps its
   flag and retries on the next start — the mechanism used for data backfills
   that must not be applied twice.

`DownTo` exists for development: it refuses targets newer than the current state
and re-checks integrity afterwards. Production downgrades are not a supported
path; restore a backup instead.

The CLI exposes `pandalibrary migrate status|up|down-to <version>`, plus the
developer helpers `migrate new <name>` (scaffolds the next sequential file with
Up/Down stubs, rejecting name and version-sequence problems) and `migrate sum`
(regenerates the checksum file atomically). Both run under the data-directory
lock so they cannot race a running server.

## Transaction Boundaries

Write operations open one `db.WithTx` transaction and pass `sqlc.New(tx)` down so
domain work — catalog mutation plus search reindex, import book creation plus job
status, reading progress plus session row — commits atomically. Cross-service
reads use the reader pool, which is why services receive both `*sql.DB` handles
at construction. Backups and maintenance coordinate with in-flight requests
through the snapshot gate described in
[Backups, Restore, and Data Locking](../operations/backup-and-restore.md).

## Focused Tests

`internal/db/migrations/migrations_test.go` covers the checksum and version
validation, up/down/up cycles, data-preserving upgrades, backup creation, failure
reporting with the backup path, refusal of newer databases, disabled
auto-migration and backups, and post-migration action flag handling.
`internal/db/db_test.go` exercises pool configuration, transaction error joining,
and revision increments; `internal/db/sqlc` is generated and not hand-edited.
