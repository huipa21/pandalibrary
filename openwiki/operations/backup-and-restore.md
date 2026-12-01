---
type: concept
title: Backups, Restore, and Data Locking
description: The PandaLibrary data directory lock, full-data archive format with manifest and checksums, age passphrase encryption, VACUUM INTO snapshots taken behind the exclusive gate, and the staged offline restore with journal recovery.
tags: [backup, restore, encryption, lock, operations, data-safety]
verified:
  - by: openwiki/0.9.0
    at: 2026-12-01T04:12:03.490Z
sources:
  - id: openwiki-source-f5a834a3d3e237fb790491d9
    resource: repo://cmd/pandalibrary/main.go
  - id: openwiki-source-a009d602e55f848ea26930dd
    resource: repo://internal/app/app.go
  - id: openwiki-source-b74ff260b91808b6d97df616
    resource: repo://internal/backup/backup.go
  - id: openwiki-source-f7e31a4b3797fdcc365edc02
    resource: repo://internal/backup/encryption.go
  - id: openwiki-source-786c576a7c9b360c38fb3175
    resource: repo://internal/backup/lock.go
  - id: openwiki-source-706cfffff4ee9f6761fedfd2
    resource: repo://internal/backup/restore.go
  - id: openwiki-source-85067a71ddb42ce49a088b95
    resource: repo://internal/httpapi/backups.go
  - id: openwiki-source-312473d40a57d2b1f53a648a
    resource: repo://internal/jobs/maintenance.go
generated: { by: "pi", at: "2026-12-01T04:12:03.490Z" }
---

# Backups, Restore, and Data Locking

PandaLibrary treats its data directory as the unit of durability. Backups
therefore capture the database **and** every blob root together, and restore
replaces them as a set. `internal/backup` owns all of it; `internal/jobs` only
schedules database snapshots, and `internal/httpapi/backups.go` only exposes
admin-triggered create/download/stage operations.

## Single-Process Data Lock

`backup.Acquire(dataDir)` creates `backups/.application.lock` (`0600`, refusing a
non-regular file or symlinked directory) and takes an exclusive OS file lock
(`flock` on Unix, `LockFileEx` on Windows). Every entry point that mutates data
takes it: `serve`, `migrate`, `user`, `restore`, and the health-unrelated CLI
commands. A second process gets
`data directory is in use (stop the other PandaLibrary process)`.

The lock is deliberately taken before SQLite opens, so a restore or migration can
never race a serving instance, and released only when the process closes it.

## Full-Data Archive Format

A backup is a tar archive, gzip-compressed, then age-encrypted, named
`full-<UTC timestamp>-<random token>.tar.gz.age`. Inside:

| Entry | Notes |
| --- | --- |
| `pandalibrary.db` | `VACUUM INTO` snapshot, `0600` |
| `files/`, `covers/`, `assets/`, `tmp/`, `bookheap/`, `drop/` | Whole trees, directories preserved |
| `manifest.json` | Version 1 plus `{path: {size, sha256}}` for every file |

Bounds are explicit: archive ≤ 16 GiB compressed, ≤ 64 GiB expanded data,
≤ 16 GiB per file, ≤ 100 000 entries, manifest ≤ 32 MiB. Every entry name must
pass `safePath` — valid relative paths, no backslashes, colons or NULs, no
trailing dot or space, no Windows device names, ≤ 32 path segments — and
`allowedPath` restricts the archive to the database, the manifest, and the six
known roots.

Creation is carefully conservative about concurrent mutation. Each file is
opened relative to an `os.Root` for its tree, then compared with `os.SameFile`
before writing and re-stat'ed afterwards; a file whose size or mtime changed
during the copy aborts the backup instead of producing a torn archive. Directory
fsyncs and a rename publish the verified archive, so a partially written backup
never appears under its final name.

**Nothing is trusted without a read-back.** After writing, `Create` calls the same
validator used for restores, so a saved backup has already proven that it
decrypts, expands, matches its manifest checksums, contains all six roots, and
holds a coherent database.

## Encryption

Encryption uses `filippo.io/age` scrypt recipients with the operator-supplied
passphrase. The passphrase must be 12–1024 characters (counted as runes, after a
byte-length cap); shorter or longer values produce
`ErrPassphrase` ("missing, too short, or incorrect"), and the same sentinel is
returned when decryption fails — the API deliberately does not distinguish a
wrong passphrase from a corrupt archive.

`decryptReader` sniffs the age header, so legacy plaintext `.tar.gz` archives
remain restorable while `IsEncryptedFile` reports whether an upload needs a
passphrase at all.

## Validation and Reference Checking

`validate` is the gate for both read-back and restore staging:

1. Decrypt if needed, read gzip with multistream disabled, and require the gzip
   footer plus zero tar padding to be consumed with no trailing data.
2. Enforce `safePath`/`allowedPath`, uniqueness (case-insensitively), entry count,
   per-file and total size limits, and allow only regular files, directories, and
   `path`/`mtime` PAX records.
3. Reject case-colliding paths, directory/file collisions, and nonzero-size
   directory entries.
4. Compare the actual `{size, sha256}` map against `manifest.json` exactly.
5. Require `manifest.json`, `pandalibrary.db`, and all six roots to exist.
6. Open the extracted database read-only (`mode=ro&immutable=1`) and run
   `PRAGMA integrity_check` (must be `ok`) and `PRAGMA foreign_key_check` (must
   return no rows).
