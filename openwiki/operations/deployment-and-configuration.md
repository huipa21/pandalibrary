---
type: concept
title: Deployment and Configuration
description: PandaLibrary runtime configuration (flags over PANDA_* environment defaults), the data directory contract, the scratch container image with provenance stamping, compose plus Caddy deployment guidance, and the native dev hot-reload loop.
tags: [deployment, configuration, container, docker, caddy, operations]
verified:
  - by: openwiki/0.9.0
    at: 2026-12-01T04:12:03.490Z
sources:
  - id: openwiki-source-4b100e092702dfdb8f1663d7
    resource: repo://deploy/dev.sh
  - id: openwiki-source-b7ed7030ff675f7d2fea0739
    resource: repo://deploy/docker-compose.dev.yml
  - id: openwiki-source-39b446fb18e7ddf4812ef534
    resource: repo://deploy/docker-compose.yml
  - id: openwiki-source-a3a4a3340b3b87ea5e22ac5e
    resource: repo://deploy/pandalibrary.caddy
  - id: openwiki-source-bb1ebe868e35e9e500714501
    resource: repo://Dockerfile
  - id: openwiki-source-a009d602e55f848ea26930dd
    resource: repo://internal/app/app.go
  - id: openwiki-source-b15243d013214d9701c351f7
    resource: repo://internal/app/healthcheck.go
  - id: openwiki-source-a8910515ddd14810ad43f5c1
    resource: repo://internal/config/config.go
  - id: openwiki-source-df6d65fc42e227f2e3a4e481
    resource: repo://internal/httpapi/auth.go
  - id: openwiki-source-178067eacbf5259267c8bd2e
    resource: repo://internal/httpapi/middleware.go
  - id: openwiki-source-ea4e6984abddb7a2963119b5
    resource: repo://internal/httpapi/version.go
  - id: openwiki-source-68c2cea7dd8faf1dee915b65
    resource: repo://scripts/build-binary.mjs
  - id: openwiki-source-c0ccf059e722ac451cd9cf4d
    resource: repo://scripts/build-container.mjs
  - id: openwiki-source-5956cd1ed3eb24aea1f38e0f
    resource: repo://scripts/provenance.mjs
  - id: openwiki-source-d9b28f691af698304a6f2f32
    resource: repo://web/vite.config.ts
generated: { by: "pi", at: "2026-12-01T04:12:03.490Z" }
---

# Deployment and Configuration

PandaLibrary ships as a single static binary with an embedded web build. A
container image exists, but nothing in the application requires it: the runtime
contract is one process, a data directory, and (optionally) a reverse proxy.

## Configuration Model

`config.Parse` is used only by `serve`. Every setting has a flag **and** an
environment default; the flag wins when present:

