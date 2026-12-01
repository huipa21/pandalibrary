---
type: concept
title: Scheduler and Maintenance Jobs
description: The in-process scheduler and the maintenance jobs it runs — what each job deletes or rewrites, how runs are bounded, serialized against snapshots, guarded against user-content directories, and triggered on demand.
tags: [jobs, maintenance, scheduler, cleanup, operations]
verified:
  - by: openwiki/0.9.0
    at: 2026-12-01T04:12:03.490Z
sources:
  - id: openwiki-source-f55cb2453f4d35ccc2459ddf
    resource: repo://internal/httpapi/maintenance.go
  - id: openwiki-source-312473d40a57d2b1f53a648a
    resource: repo://internal/jobs/maintenance.go
  - id: openwiki-source-044420d4efb834ff06fcdda9
    resource: repo://internal/jobs/scheduler.go
generated: { by: "pi", at: "2026-12-01T04:12:03.490Z" }
---

# Scheduler and Maintenance Jobs

PandaLibrary runs all periodic work in-process. `internal/jobs` provides two
pieces: a generic `Scheduler` (one goroutine per job, its own ticker) and a
`Maintenance` service that registers concrete jobs, tracks their run state, and
enforces the bounds that make them safe to schedule.

## Scheduler

`NewScheduler` validates its logger. `Register(name, interval, run)` rejects an
empty or duplicate name, a non-positive interval, a nil function, and any
registration after `Start` — so the full job set is knowable at boot.
`Start` launches one goroutine per job; each runs immediately, then on its ticker,
logging failures without stopping the others. `Stop` cancels and waits for the
whole group under a context.

There is no persistence, priority, or retry: a job that is slow simply starts
again on its next tick, and the per-job run-state guard in `Maintenance` prevents
overlap.

## Maintenance Service

`NewMaintenance` requires a context, writer and reader pools, the blob store, the
data directory, the drop directory, and a logger. It resolves and symlink-clears
the drop directory, creates an annotation-assets service, and pre-registers every
job so `Jobs()` can report them before the scheduler starts.

`Register(scheduler)` refuses to run twice. `RunNow(name)` accepts one on-demand
run and returns the accepted `RunStatus`, `ErrUnknownJob`, `ErrJobRunning` when
that job is already in flight, or `ErrJobStopped` before registration or after
shutdown. `Jobs()` returns name, interval string, derived status (`idle` or the
last run's status), and the last run record (`accepted_at`, `started_at`,
`completed_at`).

Each execution carries a **5-minute timeout**, is cancelled when the service
shuts down, transitions `accepted → running → completed|error`, and runs under the
snapshot gate's **read lock** when a gate is configured. That last detail is the
safety property: maintenance never overlaps an exclusive full-data snapshot, but
it does run alongside normal requests. Scheduled runs that would overlap an
in-flight run of the same job are skipped silently; manual runs get `409`.

## Registered Jobs

| Job | Interval | What it deletes or rewrites |
| --- | --- | --- |
| `cleanup-expired` | 1h | Deletes expired sessions and expired `metadata_cache` rows; prunes completed/duplicate/failed `import_jobs` older than 30 days; removes note and highlight FTS entries for tombstones older than 180 days; deletes bookmark tombstones older than 180 days that do not belong to a deleted book |
| `wal-checkpoint` | 5m | `PRAGMA wal_checkpoint(PASSIVE)` — folds WAL frames into the main database when not blocked |
| `optimize` | 24h | `PRAGMA optimize` — refreshes SQLite's query-planner statistics |
| `fts-check` | 24h | FTS5 `integrity-check` on `books_fts`, `highlights_fts`, `notes_fts`; fails loudly if an index is inconsistent |
| `orphan-sweep` | 24h | Deletes unreferenced blobs under `files`, `covers`, `assets` older than 24h, bounded to 1000 removals and 100 000 scanned entries per run |
| `annotation-assets-gc` | 24h | Deletes unused annotation-asset ownership rows older than 24h in batches of 100 (≤ 10 batches) and the blob only when no owner remains |
| `backup` | 24h | Writes `backups/maintenance-<timestamp>-<nonce>.db` and prunes to the newest 7 such files |

Nothing in this list deletes user-authored content that is still referenced. The
two destructive-by-nature jobs are carefully restricted:

- **`cleanup-expired`** never removes a row that sync clients still need: notes and
  highlights lose their *search entries* after 180 days, and bookmark tombstones
  survive when their book is soft-deleted (the trash path owns that decision).
  Import history keeps the highest job id and any job whose manifest file still
  exists in `tmp/imports/`, so purged ids are never reused.
- **`orphan-sweep`** re-checks references inside a write transaction immediately
  before deleting, so a blob referenced by `book_files`, `books.cover_sha256`,
  `annotation_assets`, a bookheap item, or a pending import is skipped.

Blob reclamation rules and the 24-hour grace period are documented in
[Storage Layout and Content-Addressed Blobs](../architecture/storage-and-blobs.md).
Snapshot creation and retention are documented in
[Backups, Restore, and Data Locking](./backup-and-restore.md).

## Guarded Directories

`GuardDirectory(path)` registers a user-content directory — the application
registers the bookheap — that orphan sweeping must never treat as, or overlap
with, a storage root. Paths are absolutized and symlink-resolved. Before scanning
a root, `orphan-sweep` skips the whole category when the resolved root overlaps
the drop directory or any guarded directory. Combined with the config-level
bookheap validation, this is what keeps an operator's staging folder from being
emptied by a scheduled job.

## On-Demand Runs

`GET /api/v1/admin/maintenance` lists jobs; `POST
/api/v1/admin/maintenance/{job}` accepts a run and answers `202` with the run
record. Both require an admin session, and the POST is cookie-origin protected.
Errors map cleanly: unknown job → `404`, already running → `409`, service stopping
or stopped → `503`.

Because the response is the *accepted* run record, an operator polls the same list
endpoint to observe `running` and then `completed`/`error`. A run that exceeds the
5-minute timeout is recorded as an error, and its in-flight work is cancelled via
the context.

## Configuration Interactions

- The backup job requires a writable `<data-dir>/backups` and refuses to treat a
  symlinked `backups` directory as valid.
- The orphan sweep scans inside `os.Root`s, so a symlinked storage root cannot
  redirect a scan outside the data directory.
- `PANDA_DROP_DIR` and `PANDA_BOOKHEAP_DIR` feed both the guarded-directory set and
  the bookheap path validation, so relocating them keeps sweep protection.
- Jobs run with the writer pool's single connection; a long job blocks other
  writes for its duration, which is why every job is bounded and checkpointing is
  passive.

## Focused Tests

`internal/jobs/scheduler_test.go` covers registration rules, start-once, and
shutdown. `internal/jobs/maintenance_test.go` covers run-state transitions,
overlap rejection, timeouts, guarded directories, and job-specific behaviour
(hourly cleanup cutoffs, FTS checks, checkpoint, optimize, backup publication and
retention). `internal/jobs/annotation_assets_test.go` covers annotation-asset GC
and orphan-sweep behaviour (grace periods, reference re-checks, guarded roots) in
detail.
