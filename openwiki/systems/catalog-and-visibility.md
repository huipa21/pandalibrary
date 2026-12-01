---
type: concept
title: Catalog, Libraries, and Visibility
description: The book/library/author/series/tag model, the single-owning-library rule, per-user library grants, the three-level visibility model with per-user hiding, shelves and rule-driven collections, dashboard feeds, reviews, and signed cursor pagination.
tags: [catalog, visibility, libraries, shelves, collections, pagination]
verified:
  - by: openwiki/0.9.0
    at: 2026-12-01T04:12:03.490Z
sources:
  - id: openwiki-source-a06488be9f3e132847df7062
    resource: repo://internal/catalog/books_write.go
  - id: openwiki-source-f5c3f0ef5b651c9075fe1cc1
    resource: repo://internal/catalog/collection_rules.go
  - id: openwiki-source-2a7370556322d2fec9f44d61
    resource: repo://internal/catalog/dashboard.go
  - id: openwiki-source-6256b81a3a8fe82adc6b7be5
    resource: repo://internal/catalog/libraries.go
  - id: openwiki-source-9c1557f94142a5f30180855a
    resource: repo://internal/catalog/pagination.go
  - id: openwiki-source-19fb12411d4c271ea7c0e1f5
    resource: repo://internal/catalog/read.go
  - id: openwiki-source-6c18335c5f968c8360db362c
    resource: repo://internal/catalog/reviews.go
  - id: openwiki-source-00cba100ab35da09fb38d589
    resource: repo://internal/catalog/service.go
  - id: openwiki-source-287ba0beede17ea545af796b
    resource: repo://internal/catalog/shelf_rules.go
  - id: openwiki-source-99b9318878c55de39834aa8b
    resource: repo://internal/catalog/visibility.go
  - id: openwiki-source-896049da7a586f277084938a
    resource: repo://internal/db/migrations/00001_init.sql
  - id: openwiki-source-80bc6917ef8464b4e1221951
    resource: repo://internal/db/migrations/00010_book_visibility.sql
  - id: openwiki-source-64ef8adc8ab65d170cf6b072
    resource: repo://internal/db/migrations/00019_trash.sql
  - id: openwiki-source-431df2c01affc0aedc251f8d
    resource: repo://internal/db/queries/catalog.sql
generated: { by: "pi", at: "2026-12-01T04:12:03.490Z" }
---

# Catalog, Libraries, and Visibility

`internal/catalog` is the largest Go package and the authorization choke point for
almost everything else. Reading state, search, stats, shelves, dictionary, and
OPDS all resolve "may this viewer see this book?" through the same
`user_id`/`is_admin` SQL predicates documented here.

## Entity Model

| Entity | Key facts |
| --- | --- |
| `libraries` | Unique case-insensitive name plus a validated lowercase slug; at most one is the configured default |
| `library_access` | One row per `(library_id, user_id)` grant; `role = 'admin'` bypasses the table entirely |
| `books` | Exactly one owning `library_id` (`ON DELETE RESTRICT`), optional `series_id`, `series_index`, `owner_id`, `visibility`, plus age/content ratings |
| `book_files` | One row per edition of a book; keyed by content `sha256` + `format`, carries `size_bytes`, `original_filename`, and a per-library default-file flag |
| `authors`, `series`, `tags` | Global vocabularies joined to books by membership tables |
| `shelves` / `shelf_books` | `kind = 'private'` requires `owner_id`; shared shelves have no owner and a unique case-insensitive name |
| `book_hidden` | Per-user hide list, optionally recording `hidden_by` |

Deleted books are soft-deleted (`deleted_at`) rather than removed: `DeleteBook`
clears the book's search documents and then marks it trashed inside one
transaction, and every read path goes through the `active_books` view
(`WHERE deleted_at IS NULL`) instead of `books`. Purging trashed content is the
trash subsystem's job.

## The Visibility Model

`books.visibility` is `public`, `private`, or `library` (default `library`).
Combined with library grants and the per-user hide list, the predicate in every
list, count, and detail query is:

```sql
b.visibility = 'public'
OR b.owner_id = :user_id
OR (b.visibility = 'library' AND (:is_admin = 1 OR EXISTS (
      SELECT 1 FROM library_access la
      WHERE la.library_id = b.library_id AND la.user_id = :user_id)))
```

…and never

```sql
NOT EXISTS (SELECT 1 FROM book_hidden h
            WHERE h.book_id = b.id AND h.user_id = :user_id)
```

The consequences worth remembering:

- **Admins see every book** through the `is_admin` term, not through `library_access`.
- **`private` is owner-only.** It is not visible to other members of the owning
  library and not visible to admins unless they own it — tucked into the
  `owner_id` term, so an admin editing another user's private book is a permission
  error, not an override.
- **`library` requires a grant or admin.** A book in a library the viewer cannot
  access is invisible regardless of its visibility value.
- **Hiding wins over everything.** A hidden book disappears from lists, counts,
  dashboards, and shelves for that user only.

`SetVisibility` enforces the ownership side: it updates the row only when the
caller owns the book, or, for a book with `owner_id IS NULL`, when the caller is
an admin (who then becomes the owner). Zero affected rows is reported as
`ErrForbidden`, or `ErrNotFound` when the book does not exist at all.

## Libraries

