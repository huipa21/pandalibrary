---
type: concept
title: System Overview
description: Runtime composition of the PandaLibrary binary — how configuration, the data lock, migrations, the domain service graph, HTTP mounts, background workers, and the snapshot gate fit together from process start to graceful shutdown.
tags: [architecture, runtime, startup, shutdown, services]
verified:
  - by: openwiki/0.9.0
    at: 2026-12-01T04:12:03.490Z
sources:
  - id: openwiki-source-f5a834a3d3e237fb790491d9
    resource: repo://cmd/pandalibrary/main.go
  - id: openwiki-source-a009d602e55f848ea26930dd
    resource: repo://internal/app/app.go
  - id: openwiki-source-b15243d013214d9701c351f7
    resource: repo://internal/app/healthcheck.go
  - id: openwiki-source-a8910515ddd14810ad43f5c1
    resource: repo://internal/config/config.go
  - id: openwiki-source-c3f97a6f0bc4acb5d28f53d3
    resource: repo://internal/importer/service.go
  - id: openwiki-source-312473d40a57d2b1f53a648a
    resource: repo://internal/jobs/maintenance.go
  - id: openwiki-source-044420d4efb834ff06fcdda9
    resource: repo://internal/jobs/scheduler.go
  - id: openwiki-source-caf467467bf23d93e1e0e4d0
    resource: repo://web/embed.go
generated: { by: "pi", at: "2026-12-01T04:12:03.490Z" }
---

# System Overview

PandaLibrary is one Go binary that embeds its web build, serves an HTTP API plus a
static SPA, and runs its own background workers in-process. There is no external
database server, message broker, or worker container: the deployment unit is the
process plus a data directory.

## Command Surface

`cmd/pandalibrary/main.go` dispatches on the first argument. With no argument (or
a leading flag) it runs `serve`; otherwise it accepts `healthcheck`, `version`,
`user create|reset-password`, `migrate status|up|down-to|new|sum`, and
`restore`. Every command that touches the database or the data directory
acquires the same data lock, so a CLI operation cannot run concurrently with a
serving process. `serve` converts SIGINT/SIGTERM into context cancellation, which
drives the graceful shutdown described below.

## Composition in `internal/app`

`newApplication` builds the whole runtime in a fixed order, unwinding cleanly on
error:

1. **Normalize configuration** — defaulting `BookheapDir` to `<data-dir>/bookheap`.
2. **Acquire the data lock** (`<data-dir>/backups/.lock`) so one process owns the
   data directory.
3. **Apply a staged restore** if a restore journal is pending, *before* opening
   anything else.
4. **Create runtime directories** — data, `files`, `covers`, `assets`, `tmp`,
   `backups`, the drop directory, and the bookheap directory, all `0750`.
5. **Re-validate the bookheap path** now that directories exist, resolving
   symlinks: the heap may not equal or contain the data directory, and may not
   overlap the drop directory or any managed storage subdirectory (`files`,
   `covers`, `assets`, `tmp`, `backups`).
6. **Open the database** and **run migrations** (see
   [Database, Schema, and Migrations](./data-and-migrations.md)).
7. **Open the embedded web build** (`web/embed.go` embeds `build/`).
8. **Create the scheduler**, **authentication service** (logging a one-time setup
   token at warn level when no users exist), **blob store**, and **maintenance**
   service; register maintenance jobs and guard the bookheap directory against
   cleanup sweeps.
9. **Construct domain services** in dependency order: catalog → metadata,
   reading, annotation assets, notes export, KOReader sync, search, stats,
   display, dictionary (with an optional on-disk cache), wordbooks, words, and
   OPDS.
10. **Construct ingestion services**: the importer (drop watcher + import
    workers) and the bookheap staging service, both sharing the catalog and blob
    store.
11. **Build the router** with one mount per domain, then wrap it in the snapshot
    gate.
12. **Mark the application ready.**

Because every service is constructed against explicit `*sql.DB` and blob handles,
the graph is observable in one function rather than assembled by a DI framework.

## The Snapshot Gate

