---
type: concept
title: Offline Library and Sync Engine
description: How PandaLibrary keeps reading state, downloaded books, and local-file bindings in IndexedDB, and how the sync engine pushes queued mutations and pulls revisions with stale-detection and conflict rechecks.
tags: [offline, indexeddb, sync, conflict-resolution, local-books]
verified:
  - by: openwiki/0.9.0
    at: 2026-12-01T04:12:03.490Z
sources:
  - id: openwiki-source-4fdb135ba8e2d64a61672e41
    resource: repo://internal/httpapi/reading.go
  - id: openwiki-source-f4fe311530fdfee101d66d6c
    resource: repo://internal/reading/service.go
  - id: openwiki-source-98232253bc9f1a19e2e2ea6f
    resource: repo://web/src/lib/local-books/bindings.ts
  - id: openwiki-source-2fbbc4eee0c5f143046265a6
    resource: repo://web/src/lib/local-books/idb.ts
  - id: openwiki-source-2caa495e0e568610480f2e94
    resource: repo://web/src/lib/local-books/queue.ts
  - id: openwiki-source-e44299c05b38a1a7e38ba1bc
    resource: repo://web/src/lib/sync/client.ts
  - id: openwiki-source-20b463f1f5b873221b54fbce
    resource: repo://web/src/lib/sync/db.ts
  - id: openwiki-source-4f87e90043e49a3ef82f60fa
    resource: repo://web/src/lib/sync/engine.ts
  - id: openwiki-source-d355b39a214552af2524b91e
    resource: repo://web/src/lib/sync/library.ts
  - id: openwiki-source-faca8fc7f56037be5b2f8cce
    resource: repo://web/src/lib/sync/local-caches.ts
  - id: openwiki-source-0c429188dab7df850598790a
    resource: repo://web/src/lib/sync/state.ts
  - id: openwiki-source-a1bf5a67bdd15c4a74fef4f1
    resource: repo://web/src/lib/sync/types.ts
generated: { by: "pi", at: "2026-12-01T04:12:03.490Z" }
---

# Offline Library and Sync Engine

PandaLibrary is usable without a network connection: the reader can open
previously downloaded books, record progress, highlights, bookmarks, notes, and
settings, and reconcile everything later. The mechanism is deliberately simple —
an IndexedDB write-ahead outbox plus a monotonic server revision — rather than a
CRDT or a background daemon.

## Local Storage Map

Three IndexedDB databases plus cache storage, each with a distinct job:

| Store | Name | Contents |
| --- | --- | --- |
| Sync state | `pandalibrary-offline` | `meta` (active viewer, per-account pull cursor), `books` and `files` (downloaded book detail plus blobs), `outbox` (queued mutations, auto-increment sequence), `rows` (server-confirmed rows per account/entity/key) |
| Local books | `pandalibrary-local-books` | `bindings` (`[user_id, sha256] → book/book_file`, filename, format, last opened) and `queue` (progress writes captured while reading a file straight from disk) |
| Reader caches | `pandalibrary-ocr`, `pandalibrary-assets` | OCR results and resolved annotation asset URLs, plus Cache Storage entries for streamed ranges and rendered PDF pages |

Every sync record is keyed by account, so two users on the same browser cannot
read each other's cached rows, outbox entries, or downloads. `db.ts` refuses to
operate when the active viewer differs from the account being read or written
(`requireAccount`), and details are cached with a cap of 120 book-detail records;
covers are cached only when under 2 MiB.

## Activation and Identity

`activateOffline(viewer, offline?, verified?)` is the only entry point. It
installs browser listeners, verifies (unless the layout just did) that
`/auth/me` still returns the same user id, writes the active viewer, broadcasts
the account id over `BroadcastChannel`, and refreshes the outbox counters.

Two hard requirements are surfaced as errors instead of degrading silently:

- The **Web Locks API** must exist. All sync and activation work runs inside
  `navigator.locks.request('pandalibrary-session-and-sync', …)`, so multiple tabs
  cannot interleave a push/pull cycle or race a session change.
- IndexedDB must be usable; otherwise the app sets `available = false`, still
  works online (writes go straight to the API), and reports that offline storage
  is unavailable.

`deactivateOffline` writes a `pandalibrary.offline.signed-out` localStorage flag,
clears the active viewer, drops reader caches, and broadcasts the sign-out, so a
remembered offline session cannot outlive a real logout. `rememberedViewer`
returns nothing while that flag is set.

## Mutation Outbox

Any local change becomes a `SyncMutation`: an entity from `user_books`,
`reading_progress`, `highlights`, `bookmarks`, `page_annotations`, `notes`,
`user_settings`, or `reading_sessions`, an operation (`upsert` or `delete`), a
JSON `data` payload, a client `updated_at` in milliseconds, and either `id` or
`key` depending on the entity. The schema version is `SYNC_SCHEMA = 2`;
clients pull fully when their stored schema is older.

`queueMutation` appends to the outbox, refreshes counters, asks the service
worker to register background sync when possible, and schedules a debounced
foreground flush (1 second). Background Sync is treated as an optional
enhancement: if registration is refused, the foreground path still drains the
queue.

