---
type: concept
title: Testing and Development Tooling
description: The canonical build, check, and test commands for PandaLibrary, how Go and frontend unit tests are organized, what the Playwright projects cover in mocked versus real-server mode, and the migration, sqlc, and provenance tooling around them.
tags: [testing, tooling, ci, playwright, vitest, sqlc]
verified:
  - by: openwiki/0.9.0
    at: 2026-12-01T04:12:03.490Z
sources:
  - id: openwiki-source-482aaaa874d248d1926e22d2
    resource: repo://internal/db/migrations/migrations_test.go
  - id: openwiki-source-72a812d44b3a21a168e96bd1
    resource: repo://internal/httpapi/routes_test.go
  - id: openwiki-source-68c2cea7dd8faf1dee915b65
    resource: repo://scripts/build-binary.mjs
  - id: openwiki-source-a83d80e24b352c0972a3fe85
    resource: repo://scripts/build.test.mjs
  - id: openwiki-source-5956cd1ed3eb24aea1f38e0f
    resource: repo://scripts/provenance.mjs
  - id: openwiki-source-84bf33f849f2a7d08e3c094c
    resource: repo://Taskfile.yml
  - id: openwiki-source-14e56945b7c632a3b335dcec
    resource: repo://web/package.json
  - id: openwiki-source-9953c8a4b5a75bef445cf794
    resource: repo://web/playwright.config.ts
  - id: openwiki-source-bf5bac53263b9c46cd3faa5a
    resource: repo://web/playwright.parallel.config.ts
  - id: openwiki-source-48ea877b9dce13b3df806bb1
    resource: repo://web/playwright.reader.config.ts
  - id: openwiki-source-d313f215880f0e753d0df908
    resource: repo://web/scripts/e2e-server.mjs
  - id: openwiki-source-fed2ebe421eaaac578c77f5b
    resource: repo://web/src/lib/reader/pdf/ocr/playwright.config.ts
  - id: openwiki-source-8333cb737660c9b93cf0c9da
    resource: repo://web/src/lib/real-auth.ts
  - id: openwiki-source-cab5b8dbac1fd0f75cd439ae
    resource: repo://web/src/lib/real-fixtures.ts
  - id: openwiki-source-246ef4664650232dba600c93
    resource: repo://web/src/routes/menu-layout.e2e.ts
  - id: openwiki-source-d9b28f691af698304a6f2f32
    resource: repo://web/vite.config.ts
generated: { by: "pi", at: "2026-12-01T04:12:03.490Z" }
---

# Testing and Development Tooling

Three independent test layers plus a few generators. Everything is run from the
repository root; the frontend commands live under `web/`.

## Canonical Commands

| Purpose | Command |
| --- | --- |
| Go build (with embedded UI) | `task build` (= `pnpm --dir web build` then `CGO_ENABLED=0 go build ./cmd/pandalibrary`) |
| Go static checks | `task lint` (`go vet ./...` + `staticcheck ./...`) |
| Go tests | `task test` (`go test ./...`) |
| Frontend typecheck | `pnpm --dir web check` |
| Frontend unit tests | `pnpm --dir web test` (`vitest run`) |
| Frontend build | `pnpm --dir web build` |
| Query regeneration | `task sqlc` / `task sqlc:check` |
| Migrations | `task migrate:status`, `migrate:up`, `migrate:down-to VERSION=…`, `migrate:new NAME=…`, `migrate:sum` |

`web check` is not just `svelte-check`: the script first compiles Paraglide
messages into `src/lib/paraglide` and runs `svelte-kit sync`, so a stale or
invalid message catalog fails the check. The build order matters for the Go
binary because `web/build` is embedded — a Go-only rebuild would otherwise serve
stale UI, which is why the Taskfile's `build` depends on `web:build` and
`scripts/build-binary.mjs` rebuilds the web app before compiling.

Playwright is intentionally outside the default gate: run it only when asked, via
`pnpm --dir web test:e2e` (parallel then reader).

## Go Tests

There are ~150 `_test.go` files, colocated with the packages they test. The
dominant pattern is real behavior over real SQLite rather than mocks:

- Services construct against `db.Open(":memory:")`, run migrations, then exercise
  catalog, reading, import, or stats logic with actual rows.
- `internal/httpapi` tests build a router through the package's `testRouter`
  helper, which opens an in-memory database, supplies an `fstest.MapFS` containing
  a minimal `index.html` and `_app` assets, and returns the handler plus captured
  logs — so middleware, SPA fallback, and status codes are tested together.
- Migration tests use temporary directories and `fstest.MapFS`, asserting data
  preservation across upgrades, backup creation, failure reporting, and checksum
  rejection. See [Database, Schema, and Migrations](../architecture/data-and-migrations.md).
- Domain boundaries are covered by visibility tests (`book_visibility_test.go`,
  `search_visibility_test.go`, importer and bookheap `visibility_test.go`) that
  pair service-level assertions with HTTP-level ones.

Because tables are shared and time-sensitive, most packages inject a `now func()
time.Time` rather than sleeping; tests advance that clock explicitly.