`newApplication` owns a `sync.RWMutex` shared with backups, maintenance, the
importer, and the bookheap service. The wrapped HTTP handler takes `RLock` for
every request except `/api/v1/admin/backups` and its subtree; backup creation
takes the exclusive `Lock`, which means it waits for in-flight requests to drain
and blocks new ones for the duration of a full-data snapshot. Maintenance jobs
take `RLock` while running, so they never overlap an exclusive snapshot but still
coexist with normal traffic. The backup routes are deliberately excluded so the
request that *starts* a backup does not deadlock behind its own read lock.

The rule to remember: **anything that needs a consistent view of database plus
files must hold the exclusive gate.**

## Serving and Background Work

`run` constructs the application, listens, and delegates to `serve`, which starts
work in this order:

1. `scheduler.Start(ctx)` — one goroutine per registered periodic job.
2. `importer.Start(ctx)` — resumes interrupted import jobs, recovers manifests
   and hooks, then starts the drop watcher, two import workers, and the
   recovery worker.
3. `http.Server` with `ReadHeaderTimeout` 5s and `IdleTimeout` 60s, serving the
   already-built handler.
4. A log line announcing the actual listener address.

The scheduler requires all jobs to be registered before it starts and rejects
duplicates. Each job runs on its own ticker with error logging; jobs that
overrun simply run again on the next tick. Maintenance adds a per-job run state
(`accepted`/`running`/`completed`/`error`) with a timeout and a "skip if already
running" guard, which is what the admin maintenance API reports.

Failure handling is deliberate: if the scheduler starts but the importer fails to
start, the scheduler is stopped before returning, and the listener is closed. The
HTTP server is only reachable after migrations and ingestion prerequisites are
healthy.

## Shutdown Order

On context cancellation (or a server error), `serve` first flips readiness to
false so `/healthz` returns 503 for load balancers, then shuts the HTTP server
down with a 10-second budget, force-closing if graceful shutdown overruns. It
then stops, each with its own bounded context:

1. `maintenance.Stop` — cancels accepted runs and waits.
2. `importer.Stop` — cancels workers and waits for them to leave transactions.
3. `bookheap.Close` — stops scans and waits.
4. `scheduler.Stop` — cancels tickers and waits.

`application.close` mirrors the same sequence for the startup-failure path and
adds dictionary cache close, database close, and data-lock release. Importer and
bookheap are stopped *before* the database closes so no worker can touch a closed
handle; the dictionary cache is a separate SQLite file and is closed separately.

## Configuration Surface

`config.Config` is the only runtime settings object. Flags take precedence over
environment defaults, which are `PANDA_DATA_DIR`, `PANDA_LISTEN`, `PANDA_DROP_DIR`,
`PANDA_BOOKHEAP_DIR`, `PANDA_DROP_POLL`, `PANDA_BASE_URL`,
`PANDA_TRUSTED_ORIGINS`, `PANDA_TRUSTED_PROXIES`, `PANDA_MAX_UPLOAD_MB`,
`PANDA_METADATA_ONLY_IMPORT`, `PANDA_LOG_LEVEL`, and
`PANDA_DEV_FRONTEND_PORT`. Parsing rejects empty data directories, invalid
listen addresses, drop-poll intervals that are non-zero but under one second,
malformed base URLs, invalid trusted origins/proxies, non-positive or
overflowing upload limits, and non-boolean import flags. Migration
auto-run/backup switches (`PANDA_AUTO_MIGRATE`, `PANDA_MIGRATE_BACKUP`) live with
the migration runner instead.

Deployment-specific detail — container image, compose, dev hot reload — is in
[Deployment and Configuration](../operations/deployment-and-configuration.md).

## Health

`/healthz` answers 503 until `ready` is set and afterwards pings the reader pool
with a 2-second deadline. The `healthcheck` command probes the loopback listener
directly (never the public base URL), refuses port `0`, disables proxying and
keep-alives, disallows redirects, and requires `200`. The container image uses
that command as its `HEALTHCHECK`.

## Focused Tests

`internal/app/app_test.go` covers construction order, readiness, and shutdown;
`internal/app/healthcheck.go` has dedicated tests for host normalization and
failure paths. Mount-level smoke tests (`opds`, `search`, `shelves`,
`wordbooks`, `dictionary`, `display`, `export`, `reviews`, `admin users`,
`backups`, `version`) assert that each service is actually wired into the
router.
