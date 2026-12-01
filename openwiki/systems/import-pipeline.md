---
type: concept
title: Import Pipeline and Bookheap
description: How files become books — the three import sources, format sniffing and extraction with timeouts, the persisted job manifest, duplicate detection, cover publication inside or outside the catalog transaction, cleanup, and the admin bookheap staging area.
tags: [import, ingestion, extraction, duplicates, bookheap, pipeline]
verified:
  - by: openwiki/0.9.0
    at: 2026-12-01T04:12:03.490Z
sources:
  - id: openwiki-source-ff5fb058647c82b10c85eb6e
    resource: repo://internal/bookheap/assign.go
  - id: openwiki-source-7a457edffb75b3c54a13049a
    resource: repo://internal/bookheap/scan.go
  - id: openwiki-source-27fee69f0dddaa8b4e440ce1
    resource: repo://internal/bookheap/service.go
  - id: openwiki-source-6058b4860e77e61b330a7779
    resource: repo://internal/bookheap/upload.go
  - id: openwiki-source-0423dbd47b072c31d8a82dd5
    resource: repo://internal/extract/registry.go
  - id: openwiki-source-a28b6086c3538700e3f06d8f
    resource: repo://internal/extract/sniff.go
  - id: openwiki-source-491a216070ef3bd24019fa59
    resource: repo://internal/importer/hook.go
  - id: openwiki-source-ee1f12b60cb599088f1713c3
    resource: repo://internal/importer/pipeline.go
  - id: openwiki-source-c3f97a6f0bc4acb5d28f53d3
    resource: repo://internal/importer/service.go
  - id: openwiki-source-9d97102fa1b4ae11ad23cd48
    resource: repo://internal/importer/watcher.go
generated: { by: "pi", at: "2026-12-01T04:12:03.490Z" }
---

# Import Pipeline and Bookheap

`internal/importer` turns a byte stream into a catalog book. `internal/extract`
decides what the bytes are. `internal/bookheap` is an admin staging area whose
files are also imported through the same pipeline.

## Three Sources, One Pipeline

| Source | Trigger | Library | Notes |
| --- | --- | --- | --- |
| `upload` | `POST /api/v1/uploads` then attach to a library, optionally to an existing book | Chosen by the admin | Carries the uploader as `user_id`, applies the requested `public`/`private` visibility |
| `drop_folder` | Files appearing in `<drop-dir>` (or `<drop-dir>/<library-slug>/`) | Root → default library, subfolder → library by slug | Files are staged, imported, then moved/deleted |
| `bookheap` | Admin bulk staging plus assignment | Chosen at assignment time | Uses the hook interface for lifecycle callbacks |

All three converge on `ImportJob` rows claimed by workers. The `source` column
distinguishes them, and only `bookheap` jobs invoke hooks.

## Staging and Limits

`Stage` copies the stream through `io.LimitReader(reader, MaxBytes+1)` into
`tmp/book-<token>` while computing the SHA-256 and KOReader partial MD5 (see
[Storage Layout and Content-Addressed Blobs](../architecture/storage-and-blobs.md)).
A size exceeding the configured limit returns `catalog.ErrTooLarge` and removes
the staged file, so an oversized upload never lingers. `Discard` removes a staged
file after a cancelled or rejected request.

`ValidFilename` rejects empty names, names over 255 bytes, invalid UTF-8, `/ \ :
< > " | ? *`, leading/trailing whitespace, trailing dots, and control characters —
the same rule the drop watcher and bookheap apply.

## Format Detection and Extraction

`extract.Sniff` reads a 4 KiB prefix and identifies the format by signature, never
by extension:

- `%PDF-` → `pdf`.
- `BOOKMOBI` at offset 60 → Palm database parsing: validates the record table,
  record offsets (monotonic, inside the file), and the MOBI header, then reads the
  version and a 1 MiB "KF8 boundary" probe to distinguish `azw3` from `mobi`.
- `PK\x03\x04` → ZIP: `epub`, `cbz`, or `fbz` by inspecting entries.
- XML root probing up to 64 KiB → `fb2` (with encoding detection via
  `x/net/html/charset`).
- Anything else → `ErrUnsupportedFormat`.

Inputs above the extract package's compressed/uncompressed caps are rejected
before any parsing with `ErrTooLarge`.

The `Registry` dispatches to registered extractors for `epub`, `pdf`, `mobi`,
`fb2`, and `cbz` (`azw3`/`fbz` share the MOBI/ZIP handlers). Each extraction runs
in its own goroutine under a **10-second default timeout** (configurable per
registry) with panic recovery, so a malicious or broken file cannot hang a worker
or crash the process: the outcome is `ErrTimeout`, `ErrExtractorPanic`, or the
extractor's own error. Duplicate registration is an error, and an unregistered
format reports `ErrNotRegistered` wrapped around `ErrUnsupportedFormat`.