## Frontend Unit Tests

Vitest runs in a `node` environment configured inside `vite.config.ts`, includes
`src/**/*.{test,spec}.{js,ts}`, and sets `expect.requireAssertions: true`, so a
test with no assertions fails instead of passing silently. Files sit next to the
code they test (`reader/*.test.ts`, `sync/*.test.ts`, `api/client.test.ts`).

Browser-only APIs are shimmed rather than mocked away wholesale:
`fake-indexeddb` backs the offline library, sync, local-book, dashboard, and OCR
cache tests, so IndexedDB behavior (transactions, version upgrades) is genuinely
exercised.

## Playwright End-to-End

The base config (`web/playwright.config.ts`) supports two modes:

- **Mocked mode (default).** No backend. A `webServer` runs `pnpm build && pnpm
  preview` on `127.0.0.1:4173`, and specs intercept `/api/v1/*` with
  `page.route`, fulfilling deterministic JSON. Two workers.
- **Real-server mode.** Set `PANDA_E2E_BINARY`; the config allocates a free port,
  derives a per-run UUID, and `globalSetup` (`web/scripts/e2e-server.mjs`) spawns
  the actual binary with a temporary data directory, waits for readiness,
  scrapes the one-time setup token from the sanitized log stream, and tears the
  server down afterwards. One worker.

Gate-wide settings are deliberate policy, not defaults:

- `retries: 0` — the blocking gate must not hide flakes; the saturation variant
  (`test:e2e:saturation`, 4 workers, 1 retry) exists only for non-blocking load
  experiments.
- 60 s expect/action/navigation timeouts and a 180 s test timeout, because EPUB
  and PDF specs do real layout work.
- `serviceWorkers: 'block'` so a stale cache cannot satisfy requests a spec meant
  to intercept; offline specs opt back in.
- A seeded `storageState` sets `pandalibrary.language-mode=account` so specs
  assert explicit account locales; system-language coverage overrides it.
- Chromium runs with `--enable-features=NetworkServiceInProcess` to avoid
  `ERR_NETWORK_CHANGED` under WSL/Chromium load.

Three configs partition ~70 `*.e2e.ts` specs:

| Script | Config | Scope |
| --- | --- | --- |
| `test:e2e:parallel` | `playwright.parallel.config.ts` | 2 workers; everything except reader specs and OCR |
| `test:e2e:reader` | `playwright.reader.config.ts` | 1 worker; `src/lib/reader/**` and `src/routes/read/**` |
| `test:e2e:ocr` | `src/lib/reader/pdf/ocr/playwright.config.ts` | 1 worker; OCR only, separate because model assets are large |

Reader specs run single-worker because book rendering keeps browser state across
files. Shared helpers live in `web/src/lib/real-fixtures.ts` (UUIDv7 generation,
sync-push assertion helper) and `web/src/lib/real-auth.ts` (sign in, or complete
`/setup` with the scraped token in real mode). `menu-layout.e2e.ts` shows the
mock-mode pattern: a single route handler over `/api/v1/` with an explicit list
of expected endpoints, so an un-stubbed call fails loudly, plus assertions that
menu destinations render their `.card` surface without duplicate page titles —
the regression contract for the page-framing convention.

## Migration and Query Tooling

`sqlc generate` (Taskfile `sqlc`) regenerates `internal/db/sqlc` from
`internal/db/queries`; `sqlc diff` (`sqlc:check`) fails when generated code is
stale. Migrations are created and checksummed by the binary itself:
`pandalibrary migrate new <name>` scaffolds the next sequential file, and
`pandalibrary migrate sum` rewrites `migrations.sum` atomically. Any edit to a
migration file — including an already-shipped one — must be followed by
`migrate sum`, or startup checksum verification fails for everyone. Never edit
shipped migrations; add a new one.

## Build and Provenance Tooling

`scripts/build-binary.mjs` and `scripts/build-container.mjs` share
`scripts/provenance.mjs`. Both require trustworthy provenance: a full 40/64-hex
commit object ID, an RFC3339 commit timestamp with second precision, an explicit
`true`/`false` dirty flag, and an optional release label validated against a
restricted ASCII pattern. `internal/buildinfo/cmd/checkstamp` validates the
stamped values before the build, and the release/commit values are injected via
`-X pandalibrary/internal/buildinfo.*` linker flags with `-trimpath
-buildvcs=false`, so the binary reports exactly what it was built from.

`scripts/build.test.mjs` exercises those helpers against throwaway Git
repositories (using isolated `GIT_CONFIG_*` env and fixed dates), covering
provenance resolution, linker-flag construction, and container build argument
selection.

## Local Development Loop

`deploy/dev.sh start` stops anything running, installs missing JS dependencies,
rebuilds stale UI and the Go binary, and starts the backend plus Vite; `logs`
follows either or both, and `stop` is the reset command that deletes generated
artifacts but keeps `deploy/data`. Behaviour and environment overrides
(`PANDA_DEV_*`) are documented in
[Deployment and Configuration](../operations/deployment-and-configuration.md).