`saveMutation` is the "write now, report honestly" helper used by reader
controls. It deduplicates submissions per mutation object, pushes with a
push-only cycle when online, then reports `applied` or `queued`; a `stale` or
`rejected` result raises `SyncError` so the UI can tell the user the write did
not land. Offline, it returns `queued` immediately. `DurableProgressWriter`
coalesces progress writes and, on close, only requires durable local queueing —
waiting for a server round trip would make closing slow or fail on mobile
networks.

## Push/Pull Cycle

`synchronize(account, client?, now?, options?)` runs inside the session lock:

1. **Push loop.** Read pending outbox entries, build a batch bounded to 500
   mutations or ~1.9 MB of JSON, and POST `/sync/push`. Every request carries
   `X-PandaLibrary-Account`; the server answers `409` when the session belongs to
   a different account, which is translated into `AccountChangedError` and
   triggers a reload of the authenticated shell. Each response is validated to
   contain exactly one result per mutation, with unique indexes.
2. **Reconcile flag.** If any push result was `stale`, a pull always follows,
   because a lost acknowledgement must not be presented as a conflict.
3. **Pull.** Unless the caller asked for push-only, pull from the stored cursor.
   A **full** pull is forced when the cursor is 0, the stored schema is older than
   `SYNC_SCHEMA`, the last successful pull is 180 days old, or the outbox holds a
   `stale` entry that has not been conflict-checked yet.

Pull responses are validated defensively before being persisted: the returned
cursor must be an integer not lower than the requested one, every collection must
be present, each row must carry a revision within `(requested, cursor]` and a
parseable `updated_at`, keys must be unique, and rows must satisfy per-entity
shape checks. A protocol violation raises `SyncProtocolError` and leaves local
state untouched.

## Conflict Resolution

The server is the authority on ordering: each row carries a `rev` from the global
sync counter and an `updated_at`, applied last-write-wins inside the server's
push transaction. Push results are one of `applied`, `stale`, or `rejected`
(e.g. permanently purged annotations), and the client hands the outcome back to
the UI instead of pretending success.

Client-side reconciliation is per entity and derived, not stored twice: the
`rows` cache holds the last confirmed server state, and the reader replays
outbox mutations on top of it (`replayMutations`) to produce the state the user
should see, including their own unsent edits. Ordering rules are explicit —
progress mutations older than the current progress timestamp are skipped, page
annotations are ordered by their own clock with tombstones retaining the maximum,
notes support an optional colour so older clients still validate.

After a pull, `persistPull` cleans the outbox:

- `applied` entries are deleted.
- `stale` `reading_sessions` upserts are deleted, because session rows are
  append-only and an ID collision means the server already has it.
- Other `stale` entries are deleted only when the freshly pulled row proves the
  client's intent is already satisfied (`matchesSavedState`); otherwise they are
  kept for user review, and on a full pull marked `conflictChecked` so a single
  full resync does not re-trigger forever.

`ConflictsSettings.svelte` is the UI over that residue, offering retry
(`retryFailed`) and discard (`discardMutation`) for entries that remain in
conflict.

## Downloaded Books and Local Files

`sync/library.ts` mediates every catalog/reader read so offline behaves like a
first-class path:

- `loadBook` serves cached detail immediately, refreshes from the network when
  online, and caches it. `403`/`404` evict the local copy so a revoked library
  grant does not leave readable data behind; a network `TypeError` falls back to
  the cache.
- `loadFile` downloads through the validated API URL or reads the stored blob;
  `validatedBookFileUrl` pins the URL to the expected origin and path shape.
- `loadReaderState` merges server state and settings with locally queued
  mutations.
- `loadCover` accepts only `same-origin /api/v1/books/<id>/cover` URLs, refuses
  redirects and credentials in URLs, and caches only small covers.
- `downloadForOffline` requires the file to belong to the book, downloads blob
  and cover concurrently, runs a sync, saves the download, and asks for
  persistent storage.

Opening a book file the user has on disk (not downloaded through the app) is a
separate flow in `local-books/`: the browser hashes the file, `MatchPicker` (or
the by-hash/match API) resolves it to a catalog book, and a binding row records
`[user_id, sha256] → book_id + book_file_id`. Progress from that session goes
through `local-books/queue.ts`, which sends entries in creation order and stops at
the first failure so ordering is preserved and the next online event retries.

## Status and User Feedback

`offlineStatus` is a Svelte store exposing account, availability, connectivity,
pending count, issue count, syncing, and the last error message. It is refreshed
after every queue operation and sync, updated by `online`/`offline` events, and
re-checked when the service worker reports a completed background sync.

Reader-driven pulls are throttled separately: opening a reader pulls once, then
every 60 seconds while a reader is open, the tab is visible, and the browser is
online. Navigation and visibility changes trigger push-only runs unless a pull is
actually needed.

## Focused Tests

`sync/sync.test.ts`, `sync/state.test.ts`, `sync/client.test.ts`, and
`sync/state-annotations.test.ts` cover batching limits, protocol validation,
conflict reconciliation, replay ordering, and outbox cleanup using
`fake-indexeddb`. `local-books/local-books.test.ts` covers bindings and queue
ordering, and `sync/offline.e2e.ts` exercises the end-to-end offline flow in a
real browser. Server-side push/pull semantics are documented in
[Reading State and KOReader Sync](../systems/reading-state-and-kosync.md) and
tested in `internal/reading`.