`CreateLibrary`/`UpdateLibrary` validate the name and slug, and check
case-insensitive uniqueness inside the transaction. Reads go through
`libraryInTx`, which applies the same access predicate as book queries.

`DeleteLibrary` is the most constrained mutation in the catalog:

- Admins only, and the last remaining library cannot be deleted.
- A library containing books requires exactly one destination library, and all
  books are reassigned inside the same transaction. Blobs are *not* moved — the
  blob path is library-independent (see
  [Storage Layout and Content-Addressed Blobs](../architecture/storage-and-blobs.md)).
- If the library is the configured default, the default must be reconfigured to
  the destination as part of the same transaction, otherwise deletion is refused.

`SetAccess` grants or revokes a user's library access; `SetHidden` toggles the
per-user hide flag. Both write audit-friendly timestamps and require admin.

## Browsing and Sorting

`ListBooks` accepts filters (`library_id`, `author_id`, `series_id`, `tag_id`) and
a sort of `title`, `added`, or `series`. Series sorting requires a series filter —
without it the ordering is meaningless and is rejected as invalid.

Every list is keyset-paginated with a **signed-off JSON cursor**:

- Fields: version, list `kind`, a `scope` string (`userID:isAdmin` plus the filter
  identity), the sort, and the position (`id`, sort text, timestamp, series
  index/nullability).
- The cursor is base64url JSON, capped at 4096 bytes, decoded with unknown fields
  rejected, and then compared field by field with the current request. A cursor
  from a different viewer, filter set, or sort fails with `invalid("cursor does
  not match this list")` instead of silently returning wrong pages.
- Page size defaults to 50 and must be between 1 and 100; the query fetches
  `limit + 1` rows to decide whether to emit `next_cursor`.

Because the scope includes the viewer id, a cursor cannot be replayed against
another account's filtered view — the check is a correctness guard, not a token.

## Shelves and Rule-Driven Collections

`shelves` covers both manual and automatic collections:

- **Manual shelves** hold explicit `shelf_books` rows with an ordering `position`.
  Private shelves are per-owner with a unique name per owner; shared shelves are
  visible to all and named uniquely.
- **Automatic shelve** store `mode = 'automatic'` plus `rule_groups`: up to 20
  independently named groups, each with an `all`/`any` `RuleSet` of up to 20
  conditions. Groups are ORed with manual membership.
- Conditions match book fields such as title, language, format, and reading
  status, support negation, and are validated against fixed enumerations —
  formats and statuses are checked against allow-lists, language tags against a
  BCP-47-ish pattern.
- **Removing a rule group does not silently lose books.** `retainRemovedRuleBooks`
  evaluates the removed groups for the acting viewer and inserts those matches as
  manual members, so an edit changes *how* a book is included rather than
  discarding it. Only the acting viewer's matches are materialized — reading
  state and hidden membership of other users are never frozen into a shared
  collection.
- **System shelves** (`favorites`, `unshelved`) are computed views over
  `user_books` and shelf membership rather than stored rows; `favorites` is
  ensured lazily per viewer.

Rule evaluation, like everything else, runs with the viewer's visibility
predicates, so an automatic collection cannot expose a book the viewer cannot
see.

## Dashboard and Reviews

`ListDashboardBooks` serves sections `continue_reading`, `recently_added`,
`read`, `unread`, and `want_to_read`, defaulting to 20 items and paginating with
the same cursor mechanism (kind `dashboard_books_v2`, section as the sort). Each
section is a different keyset position (progress time, added time, status
transition), all visibility-filtered.

Reviews are per-user, per-book, with a body cap, timestamps, and a `mine` flag
computed for the viewer. `ReviewPage` returns the viewer's own review plus a
paginated list and total. Deletion routes through trash semantics for reviews
rather than hard-deleting authored text.

## Concurrency and Caching

`Service` holds writer and reader pools, the blob store, an injectable clock, and
a small book-file metadata cache: 512 entries, 60-second TTL, keyed by
`(userID, isAdmin, bookID, fileID, version)`. The key includes the viewer and a
version string on purpose — a cache hit can never serve a file to a viewer who
lost access, because the key changes when access-relevant state changes, and any
catalog mutation calls `invalidateFileCache`.

Reads use `readSnapshot` against the reader pool; every mutation opens one write
transaction so book rows, join tables, shelf membership, search index updates, and
default-file flags commit together.

## Related Pages

Visibility predicates are reused by [Search and Indexing](./search.md), the
reading service, statistics, and dictionary word history. The schema and the
`active_books` view are documented in
[Database, Schema, and Migrations](../architecture/data-and-migrations.md);
frontend route structure is in [Web App Shell and API Client](../frontend/app-shell.md).

## Focused Tests

`visibility_test.go`, `book_visibility_test.go`, `book_sharing_test.go`, and
`shelves_library_test.go` cover the visibility predicate, library access, ownership
transfer, and hidden books. `shelves_test.go`, `shelves_assign_test.go`,
`shelves_ux2_test.go`, `collection_rules_test.go`, and `shelves_pagination_test.go`
cover manual and automatic membership, rule retention, and shelf pagination.
`dashboard_test.go`, `reviews_test.go`, `pagination_test.go`,
`books_write_test.go`, `books_write_trash_test.go`, `book_detail_test.go`,
`libraries_test.go`, `media_test.go`, `default_file_test.go`,
`metadata_test.go`, and `activity_test.go` cover sorting/cursor contracts, write
validation, covers, default files, and book activity.
