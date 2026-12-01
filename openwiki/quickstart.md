---
type: guide
title: Quickstart
description: What PandaLibrary is, the Go plus SvelteKit stack, how to build, run and test it, and a routing table into the rest of the wiki.
tags: [quickstart, orientation, build, test]
verified:
  - by: openwiki/0.9.0
    at: 2026-12-01T04:12:03.490Z
sources:
  - id: openwiki-source-f5a834a3d3e237fb790491d9
    resource: repo://cmd/pandalibrary/main.go
  - id: openwiki-source-4b100e092702dfdb8f1663d7
    resource: repo://deploy/dev.sh
  - id: openwiki-source-39b446fb18e7ddf4812ef534
    resource: repo://deploy/docker-compose.yml
  - id: openwiki-source-7bd911fdd3026b7b031a01e3
    resource: repo://go.mod
  - id: openwiki-source-a009d602e55f848ea26930dd
    resource: repo://internal/app/app.go
  - id: openwiki-source-ace468ec27b4d43127dc35d8
    resource: repo://internal/auth/service.go
  - id: openwiki-source-786c576a7c9b360c38fb3175
    resource: repo://internal/backup/lock.go
  - id: openwiki-source-bda24f0c1ec3b200046ff5e0
    resource: repo://internal/db/migrations/migrations.go
  - id: openwiki-source-e1c1ca2369f420bd106d9116
    resource: repo://internal/httpapi/dev_frontend.go
  - id: openwiki-source-f0d5fbdb35e4602ac2842bf9
    resource: repo://internal/httpapi/routes.go
  - id: openwiki-source-23775c3de52f3ab95a13cb8b
    resource: repo://README.md
  - id: openwiki-source-c0ccf059e722ac451cd9cf4d
    resource: repo://scripts/build-container.mjs
  - id: openwiki-source-84bf33f849f2a7d08e3c094c
    resource: repo://Taskfile.yml
  - id: openwiki-source-14e56945b7c632a3b335dcec
    resource: repo://web/package.json
  - id: openwiki-source-1eba5c0b32565281901851b2
    resource: repo://web/src/routes/%2Blayout.ts
  - id: openwiki-source-d9b28f691af698304a6f2f32
    resource: repo://web/vite.config.ts
generated: { by: "pi", at: "2026-12-01T04:12:03.490Z" }
---

# Quickstart

PandaLibrary is a self-hosted ebook library: one Go server with an embedded web
application, SQLite storage, background imports, a browser reader/PWA, OPDS 1.2,
and KOReader progress sync. Supported formats are EPUB, PDF, MOBI, AZW3, FB2, FBZ,
and CBZ; reader support depends on format and browser.

## Shape of the Repository

| Path | Contents |
| --- | --- |
| `cmd/pandalibrary/` | The only binary: `serve`, `healthcheck`, `version`, `user`, `migrate`, `restore` |
| `internal/app/` | Composition root — config, lock, migrations, service graph, server, shutdown |
| `internal/httpapi/` | chi router, global middleware, one mount per domain, SPA fallback |
| `internal/catalog/` | Books, libraries, shelves, visibility, dashboard, reviews |
| `internal/reading/`, `internal/kosync/` | Per-user reading state, sync push/pull, KOReader adapter |
| `internal/importer/`, `internal/extract/`, `internal/bookheap/` | Ingestion pipeline and admin staging |
| `internal/search/` | FTS5 indexing, query parsing, cursor paging |
| `internal/metadata/`, `internal/dictionary/`, `internal/wordbooks/` | External lookups and vocabulary features |
| `internal/jobs/`, `internal/backup/`, `internal/blobstore/`, `internal/db/` | Maintenance, archives, content-addressed storage, SQLite + migrations |
| `web/` | SvelteKit static SPA: shell, reader (foliate-js + pdf.js), offline sync |
| `deploy/` | Compose files, Caddy site block, dev supervisor script |
| `docs/` | Published user guide (`docs/user/`) |

## Stack

- **Backend:** Go 1.27, `chi/v5` router, `modernc.org/sqlite` (pure Go, no CGO),
  goose migrations, `sqlc` typed queries, `fsnotify` drop watching, `pdfcpu` for
  PDF work.
