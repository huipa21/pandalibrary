---
type: concept
title: Storage Layout and Content-Addressed Blobs
description: The PandaLibrary data directory contract — how book files, covers, and annotation assets are staged, hashed, published without overwriting, shared across catalog records, and reclaimed by the orphan sweep.
tags: [storage, blobs, content-addressing, files, covers, garbage-collection]
verified:
  - by: openwiki/0.9.0
    at: 2026-12-01T04:12:03.490Z
sources:
  - id: openwiki-source-b203e43a743c00420a699664
    resource: repo://internal/annotations/assets.go
  - id: openwiki-source-0b6da8b59845cc61d880d2b7
    resource: repo://internal/blobstore/assets.go
  - id: openwiki-source-ae7178ce644693628f9cc5ac
    resource: repo://internal/blobstore/doc.go
  - id: openwiki-source-fae2cb03ece038fb76137350
    resource: repo://internal/blobstore/store.go
  - id: openwiki-source-a6a8c05349c20ba736e2cafd
    resource: repo://internal/blobstore/write.go
  - id: openwiki-source-bf09c88e9a083e7d2f0d644e
    resource: repo://internal/catalog/doc.go
  - id: openwiki-source-70c341943a979aff2ecf9aaa
    resource: repo://internal/covers/covers.go
  - id: openwiki-source-5c8d165e4c8708c1d2565135
    resource: repo://internal/db/queries/assets.sql
  - id: openwiki-source-312473d40a57d2b1f53a648a
    resource: repo://internal/jobs/maintenance.go
generated: { by: "pi", at: "2026-12-01T04:12:03.490Z" }
---

# Storage Layout and Content-Addressed Blobs

Binary content lives outside the database in a content-addressed tree under the
data directory. `internal/blobstore` owns the layout and publication rules;
`internal/covers` produces normalized cover bytes; `internal/annotations` adds a
per-user ownership table for annotation images. Catalog rows reference blobs by
hash, never by path.

## Directory Contract

| Path | Contents |
| --- | --- |
| `pandalibrary.db` (+ `-wal`, `-shm`) | SQLite database |
| `files/<shard>/<sha256>.<format>` | Book binaries, one per unique content hash and format |
| `covers/<shard>/<sha256>.jpg` | Full normalized cover (long edge ≤ 1200) |
| `covers/<shard>/<sha256>-w400.jpg` | 400-pixel thumbnail variant |
| `assets/<shard>/<sha256>.<png\|jpg\|webp>` | Private annotation images |
| `tmp/` | Staging area for books (`book-<token>`) and cover temporaries |
| `drop/` | Import drop folder watched by the importer |
| `bookheap/` | Admin staging folder, guarded against cleanup and orphan sweeps |
| `backups/` | Database snapshots, full-data archives, and the data lock file |
| `dictionaries/` | Separate SQLite dictionary cache file |

`<shard>` is always the first two lowercase hex characters of the hash. Every
path is built from a validated 64-character lowercase SHA-256 digest plus a
whitelisted extension or media type, so no user-supplied name reaches the
filesystem. All file access goes through `os.Root` (`os.OpenInRoot`,
`os.OpenRoot`) and rejects non-regular files, so path traversal and symlink
escapes fail closed. Directories are created `0750`, blobs `0600`.

## Book Staging and Publication

Uploads never stream straight to their final path. `StageBook` writes to
`tmp/book-<32-hex-token>` while computing, in one pass:

- the full SHA-256 of the content, which becomes the blob key, and
- the KOReader partial MD5: the first 1 KiB plus up to 11 exponentially spaced
  samples, the digest KOReader uses to identify a document.

It rejects empty content, syncs the file, and returns a `StagedBook` describing
token, hash, size, and partial MD5. `PublishBook` then verifies that the staged
file still matches the recorded size and digest, and hard-links it into
`files/<shard>/<hash>.<format>`. If the destination already exists, it re-hashes
and compares instead of overwriting; an existing blob with different bytes is an
error, not a replacement. Publication is serialized by a single-permit
publication lock so the orphan sweep cannot race a link into place.

Covers take the same shape: `PublishCover` requires the SHA-256 of the full JPEG
to equal the supplied key, publishes full and thumbnail variants atomically, and
rejects zero-length thumbnails. Both variants get their modification time
refreshed on publication, which restarts the orphan grace window for a blob that
was previously unreferenced.

