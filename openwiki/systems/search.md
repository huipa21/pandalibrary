---
type: concept
title: Search and Indexing
description: How PandaLibrary indexes books into FTS5, parses and normalizes queries into trigram matches plus short-term LIKE fallbacks, ranks results with a schema-persisted bm25 vector, filters by viewer visibility, and pages with a viewer-bound cursor.
tags: [search, fts5, indexing, ranking, pagination]
verified:
  - by: openwiki/0.9.0
    at: 2026-12-01T04:12:03.490Z
sources:
  - id: openwiki-source-a06488be9f3e132847df7062
    resource: repo://internal/catalog/books_write.go
  - id: openwiki-source-896049da7a586f277084938a
    resource: repo://internal/db/migrations/00001_init.sql
  - id: openwiki-source-d983b87f28bd1ea250c3616f
    resource: repo://internal/db/queries/search.sql
  - id: openwiki-source-9b2a588f8a3ecfa84ec69ad3
    resource: repo://internal/httpapi/search.go
  - id: openwiki-source-ee1f12b60cb599088f1713c3
    resource: repo://internal/importer/pipeline.go
  - id: openwiki-source-312473d40a57d2b1f53a648a
    resource: repo://internal/jobs/maintenance.go
  - id: openwiki-source-f4fe311530fdfee101d66d6c
    resource: repo://internal/reading/service.go
  - id: openwiki-source-87d00b4b29e555b2d62046b2
    resource: repo://internal/search/index.go
  - id: openwiki-source-58094cc3bf522a7c788383c2
    resource: repo://internal/search/query.go
  - id: openwiki-source-dee4bf348a4233df7f0b7be4
    resource: repo://internal/trash/service.go
generated: { by: "pi", at: "2026-12-01T04:12:03.490Z" }
---

# Search and Indexing

Search is a single package (`internal/search`) over a single FTS5 table
(`books_fts`). There is no separate search service, no index server, and no
eventual consistency window: the index is updated inside the same transaction as
the catalog write that changed a book.

## Index Shape

`books_fts` is an FTS5 table over `title`, `authors`, `series`, `tags`,
`publisher`, `identifiers`, and `description`, using the
`trigram remove_diacritics 1` tokenizer. Two consequences follow from that choice:

- Matching is substring-based on three-character-or-longer fragments rather than
  word-token based, so `"arbit"` finds "Arbitrage" and diacritics are ignored.
- Queries shorter than three characters cannot use the trigram index at all and
  must fall back to `LIKE` (handled separately, see below).

Ranking is stored **in the schema**, not in the query:

```sql
INSERT INTO books_fts (books_fts, rank)
VALUES ('rank', 'bm25(10.0, 6.0, 4.0, 3.0, 1.0, 8.0, 1.0)');
```

Column weight order is title > identifiers > authors > series > tags > publisher =
description. Because the vector lives in the table, changing ranking weights is a
migration, not a code change, and every ranking query gets the same weighting
without repeating constants. Lower `rank` values are more relevant; results are
ordered `ORDER BY f.rank, b.id` (the id tiebreak makes paging deterministic).

## Indexing

`search.IndexBook(ctx, tx, bookID)`:

1. Deletes the existing `books_fts` row for that id.
2. Re-inserts one row from the `books` table, aggregating authors in
   `position, id, role` order, tags and genre terms in a stable class-then-name
   order, and identifiers in `scheme, value` order.
3. Requires exactly one affected row and returns `sql.ErrNoRows` when the book
   does not exist.

It takes an existing `*sql.Tx` on purpose — callers pass the transaction that is
already mutating the book, so a book and its index can never diverge:

| Caller | When |
| --- | --- |
| `catalog` book writes and metadata application | Any update that changes indexed fields |
| `importer` pipeline | Right after the `book_files` row is inserted |
| `trash` service | Restoring a book from trash |

Because the delete-then-insert is inside the same transaction, a rolled-back
catalog change leaves the previous index row intact. There is no background
reindexer and no queue; the only repair paths are the write paths above plus the
`scheduled fts-check` job, which runs FTS5 `integrity-check` on `books_fts`,
`highlights_fts`, and `notes_fts` and reports failure loudly if an index is
structurally inconsistent (see [Scheduler and Maintenance Jobs](../operations/maintenance-jobs.md)).