| Flag | Environment | Default | Notes |
| --- | --- | --- | --- |
| `--data-dir` | `PANDA_DATA_DIR` | `/data` | Must be non-empty |
| `--listen` | `PANDA_LISTEN` | `:8080` | Validated by `ValidateListen` |
| `--drop-dir` | `PANDA_DROP_DIR` | `<data-dir>/drop` | Import drop folder |
| `--bookheap-dir` | `PANDA_BOOKHEAP_DIR` | `<data-dir>/bookheap` | Absolutized, then validated |
| `--drop-poll` | `PANDA_DROP_POLL` | `0` | `0` disables; otherwise ≥ 1s |
| `--base-url` | `PANDA_BASE_URL` | unset | Public origin; enables secure cookies and origin checks |
| `--trusted-origins` | `PANDA_TRUSTED_ORIGINS` | unset | Extra browser origins allowed for cookie-protected mutations |
| `--trusted-proxies` | `PANDA_TRUSTED_PROXIES` | unset | CIDRs allowed to supply forwarded headers |
| `--dev-frontend-port` | `PANDA_DEV_FRONTEND_PORT` | unset | Development-only redirect of browser navigations to Vite |
| `--max-upload-mb` | `PANDA_MAX_UPLOAD_MB` | `1024` | Positive MiB, overflow-checked |
| `--metadata-only-import` | `PANDA_METADATA_ONLY_IMPORT` | `false` | Import metadata and covers without storing book bytes |
| `--log-level` | `PANDA_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |

Parsing rejects unexpected positional arguments, an empty data directory, an
invalid listen address, a sub-second non-zero drop poll, and malformed values for
base URL, trusted origins, trusted proxies, upload size, import flag, log level,
or dev frontend port. There are no partial configs: a bad value fails startup.

Two further switches live with the migration runner rather than the config
struct: `PANDA_AUTO_MIGRATE` and `PANDA_MIGRATE_BACKUP` (see
[Database, Schema, and Migrations](../architecture/data-and-migrations.md)).
`PANDA_DEV_*` variables are handled by `deploy/dev.sh` and the Vite config; they
never reach the server.

### Bookheap Path Validation

The bookheap directory is validated twice — once from the parsed paths and again
at startup after directories exist. The resolved (symlink-free) heap path may not
equal or contain the data directory, and may not overlap the drop directory or any
managed storage root (`files`, `covers`, `assets`, `tmp`, `backups`). This is what
prevents the admin staging folder from being swept by the orphan cleanup or
deleted by a restore.

### Base URL, Proxies, and Origins

`PANDA_BASE_URL` is optional for a bare HTTP deployment, but it is what turns on
`Secure` cookies and the cross-origin protection origin list. The compose file
requires it instead of letting it default, because a deployment behind TLS that
forgets it will quietly issue insecure cookies.

`PANDA_TRUSTED_PROXIES` decides whether forwarded client IP and scheme headers are
believed. Leaving it unset means the reverse proxy appears as the client — which
shares IP-based rate limits across all users. Trusting a CIDR trusts every peer in
it to send `X-Forwarded-*`, so use a dedicated proxy network.

## Data Directory Contract

| Path | Purpose | Backed up |
| --- | --- | --- |
| `pandalibrary.db` (+ `-wal`, `-shm`, `-journal`) | SQLite database | Yes |
| `files/`, `covers/`, `assets/` | Content-addressed blobs | Yes |
| `tmp/`, `bookheap/`, `drop/` | Staging and input roots | Yes |
| `backups/` | Snapshots, archives, `.application.lock`, restore journal | Its own contents |
| `dictionaries/cache.db` | Dictionary lookup cache | No — safe to delete |

Both containers and the native workflow bind-mount exactly this directory. See
[Storage Layout and Content-Addressed Blobs](../architecture/storage-and-blobs.md)
for the blob layout and [Backups, Restore, and Data Locking](./backup-and-restore.md)
for what a full-data archive contains.

## Container Image

The `Dockerfile` is a three-stage build:

1. `node:<NODE_VERSION>-alpine` — copies `web/` (lockfile, workspace, Paraglide
   project), installs with `pnpm install --frozen-lockfile`, and runs the
   production build.
2. `golang:<GO_VERSION>-alpine` — downloads modules, copies the repo, drops in the
   built web assets, runs `go run ./internal/buildinfo/cmd/checkstamp` on the
   supplied provenance arguments, then builds with `CGO_ENABLED=0`, `-trimpath`,
   `-buildvcs=false`, `-s -w`, and four `-X` linker flags for commit, commit date,
   dirty flag, and release.
3. `alpine:3.22` for CA certificates, then `scratch` — the binary at
   `/pandalibrary`, an empty `/data` owned by `65532:65532`, CA bundle, `USER
   65532:65532`, `VOLUME ["/data"]`, `EXPOSE 8080`, and a `HEALTHCHECK` every 30s
   that runs `/pandalibrary healthcheck`.

`checkstamp` failing the build is the point: a binary cannot be produced with
missing, malformed, or untrustworthy provenance.

`Dockerfile.ocr-e2e` is a test-only variant that bundles the OCR model assets for
the OCR Playwright project; it is not part of a normal deployment.

### Build Scripts

`node scripts/build-container.mjs` builds `localhost/pandalibrary:latest` by
default. It selects a working container engine (Docker preferred, `podman` when
`CONTAINER_ENGINE=podman` or Docker is absent), resolves provenance via
`scripts/provenance.mjs`, and passes registry overrides when set:
`NPM_CONFIG_REGISTRY` → `NPM_REGISTRY`, plus `GOPROXY` and `GOSUMDB`.

Provenance rules: the source directory must be the Git top level, HEAD commit and
committer timestamp must be complete, a dirty tree yields `DIRTY=true`, a release
label must point at HEAD, the commit object must be a full 40/64-hex id, the date
must be RFC3339 with second precision, and HEAD must not change while resolving.
`scripts/build-binary.mjs` applies the same stamp to a native build and rebuilds
the web app first, because `web/build` is embedded.

## Compose and Reverse Proxy

`deploy/docker-compose.yml` (production) and `deploy/docker-compose.dev.yml`
(HTTP-only testing) run the same image with `./data:/data`.

Production expectations:

- `PANDA_BASE_URL` is required from `.env` (copy `deploy/.env.example`).
- `PANDA_TRUSTED_PROXIES` is optional; set it to the proxy network's CIDR when
  you need real client IPs for rate limiting.
- No host port is published. The service joins the `pandalibrary-proxy` network
  and an existing Caddy container is attached to it.
- `user: "1000:1000"` by default; uncomment `userns_mode: keep-id` for rootless
  Podman on Linux, and use `:Z` on SELinux hosts if needed.

`deploy/pandalibrary.caddy` is the site block to copy into Caddy. Its critical
detail is that `/api/v1/books/*/files/*` is excluded from `encode` and the
upstream is proxied with `compression off` and no `Accept-Encoding`: compression
rewrites `Content-Length`, drops `Accept-Ranges`, and changes ETags, which breaks
the reader's `Range`/`If-Range` `206` responses. Everything else can be
compressed normally.

The dev compose file publishes `127.0.0.1:8080` (or the address/port you set),
sets `PANDA_BASE_URL=http://localhost:8080`, and disables forwarded-header trust.
It runs the production image over plain HTTP — do not expose it publicly.

After changing `.env`, re-run `compose up -d`; environment changes are not picked
up by a running container.

## First Start

1. Start the container (or the binary) with its data directory writable by the
   runtime user.
2. Read the one-time setup token from the startup logs. It is generated in memory
   for a fresh database and never persisted — restarting before setup completes
   issues a new one.
3. Open `/setup` and create the administrator.
4. Verify `/healthz` returns 200.

Treat startup logs as credentials until setup is complete. Dictionary-provider API
keys are configured afterwards in **Admin → Dicts**.

## Native Dev Hot-Reload

`deploy/dev.sh` supervises a native Go backend plus Vite:

- `start` stops anything running, installs missing JS dependencies, rebuilds the
  embedded UI when web inputs are stale, rebuilds the Go binary, starts both
  processes, and prints URLs plus embedded-UI state. There is no `restart` or
  `status`.
- Browser UI is served by Vite on `PANDA_DEV_VITE_PORT` (default 5173), which
  proxies `/api`, `/opds`, and `/kosync` to the backend. Browser navigations that
  reach the backend port are 307-redirected to Vite, so stale embedded UI cannot
  be shown by accident.
- `stop` terminates both and deletes `deploy/.dev`, `web/build`, `.svelte-kit`,
  Paraglide output, and the Vite cache, keeping `deploy/data`.
- Overrides: `PANDA_DEV_LISTEN`, `PANDA_DEV_BASE_URL`, `PANDA_DATA_DIR`,
  `PANDA_DEV_VITE_HOST`, `PANDA_DEV_VITE_PORT`, `PANDA_DEV_FRONTEND_PORT`,
  `PANDA_DEV_TRUSTED_ORIGINS`, `PANDA_DEV_READY_TIMEOUT`. Extra trusted origins
  default to loopback plus the first LAN IPv4 address.

The dev script sets `PANDA_DEV_FRONTEND_PORT`, which the server turns into the
redirect handled by `internal/httpapi/dev_frontend.go`.

## Health and Version

`GET /healthz` returns `503` while the application is not ready (during startup
and shutdown) and pings the reader pool with a 2-second deadline once ready.
`pandalibrary healthcheck` probes the loopback listener — never the public base
URL — with port `0` rejected, proxying and keep-alives disabled, redirects
disallowed, and `200` required.

`GET /api/v1/version` and `pandalibrary version` report the stamped commit, commit
date, dirty flag, and release label. If stamping failed, the endpoint returns
`503 Build version is unavailable.` rather than inventing values.

## Related Pages

Startup/shutdown ordering is in [System Overview](../architecture/overview.md);
the canonical build, check, and test commands are in
[Testing and Development Tooling](../development/testing-and-tooling.md); backup
and restore procedures are in
[Backups, Restore, and Data Locking](./backup-and-restore.md).