Extractors return `Metadata` — title, subtitle, authors with roles and `file_as`,
language, publisher, date, description, identifiers, tags, series plus index, page
count, and raw cover bytes — plus safety limits enforced inside each handler.

## The Manifest

Every job has a manifest at `<data-dir>/tmp/imports/<job id>.json` (`0600`),
written with a fsync before the job is wakeable. It holds the staged book
(token, hash, size, partial MD5), target book id, requested visibility, the drop
path plus its size and mtime, an optional failure string, and an opaque `hook`
payload.

The manifest is what makes imports survivable:

- A crash or restart loses nothing: `Start` re-reads manifests and re-queues the
  jobs.
- A pre-recorded failure (for example a staging error after the job was queued) is
  replayed as the job's error instead of re-importing.
- Windows-style separators are normalized on read, so a full-data restore on
  another platform can still resume drop cleanup.

## One File, End To End

1. **Queue.** A worker wakes (or the API enqueues directly). A row is inserted in
   `import_jobs` with `status = pending`, and the manifest is written.
2. **Claim.** `ImportClaim` takes one pending row atomically. The whole
   claim → process → release cycle runs under the **snapshot gate's read lock**, so
   an exclusive backup cannot interleave with an import.
3. **Duplicate check (early).** `finishDuplicate` looks for an existing
   `book_files.sha256` in the same library. If found, the job is finished as
   `duplicate` with `duplicate_of_book_id` and no further work happens — a
   duplicate never publishes a blob or creates rows.
4. **Sniff + extract.** The staged file is opened by token; `Sniff` then
   `Registry.Extract` produce the format and metadata.
5. **Cover.** Extracted cover bytes are normalized to full + 400 px JPEGs and
   published to the cover tree **before** the database transaction, keyed by the
   full JPEG's hash. A cover failure fails the import rather than producing a
   book without its cover.
6. **Publish the book blob.** Unless `PANDA_METADATA_ONLY_IMPORT` is set, the
   staged file is hard-linked into `files/<shard>/<sha>.<format>`.
7. **Duplicate re-check + catalog write.** A second transaction re-runs the
   duplicate check (another import may have won the race), then creates the book:
   title (falling back to the filename, then "Untitled"), series and index,
   authors with roles/positions, tags, identifiers normalized to supported schemes,
   page count, cover hash with `cover_source = 'file'`, and one
   `book_field_sources` row per populated field recording the uploader.
   Uploads then set owner and visibility.
8. **File row + index + hook.** `book_files` is inserted, `search.IndexBook`
   updates FTS, and a `bookheap` hook (if any) runs **inside the same
   transaction** — its error rolls the whole import back.
9. **Finish.** Status becomes `imported` with the book id.

Metadata-only import is a real mode: books get metadata, cover, and a file row is
still written (the size/hash/original name come from staging), but the blob is not
published. It exists for library catalogs that reference books without hosting
their bytes.

### Identifier normalization

Extracted identifiers are mapped onto the schemes the catalog accepts: `urn:uuid:`,
`urn:doi:`/`doi:`, and rearranged aliases (`amazon`/`mobi-asin` → `asin`,
`google` → `googlebooks`). ISBN identifiers and unknown schemes are **dropped**
rather than failing the import, and values are capped at 2048 bytes.

## Failure and Duplicate Paths

- Any error before step 9 finishes the job as `failed` with `safeError(err)`:
  absolute data/drop paths are replaced with `[storage]`/`[drop]`, control
  characters are stripped, and the message is truncated to 2048 bytes. The raw
  error is logged at the same time.
- A failed job keeps its staged file until cleanup removes it, and the manifest is
  removed last.
- Duplicates are recorded, not discarded silently: `duplicate_of_book_id` links to
  the existing book, and history marks `book_deleted` when that book was later
  purged (`import_jobs.book_id` is `ON DELETE SET NULL`).
- History listing is admin-only, id-cursor paginated (limit 1–100, search ≤ 256
  bytes), and clears `book_id`/`duplicate_of_book_id` for books the viewer can no
  longer see — an import record cannot leak a hidden book's existence.
- Cleanup after success or failure removes the staged blob, then the manifest, then
  (for drop sources) the drop file — but only if the drop file is still the same
  file with the same size and mtime; otherwise it is preserved and logged as
  "preserving replaced drop source".
- A staging failure during the drop scan is itself enqueued as a failed job
  carrying `input.Failure`, so a broken drop file leaves a visible record instead
  of disappearing.

## Drop Folder Semantics