Highlights and notes have their own FTS tables keyed by their sequence ids, with
`user_id`/`book_id` available for filtering, and they are maintained by the reading
service in the same transaction as the annotation write. Those rows are **index
only**: the `cleanup-expired` job deletes search entries 180 days after a tombstone
while the tombstone itself survives for sync clients.

## Query Preparation

`prepareQuery` normalizes the raw string before anything touches SQL:

1. Reject over 4096 bytes or invalid UTF-8.
2. Reject non-whitespace control characters.
3. Apply NFKC normalization, split on whitespace, and cap at 32 terms / 1024 bytes.
4. For each term: if it is **3 or more runes**, quote it and join terms with `AND`
   for the FTS5 `MATCH` operand (embedded `"` is escaped by doubling). If it is
   **shorter**, collect an escaped `%term%` pattern instead.

So `"the dark tower"` produces `"the" AND "dark" AND "tower"`, while a query like
`"AI"` produces a LIKE pattern. Terms mix freely: a query with both long and short
terms uses FTS matching *and* requires every LIKE pattern to appear in at least
one indexed column (`NOT EXISTS (… WHERE NOT (title LIKE … OR authors LIKE …))`),
which is what keeps a two-letter term from being silently ignored.

The pattern list is passed to SQL as a JSON array and expanded with
`json_each`, so no dynamic SQL is built from user input.

## Visibility Filtering

Every search query applies the catalog's visibility predicate on the joined
`active_books` view:

```sql
b.visibility = 'public' OR b.owner_id = :user_id
OR (b.visibility = 'library' AND (:is_admin = 1 OR EXISTS (
      SELECT 1 FROM library_access la
      WHERE la.library_id = b.library_id AND la.user_id = :user_id)))
```

plus the per-user hidden-book exclusion. The predicate is copied verbatim from
catalog reads rather than reinvented — see
[Catalog, Libraries, and Visibility](./catalog-and-visibility.md) for what each
term means. FTS matches on trashed books are excluded for free because
`active_books` filters `deleted_at IS NULL`.

Two query variants exist: `SearchBooksFTS` (real FTS match with bm25 score) and
`SearchBooksLike` (all-short-term queries, score 0). Only the FTS path contributes
a meaningful rank, so a pure-LIKE search is ordered by id — deterministic, if not
relevance-ordered.

## Pagination

Search pages are keyset-paginated by `(rank, id)` with an opaque cursor:

| Field | Purpose |
| --- | --- |
| `v` | Cursor format version (must be 1) |
| `q` | SHA-256 fingerprint of the normalized query |
| `u`, `a` | Viewer id and admin flag |
| `i`, `r` | Last row id and rank |

The cursor is base64url JSON, capped at 4096 bytes, decoded with unknown fields
rejected and trailing data refused, and every field is required. It must match the
current query fingerprint and viewer, otherwise the request fails with
`invalid("cursor does not match this search")`. Page size defaults to 50 and must
be 1–100; the query fetches `limit + 1` rows to decide whether to emit
`next_cursor`.

A pure-LIKE search rejects a non-zero rank in the cursor, so a cursor minted by an
FTS query cannot be replayed against the LIKE path.

## Result Assembly

Each row is turned into a `Result` defensively; malformed data fails the request
instead of producing a half-filled row:

- Authors arrive as a JSON array (via `json_group_array`) and must decode to an
  array — `null` is an error.
- Series id and name must both be present or both absent.
- The rank must be finite (NaN/Inf rejected).
- A cover hash must pass `blobstore.ValidHash` before the cover URL is built;
  the URL is the canonical `/api/v1/books/{id}/cover`, never a stored path.

The HTTP surface is a single `GET /api/v1/search?q=…&limit=…&cursor=…` behind a
session; invalid queries, cursors, and limits return problem responses with the
`ErrInvalid` detail.

## Focused Tests

`internal/search/query_test.go` covers query normalization (control characters,
NFKC, term caps, short-term fallback), limit bounds, cursor binding, visibility
results, and result assembly failures. `internal/search/index_test.go` verifies
that `IndexBook` replaces rather than appends, that a missing book surfaces
`sql.ErrNoRows`, and that the aggregated columns match catalog order.
`internal/httpapi/search_visibility_test.go` asserts that hidden, private, and
ungranted-library books never appear in results.
