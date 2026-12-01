---
type: concept
title: Reading State and KOReader Sync
description: The per-user reading model — statuses with automatic lifecycle transitions, last-write-wins progress, reading sessions and attempts, highlights, notes, bookmarks, page annotations, the upload/pull sync protocol, and the KOReader compatibility adapter.
tags: [reading, sync, progress, sessions, highlights, annotations, koreader]
verified:
  - by: openwiki/0.9.0
    at: 2026-12-01T04:12:03.490Z
sources:
  - id: openwiki-source-b964f91c6532c14e85aaa503
    resource: repo://internal/kosync/service.go
  - id: openwiki-source-27f1acaefb72396f6b967d3e
    resource: repo://internal/kosync/sessions.go
  - id: openwiki-source-e804cccfa553d933efbc5dda
    resource: repo://internal/reading/booklog.go
  - id: openwiki-source-0e8e5fdbdaf68f4540db0f36
    resource: repo://internal/reading/bookmarks.go
  - id: openwiki-source-9b19fc3bdde63e316559913b
    resource: repo://internal/reading/lifecycle.go
  - id: openwiki-source-11f0662426d04c0d792d20df
    resource: repo://internal/reading/page_annotations.go
  - id: openwiki-source-c1136a26a0b94a2f15f03278
    resource: repo://internal/reading/progress.go
  - id: openwiki-source-f4fe311530fdfee101d66d6c
    resource: repo://internal/reading/service.go
  - id: openwiki-source-9677c8c3fc9310db61f17004
    resource: repo://internal/reading/states.go
generated: { by: "pi", at: "2026-12-01T04:12:03.490Z" }
---

# Reading State and KOReader Sync

`internal/reading` owns everything a *user* does with a book: status, rating,
position, sessions, highlights, bookmarks, notes, and page annotations. The book
record is shared; all of this state is per user and is the only data the sync
protocol moves.

## Per-User vs Per-Book

| Data | Scope | Key |
| --- | --- | --- |
| Title, authors, series, tags, files, cover | Library/book | `books`, `book_files` |
| Status, rating, cycle, start/finish timestamps | User × book | `user_books` |
| Position, locator, device, rev | User × book × file | `reading_progress` |
| Session intervals and active seconds | User × book × session | `reading_sessions` |
| Highlights, notes, page annotations, bookmarks | User × book | own tables with `user_id` |
| Settings (per book/format/global) | User | `user_settings` |

Every read path re-checks catalog visibility with the viewer's id, so a user who
loses library access stops seeing their own history for those books.

## Statuses and Lifecycle

`user_books.status` is one of `unread`, `want_to_read`, `reading`, `on_hold`,
`rereading`, `finished`, `skimmed`, `abandoned`. Ratings are 1–10 (0 or absent
means unrated). A `reading_cycle` counter distinguishes first read from re-reads,
and `resume_status` remembers where an on-hold book should return.

Automatic transitions run on every progress update (`autoStatus`,
`AutoFinishThreshold = 0.99`):

- Reaching ≥ 99% finishes the book — unless it is already `finished`, `skimmed`, or
  `abandoned` (terminal states are never auto-changed).
- Any movement above 0% turns `unread`, `want_to_read`, or `on_hold` into `reading`.
- Resuming an `on_hold` book after cycle 1 becomes `rereading`, not `reading`.
- An `on_hold` book is left alone unless the position actually moved — a sync of the
  same position must not silently un-hold it.
- Auto-updates are skipped when the row is newer than the incoming timestamp, so
  they cannot overwrite an explicit user choice with an older clock.
- Finishing writes progress 100% as part of the same transaction.
- A completed book keeps reporting 100% (`storedProgressPercentage`) while its
  position keeps syncing; only an explicit `rereading` status starts a fresh cycle
  with real progress.

Reading sessions record `started_at`, `ended_at`, `active_seconds`, start/end
percentages, device, and source (`web`, `koreader`, other). Attempts are *derived*
from the session sequence rather than stored: `ListBookSessions` groups sessions
into attempts and labels each `completed`, `in_progress`, or `stopped` by comparing
the 99% threshold crossing against the last session. Session listings are
cursored (default 25, max 100) and filterable by `all`, `30d`, `90d`, or `year`.

## Progress and the Sync Protocol

Progress is last-write-wins on `(rev, updated_at)`:

- `updated_at` is clamped to server time (`min(client, now)`) so a device with a
  fast clock cannot pin a row in the future.
- The server compares against the stored clock; equal-or-older input returns
  `stale` instead of writing.
- `rev` comes from the global `sync_counter`, so a pull can be ordered by a single
  monotonic number across entities.

`Push` (max 500 mutations, one transaction, one result per mutation) accepts these
entities: `user_books`, `reading_progress`, `highlights`, `bookmarks`,
`page_annotations`, `notes`, `user_settings`, `reading_sessions`. Results are
`applied`, `stale`, or `rejected` with a reason. Notable rules:

- `user_books` supports upsert only; deletion is reported as rejected.
- Status values, rating range (1–10), and non-negative timestamps are validated.
- Permanently purged annotations (`purged = 1`) reject any later mutation, so a
  deleted page annotation cannot be resurrected by a late sync.
- Each mutation's envelope must carry exactly one of `id` or `key`, and the entity
  must be in the allowed set.