## Cover Normalization

`covers.Normalize` accepts JPEG, PNG, GIF, and WebP input up to 20 MiB and 20
million pixels, rejects anything else, decodes the image, and produces two JPEGs
at quality 85: the full cover scaled so its long edge is at most 1200 px, and a
400 px thumbnail. Scaling uses Catmull-Rom resampling, and transparent pixels are
composited onto white so covers never appear on a black backdrop. Images smaller
than the target edge are never upscaled. The resulting bytes (not the original
upload) are what get hashed and stored, so the same visual cover from different
sources dedupes only when the normalized bytes match.

## Annotation Assets

Annotation images are per-user private content, so they add an ownership table on
top of the shared blob tree. `Upload` enforces a 5 MiB cap, restricts media types
to PNG, JPEG, or WebP, verifies that `http.DetectContentType` agrees with the
declared type, decodes dimensions, and rejects images above 8192 px per side.
Assets are not re-encoded: the uploaded bytes are hashed and stored as-is, so
identical screenshots across users share one blob while ownership stays per user.

Ordering matters: publishing the blob happens before inserting the ownership row,
both inside the asset lock, so a crash can leave an unreferenced blob (swept
later) but never an ownership row pointing at missing bytes. Reads require an
ownership row for the requesting user, so the hash alone is not sufficient
authorization.

## Ownership Is Decoupled From Paths

The catalog owns books; the blob store owns bytes.

- A book belongs to exactly one library in the database, but its file blob path
  contains no library, user, or book identifier.
- Moving a book to another library therefore changes rows only; the blob is
  never copied or relocated.
- Two books in different libraries with identical content and format share one
  blob, and each keeps its own `book_files` row, title, and metadata.
- Deleting a book or file removes catalog rows but deliberately does not delete
  the blob, because other rows may still reference it. Reclaiming bytes is the
  orphan sweep's job.

This is why cross-library moves cannot corrupt another library's files and why
deletions stay fast and reversible (see
[Catalog, Libraries, and Visibility](../systems/catalog-and-visibility.md) and
[Import Pipeline and Bookheap](../systems/import-pipeline.md)).

## Orphan Reclamation

The `orphan-sweep` maintenance job reclaims unreferenced blobs. Its rules:

1. Scan only `files`, `covers`, and `assets`, each through `os.Root`, skipping a
   category when its resolved path overlaps the drop directory or a guarded
   directory such as the bookheap.
2. Consider only regular files whose names parse as `<64-hex>.<known
   extension>` in a valid two-hex shard directory matching the hash prefix.
3. Require a modification time older than a 24-hour grace period, so freshly
   staged or recently published content is never eligible.
4. Inside a write transaction, re-check references: `book_files.sha256`,
   `books.cover_sha256`, `annotation_assets.sha256`, bookheap item covers, and
   pending/processing import jobs.
5. Delete only under the publication lock, so a concurrent publish either lands
   before the check (and is seen as referenced) or after the delete (and
   recreates the blob).

Runs are bounded: at most 100 000 directory entries scanned and 1 000 candidates
removed per run, so a large data directory degrades into repeated bounded sweeps
instead of one unbounded filesystem walk.

Annotation assets have a second, ownership-aware reclamation path:
`annotation-assets-gc` deletes unused ownership rows older than 24 hours in
batches of 100 (up to 10 batches per run) under the asset lock, and removes the
blob only when no other owner row remains. Job scheduling and run status are
documented in [Scheduler and Maintenance Jobs](../operations/maintenance-jobs.md).

## Failure Behavior

Publication is link-then-verify: failures leave either the original staged file
or a verified identical destination, never a partial blob at a final path.
Temporary files live only under `tmp/`. A publication that loses a race is not an
error; a destination whose bytes differ from the expected digest is. Covers and
assets verify content hashes before publishing, and all readers treat a missing
or non-regular blob as an error rather than attempting repair.

## Focused Tests

`internal/blobstore` tests cover path validation, staging and partial-MD5
computation, publish/idempotency and conflicting-content rejection, and asset
lifecycle. `internal/covers/covers_test.go` covers limits, scaling, transparency
compositing, and no-upscale behavior. `internal/annotations/assets_test.go` and
`internal/jobs/annotation_assets_test.go` cover ownership, GC batching, and grace
periods; orphan-sweep behavior is exercised in
`internal/jobs/maintenance_test.go`.