7. Require the archive's schema version to equal the running binary's latest
   migration — a v1 archive from a different schema is rejected, so restore
   implies "same build or newer", never a silent downgrade.
8. Verify referenced media exist: every `book_files.sha256` + `format`,
   `books.cover_sha256`, and `annotation_assets.sha256` + `media_type` must have
   its expected blob path present. Unreferenced files are permitted.

Step 8 is the important one: a database-only archive that looks healthy would
otherwise restore into a library with missing book files.

## Creating a Backup From the Running Server

`Service.Create` serializes on an internal mutex and then takes the **exclusive
snapshot gate** (`*sync.RWMutex` shared with `internal/app`). The router wraps all
requests in `RLock` except `/api/v1/admin/backups`, which is exactly why those
routes bypass the wrapper: the request that starts a backup must not hold a read
lock while the backup waits for exclusivity. The result is that a backup captures
a quiescent library — no request, maintenance job, import, or bookheap scan is
mid-write.

Inside the gate it runs `VACUUM INTO` for the database snapshot, then walks the
roots above. Maintenance jobs use `RLock`, so they run alongside normal traffic
but never concurrently with an exclusive snapshot.

Admin endpoints: `GET /api/v1/admin/backups` lists archives, `POST` creates one
(with passphrase), `GET /api/v1/admin/backups/{name}` downloads it, and
`POST /api/v1/admin/backups/restore` uploads an archive to stage a restore. All
require an admin session and cookie protection on mutations.

## Staging a Restore

Restore is **offline and two-phase** by design; there is no online restore path.

1. Upload (or `pandalibrary restore --file … --data-dir … --confirm`) writes the
   upload to a temp file with a `MaxArchiveBytes` limit, decrypts if the payload
   is age-encrypted, re-applies the same size limit to the expanded archive, and
   validates it fully.
2. On success the archive is renamed to `backups/.pending-restore.tar.gz`. A
   pending restore already present returns `ErrPending`; nothing is applied yet.
3. The live data directory is still untouched, so a failed upload or a wrong
   passphrase changes nothing.

The CLI refuses to run without `--confirm` and holds the data lock while staging,
and it prints: restart the server with the same data/drop/bookheap configuration
to apply.

## Applying a Restore

`ApplyPending` runs at startup, **before SQLite is opened and before any worker
starts**, with the data lock held:

1. If `.restore-journal.json` exists, `recover` it first (see below).
2. If no pending archive exists, return.
3. Validate the pending archive, extracting into a work directory. Any failure
   aborts with `pending restore rejected; live data unchanged`.
4. Build a journal listing one replacement per target — `pandalibrary.db`,
   `-wal`, `-shm`, `-journal`, plus each of the six roots — recording `Target`,
   `New` (`.panda-new-<id>-<base>`), `Old` (`.panda-old-<id>-<base>`), and whether
   the target existed. Parents are created and verified first so every swap is a
   same-filesystem rename, symlink targets are refused, and the journal is fsynced
   **before any live path moves**.
5. Copy each archive entry into its `New` sibling; absent entries (WAL, SHM, and
   the rollback journal) are skipped so stale database sidecars cannot survive.
6. For each entry: rename the live target to `Old`, fsync the parent, rename `New`
   into place, fsync again.
7. Mark the journal `Committed` and fsync it, then `recover`: remove the pending
   archive, then delete all `New` and `Old` siblings.

Every failure path calls `recover` with the in-memory journal.

## Crash Recovery Rules

`recover` is intentionally asymmetric:

- **Not committed** — roll back: if `Old` exists, remove the live target and
  rename `Old` back (restoring a subsequent entry's predecessor when it was
  already swapped); if the target did not exist before and no `Old` exists,
  remove whatever is there. Then clean siblings and delete the journal.
- **Committed** — roll forward: the new data is authoritative; delete the pending
  archive and every sibling, then delete the journal.

If the journal cannot be written after the renames (e.g. the commit fsync fails),
startup returns an error requiring recovery rather than rolling back from an
in-memory state that may disagree with disk: the journal on disk decides.

## Scheduled Database Snapshots

Separately from full-data archives, the `backup` maintenance job runs daily and
writes `backups/maintenance-<UTC timestamp>-<nonce>.db`: `VACUUM INTO` a temp file,
reject an empty or non-regular result, run `PRAGMA quick_check` (must be `ok`),
fsync, then hard-link into the final name so an existing file is never
overwritten. Finally it prunes to the newest 7 `maintenance-*.db` files by mtime,
leaving full-data archives and other files in `backups/` alone. These snapshots
are database-only convenience copies — they are not restorable through the restore
path, which requires a full-data archive.

Job scheduling, manual triggering, and run status are documented in
[Scheduler and Maintenance Jobs](./maintenance-jobs.md). Migration-time snapshots
(`pre-migrate-…db`) are described in
[Database, Schema, and Migrations](../architecture/data-and-migrations.md).

## Operator Checklist

1. Stop the server (or accept the lock error telling you to).
2. For an archive restore: `pandalibrary restore --file <archive> --data-dir <dir> --confirm`, optionally `--passphrase-file`.
3. Start the server with the same `--data-dir`, `--drop-dir`, and
   `--bookheap-dir`, and let startup apply the pending restore before it serves.
4. Confirm `/healthz` and check the admin backup list.

Never edit files under `backups/` while a restore is pending, and never point
`--data-dir` at a directory another process has open — both are refused by
design, but neither can protect against an operator deleting the journal.