- Results are only meaningful if the outer transaction commits; the caller must
  roll back on error.

`Pull(cursor)` returns rows with `rev` greater than the cursor plus the new cursor
(the server's current high-water mark). Negative cursors and cursors ahead of the
server are rejected. Clients therefore never see gaps: a row written after the
cursor snapshot appears in the next pull.

Every reading row carries a `user_id`, so pushes cannot touch another user's data:
the mutation id is combined with the authenticated viewer, not trusted from the
payload.

## Highlights, Notes, and Bookmarks

- **Highlights** store a locator (`cfi` or PDF rects), a normalized position,
  selected text, colour, style (`highlight`/`underline`/`strikeout`), optional
  chapter, and a `deleted_at` tombstone. Their FTS entries are index-only and are
  pruned 180 days after the tombstone.
- **Notes** reference an optional highlight id, carry a markdown body and optional
  colour, and are also soft-deleted with their own FTS entries.
- **Bookmarks** validate their locator against the *file format*: a `pdf` file
  requires `{type: "pdf", page ≥ 1}` with at most 200 normalized rects in [0,1];
  reflowable formats require `{type: "cfi"}` with an `epubcfi(...)` value up to
  16 000 bytes and no page or rects. Bookmark listings use a signed cursor bound to
  viewer, book, and created-at/id position.
- **Page annotations** store normalized `rect` plus a `pdf` page or `cfi` locator,
  a `kind` (ink, text, image), and data capped at 64 KiB with 4000 characters of
  text, 200 strokes, and 10 000 points. An attached image is an annotation asset
  addressed by hash, uploaded separately and authorized per user (see
  [Storage Layout and Content-Addressed Blobs](../architecture/storage-and-blobs.md)).

Locators are position values, not identifiers: the reader ignores a locator written
by a different engine (`cfi` in a PDF, `page` in an EPUB) instead of failing.

## Book Log

`booklog.go` derives the per-book timeline: sessions grouped into attempts,
percentage change per session, and the reading-activity summary used by the book
detail's activity tabs. It reads only from sessions and progress — there is no
separate event log to keep consistent, and the derived values cannot drift from the
underlying rows.

## KOReader Sync

`internal/kosync` implements the KOReader sync protocol (the "kosync" API) so a
device can share positions with the web reader.

- **Authentication.** KOReader sends `X-Auth-User` and `X-Auth-Key`; the key is the
  MD5 the device computed for the password, which is why the stored app-password
  hash is `sha256(lower(hex(md5(secret))))` (see
  [Authentication and Access Control](../architecture/authentication.md)).
- **Document identity.** KOReader's `document` field is the file's partial MD5 —
  first 1 KiB plus up to 11 exponentially spaced samples. PandaLibrary computes
  that same value during staging and stores it in `book_files.koreader_md5`, so a
  device document maps to exactly one catalog file.
- **Validation.** The document must be 1–64 characters of `[0-9a-zA-Z_]`; a
  well-formed but unusable document returns `ErrDocumentNotServable`, a malformed
  one `ErrDocument`. Requests are capped at 32 KiB, progress strings at 8 KiB,
  device names at 128 bytes, and percentages in [0,1].
- **Put** writes the raw KOReader record in `kosync_progress` (preserving the
  opaque `progress` string), and — when the document resolves to a visible
  `book_files` row — also pushes a `reading_progress` mutation with
  `source: "koreader"`. PDF and CBZ documents are treated as page numbers
  (`{"page": N}`); everything else keeps the XPointer
  (`{"xpointer": "..."}`), rejected if JSON escaping pushes it past 16 KiB. A
  rejected reading mutation aborts the whole transaction.
- **Sessions.** `extendSession` derives a deterministic UUIDv7 per
  `(user, file, document, device)`: the timestamp occupies the high bits and a
  SHA-256 of that identity fills the random bits. If the previous session ended
  within 15 minutes, it is extended (and `active_seconds` recomputed); otherwise a
  new session starts. That gives KOReader real reading-session data without a state
  table.
- **Get** reads in a single snapshot, returns the raw record when no visible file
  matches the document, and otherwise prefers web progress **only if** it is newer
  than the raw record and has `source == "web"`. It then converts back: page number
  for PDF/CBZ, an XPointer for reflowable formats when chapter XPointers are
  enabled, or the stored raw progress. Locators are only trusted when they belong
  to the same physical file.

The `Options.ChapterXPointer` gate exists because some KOReader builds do not accept
a synthesized `DocFragment` XPointer; with it disabled, reflowable formats report
the raw record instead of a possibly-unusable position.

## Related Pages

Client-side behavior — the outbox, conflict replay, and reader persistence — is in
[Offline Library and Sync Engine](../frontend/offline-sync.md); reader
implementation is in [Browser Reader](../frontend/reader.md); statistics computed
from this data are in [Statistics and Reading History](./stats-and-history.md).

## Focused Tests

`service_test.go`, `progress` assertions inside it, `lifecycle_test.go`,
`states_test.go`, `bookmarks_test.go`, `page_annotations_test.go`,
`annotation_search_test.go`, `booklog_test.go`, and `trash_test.go` cover status
transitions, clock/stale handling, tombstone and purge behavior, locator validation,
session/attempt derivation, and annotation search. `internal/kosync` tests cover
document validation, Put/Get bridging in both directions, session extension, and the
chapter-XPointer gate.