- **Frontend:** Svelte 5 + SvelteKit with `adapter-static` (SSR disabled), TypeScript,
  Tailwind CSS 4, Paraglide JS i18n (`en`, `zh`), pnpm, Vitest, Playwright.
- **Runtime:** a single static binary with the web build embedded; the container
  image is `scratch` running as UID/GID 65532.

## Build, Run, Test

```bash
task build                     # pnpm --dir web build, then CGO_ENABLED=0 go build ./cmd/pandalibrary
task lint                      # go vet ./... && staticcheck ./...
task test                      # go test ./...
pnpm --dir web check           # Paraglide compile + svelte-kit sync + svelte-check
pnpm --dir web test            # vitest run
pnpm --dir web build           # production SPA build
pnpm --dir web test:e2e        # Playwright (only when explicitly requested)
```

`task build` runs the web build first because `web/build` is embedded — a Go-only
rebuild would serve stale UI. See
[Testing and Development Tooling](./development/testing-and-tooling.md) for the
Playwright project split and the migration/sqlc tooling.

### Local Development Loop

```bash
./deploy/dev.sh start   # native Go backend + Vite with hot reload
./deploy/dev.sh logs    # follow both logs (or: logs backend | logs frontend)
./deploy/dev.sh stop    # stop and delete generated artifacts, keeping deploy/data
```

Browser navigations that reach the backend port are redirected to Vite, so you see
the hot-reloading UI rather than the embedded build.

### First Run

Starting with an empty data directory generates a one-time setup token that is
logged once at warn level. Open `/setup`, create the administrator with that token,
and treat the startup log as a credential until setup is complete.

### Container

```bash
node scripts/build-container.mjs          # builds localhost/pandalibrary:latest
docker compose -f deploy/docker-compose.yml up -d
```

The build refuses to run without trustworthy Git provenance. Deployment
expectations (required `PANDA_BASE_URL`, trusted proxies, the Caddy `/files/`
compression exclusion) are in
[Deployment and Configuration](./operations/deployment-and-configuration.md).

## Rules That Bite

- **The data directory is the unit of durability.** Backups capture database plus
  all blob roots; restore is staged and applied at startup, never online.
- **One process per data directory.** An OS file lock is taken by every command
  that touches data.
- **Catalog visibility gates nearly everything.** `private` is owner-only,
  `library` needs a grant or admin, and a user's hide list always wins.
- **Index in the same transaction.** FTS updates happen inside the catalog write,
  never in a background job.
- **Never edit shipped migrations.** They are checksum-verified at startup; add a
  new one and regenerate `migrations.sum`.
- **Never edit `web/src/lib/paraglide/**`.** It is generated from
  `web/project.inlang` and `web/messages/*.json`.

## Where To Read Next

| If you are... | Start here |
| --- | --- |
| New to the codebase | [System Overview](./architecture/overview.md) |
| Adding an endpoint | [HTTP API and Router](./architecture/http-api.md), then [Authentication and Access Control](./architecture/authentication.md) |
| Changing the schema | [Database, Schema, and Migrations](./architecture/data-and-migrations.md) |
| Working on books, libraries, shelves | [Catalog, Libraries, and Visibility](./systems/catalog-and-visibility.md) |
| Working on imports | [Import Pipeline and Bookheap](./systems/import-pipeline.md) |
| Working on search | [Search and Indexing](./systems/search.md) |
| Working on reading state or sync | [Reading State and KOReader Sync](./systems/reading-state-and-kosync.md) |
| Working on the reader UI | [Browser Reader](./frontend/reader.md) |
| Working on offline behavior | [Offline Library and Sync Engine](./frontend/offline-sync.md) |
| Touching the shell, routes, or i18n | [Web App Shell and API Client](./frontend/app-shell.md) |
| Releasing or operating | [Deployment and Configuration](./operations/deployment-and-configuration.md), [Backups, Restore, and Data Locking](./operations/backup-and-restore.md) |
| Debugging a scheduled job | [Scheduler and Maintenance Jobs](./operations/maintenance-jobs.md) |