The watcher uses `fsnotify` on the drop root plus each library-slug subdirectory;
if watching fails and `PANDA_DROP_POLL` is set it degrades to polling, and if
polling is disabled the failure is fatal at construction.

- A candidate must be stable for **3 seconds** (unchanged size and mtime, re-checked
  every 250 ms) before it is queued, so partially copied files are ignored.
  Polling mode rescans on its interval and applies the same stability rule.
- `.part`, `.crdownload`, `.tmp`, hidden files, and non-regular files are ignored;
  symlinked subdirectories are refused and traversal is confined to an `os.Root`.
- The default library receives files at the drop root; other libraries receive
  files in a subdirectory matching their slug.
- Before staging, the file is `Lstat`ed, opened, and compared with `os.SameFile`;
  the same comparison (plus size and mtime) runs again after staging. A file
  replaced mid-copy is rejected and the failed attempt is discarded rather than
  imported as the wrong book.
- Successful imports delete the drop file and always remove the staged token. A
  `duplicate` or `failed` drop file is hard-linked into `drop/.duplicates/` or
  `drop/.failed/` as `<job id>-<name>` before the original is removed, and a failed
  one also gets a sibling `.error.txt` with the sanitized error. Archiving reuses the
  staged file identity check: a changed drop file is preserved, not archived.
- The watcher pauses while the app is shutting down and on the snapshot gate, so a
  backup cannot observe a half-staged drop file.

## Bookheap

The bookheap is an admin-only staging folder on disk (validated at config and
startup to never overlap the data directory, drop directory, or storage roots —
see [Deployment and Configuration](../operations/deployment-and-configuration.md)).
It behaves like a catalog of *candidates*:

- **Scan** walks the heap (bounded depth, `os.Root`-confined, regular files only,
  settle-time aware), and for each new or changed file sniffs the format, extracts
  metadata, and records status `ready`, `duplicate`, or `invalid`. Unchanged files
  whose size and mtime match are counted as `unchanged`; files modified within the
  settle window are `in progress`; files queued or importing are not re-examined.
- A file that disappears has its item removed by `removeMissing` after the walk,
  guarded by the same stat comparison.
- **Upload** (`Receive`) accepts an admin-supplied file, inspects it immediately,
  rejects duplicates both against library files and other heap items
  (`DuplicateError` with exactly one of `book_id`/`item_id`), and lets the admin set
  library and visibility (`public`/`private`) before `Commit` places it in the heap.
- **List/Get** paginate with a status-plus-query cursor key and expose covers
  through the shared cover path, so the UI shows candidate covers before import.
- **Assign** takes ids, a target library, and optional shelves; each item is staged
  and queued as a `bookheap` job with a hook payload carrying the shelf
  information. Assignment re-checks that the item is still assignable, records
  skipped items with a reason code (changed file, duplicate, busy), and the hook's
  `Imported` runs inside the catalog transaction so shelves are attached atomically
  with the book.
- **Delete** removes heap items (and their files) when nothing is queued or
  importing for them; "busy" items are reported back per id rather than failing the
  whole batch.

Item statuses are `ready`, `duplicate`, `invalid`, `queued`, `importing`, and
`failed`. The admin UI's `/bookheap` route drives scans, uploads, and assignment;
`Assign` and `Delete` are batch endpoints that return one result per id so partial
success is explicit.

## Lifecycle Hooks

`SetHook(source, hook)` is restricted to `bookheap` and must be called before
`Start`. `Hook` has four points: `Started` (job claimed, before work), `Imported`
(inside the book-creating transaction, must use only that `tx`), `Finished` (after
any terminal status, including jobs finished before a restart, before cleanup), and
`Recover` (once at startup, after manifest recovery, before workers).

Hooks run under a 30-second timeout. `Imported` returning an error rolls back the
entire import — book, file row, index, and shelves — which is what keeps a failed
assignment from leaving a half-imported book.

## Concurrency and Shutdown

Two sequential workers claim jobs, so imports never race each other on the same
row. Every claim and every drop-folder queue operation holds the snapshot gate's
read lock. `Stop` cancels the run context, waits for workers to leave their
transactions, and only then does the application close the database (see
[System Overview](../architecture/overview.md)).

## Focused Tests

`internal/extract/extract_test.go` covers signature detection, limits, timeouts,
panics, and per-format metadata extraction from fixtures. `internal/importer`
tests cover upload/queue validation, duplicate handling, drop watcher stability and
cleanup decisions, manifest recovery, and metadata-only import;
`visibility_test.go` asserts import history cannot leak hidden books.
`internal/bookheap` tests cover scanning, upload/dedup, assignment results, deletion
guards, and visibility.
