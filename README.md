# PandaLibrary

PandaLibrary is a self-hosted ebook library: a single Go server with an embedded web
application, SQLite storage, background imports, a browser reader/PWA, OPDS 1.2, and
KOReader progress sync. Supported book formats are EPUB, PDF, MOBI, AZW3, FB2, FBZ, and
CBZ; reader support depends on format and browser.

Book **Details** shows edition filenames and a file count. Open the **Files** tab
to choose a specific file to download, see its library and collection tags, or
set the default file. Administrators can use **Add file** there to review or
drop additional formats/editions before uploading, or the move icon below the
cover to move the book and all its files to another library. File actions live
in the file list; the selected-file card has a top-right default toggle.
The review checks file type,
size, empty files, and repeated selections; import verifies contents and
duplicates before attaching files without replacing existing editions.

The **Metadata** tab opens read-only. Authorized users select the **Edit** pencil
under the cover to enable editing; it becomes **Save metadata**, and saving
returns the tab to read-only. Reading-status badges on covers in Dashboard,
Favorites, Library, and Collections are display-only; change reading status from
the book's **Details** tab.

**Wordbooks** use book-sized covers with entry and source-book count badges,
category search, sorting and list/grid display controls. Cover size and spacing
follow server-wide defaults for phone, tablet, small-screen desktop and
large-screen desktop layouts; administrators change them in **Admin →
Appearance**. Devices pick the matching default by screen width, and readers can
override it or return to **Auto** with the cover button on a library page. The
**+** dialog creates a private wordbook with a name, optional language and
description, and a generated cover color or a custom image.
The cover preview sits beside preset color swatches, with a random color selected
for each new wordbook. Drop an image onto the upload frame or browse for one.
Position and zoom the crop before saving; custom covers are cropped to 2:3 and
compressed in the browser. Each book's **Words**
tab lists its saved words, phrases, sentences and passages. Within a wordbook,
open an entry to see its details and return to its original reading position.

The sidebar is a short flat menu: **Dashboard**, **Public Library**, **Private
Library**, **Collections** and **Others**, with no section headings or dividers.
The two system libraries show their visible book count. PandaLibrary keeps
exactly one public library, so there is no library list, creation dialog,
deletion flow or per-library access editor; the old `/libraries` address
redirects to the public library. **Collections** opens the collection index,
where **New Collection** creates one and each cover opens that collection's
books. Collection covers compose up to nine book covers in manual order; an
empty collection shows a generated cover. Collection settings open from the
icon in the collection toolbar and use a Back icon in the top-right corner of
their settings card. Collections are private: add books from a library or a
book's **Details** tab, and remove them while browsing the collection.
Collection settings contain only the collection's name and description.

## Run with a container

Build the image from a Git source checkout (Node.js and a working Docker or
Podman installation are required). This example uses Docker to run the image:

```sh
node scripts/build-container.mjs
docker volume create pandalibrary-data
docker run -d --name pandalibrary --restart unless-stopped \
  -p 8080:8080 -v pandalibrary-data:/data \
  -e PANDA_BASE_URL=https://books.example.org \
  localhost/pandalibrary:latest
```

The wrapper tags the image `localhost/pandalibrary:latest` by default, matching
the Compose deployment. Pass `--tag` to use a different image name. The wrapper
automatically selects a working container engine, preferring Docker when both
Docker and Podman are available. Set `CONTAINER_ENGINE` to override
the selection. It also passes the checked-out commit, its committer date, and
the tracked/non-ignored untracked dirty state to the image build.
For a tagged release, add `--release v1.0.0`; that local Git tag
must point to `HEAD`. The optional release label must begin with an ASCII letter
or digit and contain at most 128 ASCII letters, digits, `.`, `_`, `+`, `/`, or `-`.
For a bind-mounted Compose deployment behind Caddy, see [deploy](deploy/README.md).

For a source archive without Git, supply trustworthy provenance explicitly.
The commit must be a full 40- or 64-character hexadecimal object ID, the date
must be the commit's RFC3339 committer timestamp with second precision, and
the dirty state must be `true` or `false`:

```sh
docker build --build-arg COMMIT="$PANDA_COMMIT" \
  --build-arg COMMIT_DATE="$PANDA_COMMIT_DATE" --build-arg DIRTY="$PANDA_DIRTY" \
  -t localhost/pandalibrary:latest .
```

An optional `--build-arg RELEASE="$PANDA_RELEASE"` adds the release label.
Missing or invalid provenance fails the image build; it never creates a fake
version. The image does not include Git or Node.js.

The image is based on `scratch`, runs as UID/GID `65532:65532`, keeps all persistent
state under `/data`, and runs `pandalibrary healthcheck`, which probes the local
`/healthz` endpoint. Release binaries
must be built and attached manually. The project does not publish a container image;
build the image locally or publish it through your own registry.

On the first start, open `https://books.example.org/setup` (or `http://localhost:8080/setup`
for local use) and enter the one-time setup token from the server logs to create the first
administrator. Treat this token and server logs as credentials; do not share unredacted
logs. To create or reset an account from a host binary instead, use the interactive CLI:

```sh
./pandalibrary user create --username admin --admin
./pandalibrary user reset-password --username admin
```

CLI-created and CLI-reset accounts must change their password at next sign-in, and a
user created in the **Admin -> Users** panel starts in **Pending** status
until it does.

Administrators can also manage accounts through the session-authenticated
`/api/v1/admin/users` API.
The **Admin -> Users** panel supports paged accounts, search by category,
create/edit, disable/re-enable, deletion, password reset and credential
revocation. Selection offers single-account **Edit** and **Reset password** plus
bulk **Enable**, **Disable**, **Revoke credentials** and **Delete**.
Password resets (including the CLI) and account disabling revoke all browser
sessions and OPDS/KOReader app passwords. Devices must be issued new app passwords.
Self-service administrator reset/revocation also signs the administrator out.

For container CLI operations, mount the same data volume and override the entrypoint:

```sh
docker run --rm -it -v pandalibrary-data:/data --entrypoint /pandalibrary \
  localhost/pandalibrary:latest user create --username admin --admin
```

## Configuration and deployment

The server listens on `:8080` by default. Flags override the corresponding environment
variables.

| Environment variable | Default | Purpose |
|---|---|---|
| `PANDA_DATA_DIR` | `/data` | Database, books, covers, comment images, drop folder, temporary files, backups |
| `PANDA_LISTEN` | `:8080` | HTTP listen address |
| `PANDA_BASE_URL` | unset | Public origin; enables secure cookies on HTTPS and validates origins |
| `PANDA_TRUSTED_ORIGINS` | unset | Comma-separated extra browser origins allowed to send cookie-authenticated unsafe requests |
| `PANDA_DROP_DIR` | `<data-dir>/drop` | Watched import folder |
| `PANDA_BOOKHEAP_DIR` | `<data-dir>/bookheap` | Admin staging folder for unsorted books; must not overlap the drop folder or `files/`, `covers/`, `assets/`, `tmp/`, `backups/` |
| `PANDA_DROP_POLL` | `0` | Optional polling fallback for network mounts; use a duration of at least `1s` |
| `PANDA_TRUSTED_PROXIES` | unset | Comma-separated CIDRs allowed to set forwarded headers |
| `PANDA_MAX_UPLOAD_MB` | `1024` | Maximum request size in MiB |
| `PANDA_METADATA_ONLY_IMPORT` | `false` | Import book metadata and covers without storing book bytes |
| `PANDA_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, or `error` |
| `PANDA_AUTO_MIGRATE` | `true` | Apply pending migrations during startup |
| `PANDA_MIGRATE_BACKUP` | `true` | Create a database backup before a migration |
| `PANDA_DEV_FRONTEND_PORT` | unset | Development-only frontend port for browser redirects; leave unset in production |
| `PANDA_CLOUD_ENABLED` | `false` | Mirror book files, covers, comment images, and database snapshots into the configured WebDAV bridge targets |
| `PANDA_CLOUD_ONEDRIVE_URL` | unset | OneDrive target base URL, e.g. `http://openlist:5244/dav/onedrive` |
| `PANDA_CLOUD_ONEDRIVE_USER` / `PANDA_CLOUD_ONEDRIVE_PASS` | unset | OneDrive bridge credentials (environment only, never stored) |
| `PANDA_CLOUD_BAIDU_URL` / `PANDA_CLOUD_BAIDU_USER` / `PANDA_CLOUD_BAIDU_PASS` | unset | Same for the Baidu Netdisk target |
| `PANDA_CLOUD_BAIDU_MAX_BYTES` | `4294967296` | Per-object limit for the target; the public Baidu API rejects larger files |
| `PANDA_CLOUD_ONEDRIVE_MAX_BYTES` | unset | Optional per-object limit for the OneDrive target |
| `PANDA_CLOUD_CONCURRENCY` | `1` | Concurrent uploads per target (1-8); keep `1` for Baidu |
| `PANDA_CLOUD_DB_SNAPSHOTS` | `5` | Database snapshots kept in cloud storage |
| `PANDA_TIER_ENABLED` | `false` | Evict cold book blobs once every enabled target holds a verified copy |
| `PANDA_TIER_HOT_DAYS` | `7` | Days after the last read a book stays hot |
| `PANDA_TIER_EVICT_DAYS` | `30` | Days after the last read a local blob may be evicted |
| `PANDA_TIER_CACHE_BYTES` | `0` | Local book byte budget; over budget the oldest warm blobs are evicted (`0` disables the budget) |
| `PANDA_TIER_FETCH_BLOCK` | `5m` | Longest a read waits for a cold fetch before the client retries |

Metadata provider options, including the **Auto-Complete** switch, are not
environment variables. Set them on the `/admin/providers` page instead, where
they are stored in the database. See
[Metadata providers](docs/user/administration.md#metadata-providers).

Place the service behind a reverse proxy that terminates TLS and forwards the original
host/protocol safely. Set `PANDA_BASE_URL` to the externally visible HTTPS origin and set
`PANDA_TRUSTED_PROXIES` only to proxy CIDRs that sanitize forwarded headers. Leave
`PANDA_TRUSTED_ORIGINS` unset in production unless a trusted alternate frontend must call
the API with cookies; each added origin weakens cross-site request protection. Do not expose
the application or its first-run setup to the public internet without TLS and an
administrator setup plan. `PANDA_DEV_FRONTEND_PORT` is for local development only.

Persist `/data` across container replacement. The application stores the SQLite database,
content-addressed book files, covers and comment images, import drop folder, Bookheap folder, and backups
there. The admin full-data backup API saves the database as a server-side encrypted
`.tar.gz.age` archive built from a consistent SQLite snapshot, and keeps books, covers,
comment images, Bookheap and drop files as a hardlink snapshot under
`backups/sets/<set>/`. Unchanged media is shared inode-for-inode, so a new backup adds
mostly directory entries; deleting a backup unlinks only the snapshot and never touches
live files. The media snapshot is **not encrypted**; the database archive needs the
passphrase supplied at creation, which the server does not store. Download an off-site
copy: media downloads stream resumable `.tar` volumes of at most 512 MiB each. Media
volumes are not encrypted, so store them securely.
Creating a backup makes the site read-only until it finishes: reads keep working, writes
answer `503` with `Retry-After: 3`.
Archives are not automatically pruned. Legacy `.tar.gz` archives remain restorable.
The separate automatic maintenance job retains seven database-only backups.

A bind mount such as `./data:/data` can be used instead of a named volume.
An existing library database belongs at `./data/pandalibrary.db`; copy it only
when the source is stopped or use a consistent SQLite snapshot. The database
alone does not contain book files, covers or other managed files, which must also
be restored. The mounted directory and its files must be writable by the configured
container UID/GID (default `65532:65532`). Do not replace a database while the
server is running.

Full-data restore validates and stages a database archive; media merges into the live
store as volumes are uploaded, and **restart is required** so the next startup replaces
the database before opening SQLite or starting workers. Encrypted archives require their
passphrase. An offline alternative is
`pandalibrary restore --data-dir /data --file full-backup.tar.gz.age
--passphrase-file /secure/backup-passphrase --confirm` (repeat `--file` for media
volumes), or omit `--passphrase-file` to be prompted, followed by normal startup with the
same storage configuration.
Legacy `.tar.gz` archives can be restored without a passphrase. Existing backups are
preserved. See [administration: backups](docs/user/administration.md#backups) for the
exact API, limits, lifecycle, disk-space requirements and failure recovery.
Version-1 archives require a binary with the same database schema. Never start an older
binary against a database already upgraded by a newer release. Pre-migration
database-only backups remain the separate migration rollback path.

### Cloud backup and tiered storage

`PANDA_CLOUD_*` mirrors `files/`, `covers/`, `assets/`, and the newest
`PANDA_CLOUD_DB_SNAPSHOTS` database snapshots into a WebDAV bridge that fronts
OneDrive and/or Baidu Netdisk. OpenList, Alist, and `rclone serve webdav` all
work as the bridge. The server never calls a provider API directly, so no
provider SDK, OAuth flow, or token refresh lives in the application.

The bridge is entirely optional. With `PANDA_CLOUD_ENABLED=false` (the default)
no target client, no maintenance job, and no admin route is created, so a server
without OpenList running behaves exactly like a build without this feature —
startup, reads, and imports never touch the network. Setting the master switch
without a target URL is a startup error rather than a silent no-op.

Authentication is per target and one-directional: the app sends
`PANDA_CLOUD_<TARGET>_USER` / `_PASS` as an HTTP Basic header on every request.
Those values live only in the process environment — never in the database, the
URL, a log line, or an API response — and the admin API reports counts only. Run
the bridge on a private network or a loopback port; never expose it publicly.

Sync is a background trickle: the `cloud-sync` maintenance job reconciles the
local tree into a per-target queue every five minutes and uploads what is
missing. Objects are content-addressed, so repeated runs are idempotent and an
interrupted upload is retried with exponential backoff. Each target has its own
queue, so enabling both mirrors every object.

Tiered storage is opt-in. With `PANDA_TIER_ENABLED=true` the hourly `tier-sweep`
job deletes a local book blob only when the file has not been read for
`PANDA_TIER_EVICT_DAYS` **and** every enabled target that can hold the object
reports a copy answering a fresh `HEAD` with the recorded size. Catalog rows,
covers, metadata, progress, and annotations stay. Opening an evicted book
fetches it back once, verifies the SHA-256, publishes it atomically, and serves
it normally; the reader retries behind a `503` while that happens. Nothing is
evicted while no target is enabled or while the first full sync is still
running. `PANDA_TIER_CACHE_BYTES` adds a hard local budget that evicts the
oldest warm blobs first; without it, eviction only follows the age rule.

After a disaster, restore the database snapshot first, then pull the blobs back
with the server stopped:

```
pandalibrary cloud restore --target onedrive --data-dir /data
```

The command re-downloads every object recorded as backed up, verifies each
SHA-256, and writes it through the blob root. `cloud-verify` probes a sample of
recorded objects daily and requeues any that disappeared.

Baidu Netdisk's public API caps a single file at 4 GiB and throttles non-members,
so large books are only mirrored to OneDrive. Objects beyond a target's
`PANDA_CLOUD_*_MAX_BYTES` are marked `unsupported` instead of retrying forever.
Both drives are personal-use targets: do not publish a server that treats them
as backend storage.

#### Testing the pipeline locally

The bundle ships an opt-in bridge container, bound to loopback so it is
reachable from a native `go run` but never from the internet:

```
cp deploy/.env.example deploy/.env          # compose template
docker compose -f deploy/docker-compose.yml --profile cloud up -d openlist
```

Open `http://127.0.0.1:5244`, add a storage mount named `onedrive` (any local
folder works for a smoke test), then start the dev server with the same switch:

```
cp deploy/.env.dev.example deploy/.env.dev  # git-ignored dev overrides
# edit: PANDA_CLOUD_ENABLED=true
#       PANDA_CLOUD_ONEDRIVE_URL=http://127.0.0.1:5244/dav/onedrive
#       PANDA_CLOUD_ONEDRIVE_USER=admin
#       PANDA_CLOUD_ONEDRIVE_PASS=<the password from the OpenList web UI>
./deploy/dev.sh start
```

Import one book, wait for `cloud-sync` (or press **Sync Now** on
**Admin → Cloud Backup**), then confirm the object appears in the mount. To
exercise eviction and fetch-back, point `PANDA_TIER_ENABLED=true` at a throwaway
data directory and set `PANDA_TIER_EVICT_DAYS=1` after backdating
`book_files.last_access_at`.

The pipeline also has a repeatable integration test that talks to any real
WebDAV bridge and cleans up after itself:

```
PANDA_CLOUD_E2E_URL=http://127.0.0.1:5244/dav/onedrive \
PANDA_CLOUD_E2E_USER=admin PANDA_CLOUD_E2E_PASS=secret \
go test ./internal/cloud -run TestBridgeEndToEnd -v
```

It is skipped when `PANDA_CLOUD_E2E_URL` is unset, so the normal suite stays
hermetic. `internal/cloud/webdav_test.go` covers the same lifecycle in-process
against `golang.org/x/net/webdav`, including the parent-collection rules a
strict server enforces.

In a container the default Bookheap folder (`PANDA_BOOKHEAP_DIR`) is inside the `/data`
volume, owned by UID/GID `65532:65532`. When mounting a separate folder, make it writable
by that user and keep it outside the drop folder and `files/`, `covers/`, `assets/`, `tmp/`,
`backups/`.

## Using the library

See the [user guide](docs/user/README.md) for what each part of PandaLibrary does:

- [Using PandaLibrary](docs/user/using-pandalibrary.md): dashboard, browsing, book pages,
  the reader, dictionary lookup, wordbooks, offline reading, bookmarks, annotations, collections, search and statistics.
- [Reading apps and devices](docs/user/devices.md): OPDS apps and KOReader progress sync.
- [Administration](docs/user/administration.md): adding books, upload review and limits,
  messages, accounts, metadata providers, dictionaries, maintenance and backups.

## Upgrades and health

Each server start applies pending schema migrations automatically by default, taking a
pre-migration backup first. A database newer than the running binary is rejected. To
disable automatic migration, set `PANDA_AUTO_MIGRATE=false` and run the documented
`pandalibrary migrate up` command before startup. The container healthcheck invokes
`pandalibrary healthcheck`, which probes the local `/healthz` endpoint and returns
non-zero when the service is unavailable or not ready. Check readiness with:

```sh
docker inspect --format '{{.State.Health.Status}}' pandalibrary
curl --fail https://books.example.org/healthz
```

The release upgrade check seeds a database with an earlier release binary when
`PANDA_PREVIOUS_BINARY` is set. Otherwise, it generates a v1-schema baseline with
fixed user/library, shelf membership, annotation, note, reader-setting and
book-file fixtures.

`pandalibrary version` reports `YYYYMMDD-HHmmss+<12-character-hash>`, using
the commit's committer timestamp in UTC; a modified checkout adds `-dirty`.
A release tag is shown separately when supplied. Public `GET /api/v1/version`
returns the same version plus the full commit hash, UTC RFC3339 `commit_date`,
boolean `dirty`, and nullable `release`; responses are not cached. If provenance
is unavailable, the CLI reports an error and the endpoint returns HTTP 503
rather than an invented version. Run the [release checks](#release-verification)
locally before attaching binaries to a GitHub Release.

## Known limitations

- Plain FB2 with a UTF-8 BOM or Windows-1251 encoding can fail importer format detection;
  UTF-8 FB2 without a BOM and FBZ are supported.
- Real KOReader device chapter-XPointer behavior has not been validated. Reflowable books
  retain the last device XPointer while syncing newer web percentage/time; PDF and CBZ
  positions use exact pages.
- Browser format support and offline storage vary by device/browser. DRM-protected books
  are not supported.

## Development

Development requires Go 1.27, Node.js 24.15.0, and pnpm 11.2.2.
Root-level `dev.cmd` and `dev.ps1` are optional, local-only launchers and are
Git-ignored; they are not included in a fresh checkout. Use the commands below
for the supported development workflow. On first use, enter the `setup_token`
printed by the backend to create an administrator; keep the token private.

On Windows, if Vite exits with `3221226505` or `-1073740791` (`0xC0000409`),
try updating to [Node.js 24 LTS](https://nodejs.org/en/download) 24.22.2 or a
newer 24.x release, then restart the terminal. The crash was reproduced with
Node.js 24.15.0 on one Windows system but not with 24.22.2; its underlying
cause is not confirmed. If a launcher stops both servers after the frontend
crashes, a browser shelves connection error can be a consequence.

To run without Vite while troubleshooting, first stop other servers using the
same data directory, then run in PowerShell:

```powershell
pnpm --dir web build
go run .\cmd\pandalibrary serve --data-dir .\data --listen 127.0.0.1:8080 --base-url http://127.0.0.1:8080
```

Open `http://127.0.0.1:8080`. Frontend edits require rebuilding and restarting
the server in this mode.

The preferred hot-reload workflow is `./deploy/dev.sh start`. It stops any
running dev servers, installs missing JS dependencies, rebuilds the embedded UI
when web inputs changed, rebuilds the Go binary, starts both services, and prints
the URLs. Use `http://localhost:5173` for UI work. UI edits hot-reload through
Vite while the servers run, so a UI-only change needs no command. Run
`./deploy/dev.sh stop` to stop both and remove generated dev artifacts while
keeping `deploy/data`.

Also install Task and staticcheck for the checks below:

```sh
go install github.com/go-task/task/v3/cmd/task@v3.54.0
go install honnef.co/go/tools/cmd/staticcheck@v0.8.2
go install github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1
pnpm --dir web install --frozen-lockfile
task build
task lint
task test
pnpm --dir web check
pnpm --dir web test
```

Run the app locally with `./pandalibrary serve --data-dir ./data --listen 127.0.0.1:8080`;
on Windows use `.\pandalibrary.exe`. `task build` rebuilds the web assets before
compiling the Go binary; a bare `go build ./cmd/pandalibrary` embeds whatever is
currently in `web/build`, so rebuild the frontend first after UI edits. `task build`
and `go run ./cmd/pandalibrary serve` also report the checkout's commit provenance
automatically. Go builds use embedded
VCS metadata; an unstamped `go run` resolves Git only in its source checkout.
Installed and container binaries never require Git at runtime. Start the frontend
with `pnpm --dir web dev`; its development server proxies `/api`, `/opds`, and
`/kosync` to `http://127.0.0.1:8080`. `VITE_API_PROXY_TARGET` overrides that backend.
For explicitly stamped release binaries, use
`node scripts/build-binary.mjs --output bin/pandalibrary --release v1.0.0`
from the tagged checkout; `GOOS` and `GOARCH` can select a target platform.
Run `pnpm --dir web test:e2e` for the blocking browser gate: two workers, no retries.
Reader specs (`src/lib/reader/**`, `src/routes/read/**`) run in a second single-worker
invocation because browser state crosses files there. `pnpm --dir web test:e2e:parallel`
and `pnpm --dir web test:e2e:reader` run each half alone. `pnpm --dir web
test:e2e:saturation` uses the old four-worker, one-retry budget as a non-blocking load
diagnostic; do not use it as a merge gate. Set `PANDA_E2E_BINARY` to a
built binary to run the suite against the real server and embedded SPA; see
[Release verification](#release-verification). The OCR specs need the self-hosted
models and run on their own: `pnpm --dir web test:e2e:ocr`. On Linux, install a
CJK font first or run the gate in the dedicated Playwright image; see
[CJK fonts for the OCR browser gate](web/README.md#cjk-fonts-for-the-ocr-browser-gate).

The [PDF engine](web/src/lib/reader/pdf/engine.ts) exposes the `PdfViewerEngine`
class, whose `setLayout`, `setZoom`, `zoomBy` and `rotate` methods drive the
view. Layouts are `single`, `single-continuous`, `split`, and
`split-continuous`. Zoom accepts `auto`, `page-actual`, `page-fit`, `page-width`,
or a scale from `0.1` to `5` (1 = 100%). PDF settings use `pdfLayout`,
`pdfZoom`, and `pdfRotation` in the existing format/book settings; the retired
`pdfCoverAlone` flag is ignored. Continuous layouts keep page placeholders but
render only nearby canvases. Highlight rectangles remain normalized in the
page's original orientation; rotation is applied only when selecting or
painting them.

Reflowable readers keep viewport zoom separate from typography size. Paginated
layouts reflow to the available viewport after zooming or resizing, so text that
no longer fits moves to the next page or wraps instead of being clipped or
requiring sideways scrolling.
Run the focused zoom/resize browser regressions with
`pnpm --dir web exec playwright test src/lib/reader/views/reflow-display.e2e.ts`.

Online reading uses HTTP Range requests instead of downloading a whole file.
[source.ts](web/src/lib/reader/source.ts) fetches aligned 256 KiB chunks, dedupes
concurrent reads, and keeps at most 32 MiB per open reader. PDFs use a custom
`PDFDataRangeTransport` with `disableAutoFetch`, so a 400 MiB PDF is not copied
into browser memory merely to open it. EPUB, FBZ and CBZ use a range-backed
`BlobReader` with foliate's ZIP reader; MOBI/AZW3 use the same source for PDB
record reads; FB2 still needs its complete XML before parsing. Explicit offline
saves still download and store the full file. If a proxy ignores Range for a file
larger than 32 MiB, the reader reports an error instead of silently downloading
the whole book.

### Comment image assets

A highlight comment can carry one image. Session-authenticated
`POST /api/v1/me/annotation-assets` accepts a raw PNG, JPEG
or WebP body (maximum 5 MiB; dimensions 1–8192 pixels). Writes require the same
origin protection as other session APIs. It returns
`{ "asset": { "sha256", "media_type", "size", "width", "height" } }` with `201`
for a new owner or `200` for a repeat upload. Validation failures expose problem
codes `asset_too_large` (413), `unsupported_media_type` (415), `invalid_image`
or `invalid_image_dimensions` (400).

`GET /api/v1/me/annotation-assets/{sha256}` serves only the current account's
images, with `private, no-store`, `nosniff` and a restrictive CSP. Identical images
share a file under `assets/<prefix>/<sha256>.<png|jpg|webp>` but have separate
ownership rows. The daily `annotation-assets-gc` job removes ownership older than
24 hours when no live highlight references it (`highlights.asset_sha256`); a blob
is removed only after its last owner is gone. Orphan sweep also recovers abandoned
files and deleted-account images. Both jobs can be run from **Admin -> Maintenance**.

For the comment-image integration, [prepare-image.ts](web/src/lib/reader/assets/prepare-image.ts)
exports `prepareAnnotationImage(file: Blob)`, returning
`{ blob, width, height, media_type }` (at most 2048 pixels / 2 MiB).
[assets-api.ts](web/src/lib/reader/assets/assets-api.ts) exports
`uploadAnnotationAsset(prepared)` and typed, localized errors.
[asset-cache.ts](web/src/lib/reader/assets/asset-cache.ts) exports
`annotationAssetUrl(sha256, signal?)`, `revokeAssetUrls()` and `clearAssetCache()`.
URLs come from an account-keyed IndexedDB cache with a 200 MiB per-account LRU
budget. Uploads and uncached downloads require a connection; cached images work
offline. A comment holds at most one image; replacing or removing it happens in
the note editor, and the image follows its highlight anchor when the comment
syncs. Revoke URLs when the reader is destroyed; sign-out also revokes them
and clears the cache. These helpers use the active offline viewer and the
existing Web Locks session guard.

### Release verification

Run the release checks locally after building the web assets and binary (PowerShell):

```powershell
$env:PANDA_E2E_BINARY = (Resolve-Path .\pandalibrary.exe).Path
pnpm --dir web test:e2e
node --test scripts\build.test.mjs
node web\scripts\build-version-check.mjs
node web\scripts\bookheap-restart-check.mjs
node web\scripts\container-check.mjs
```

Real-server tests allocate an unused loopback port and isolated temporary data, then stop
the server and remove that data on teardown. The Bookheap restart check kills the server
during a 150-book assignment, verifies an unfinished job on disk, restarts it on the same
data, and checks that the heap, import jobs, library, shelf and heap folder agree. Redacted server diagnostics are saved under
`web/test-results/`. `PANDA_E2E_PORT` can override the allocated port. Container checks use
Docker by default; set `CONTAINER_ENGINE=podman` for Podman (the checker explicitly builds
Docker-format metadata to preserve the healthcheck).

### Security checks

The baseline scan is three commands, all runnable without a global install:

```
go run github.com/securego/gosec/v2/cmd/gosec@v2.30.0 -quiet -conf .gosec.json ./...
go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...
pnpm --dir web audit
```

`.gosec.json` excludes only `G101` in `internal/db/sqlc`: sqlc-generated SQL
constants mention `password_hash` in column names, which the credential heuristic
misreads. Keeping that exclusion in config (instead of editing the generated
files) preserves `sqlc diff`. All three checks must report zero findings.
Suppressions are line-scoped and carry a reason: placeholder-list SQL (`G201`/`G202`), bounded
archive extraction (`G110`), operator-supplied CLI paths (`G304`), KOReader
protocol MD5 (`G401`/`G501`), and narrowing whose bound is checked immediately
before (`G115`). Actual findings were fixed in code: the database directory uses
mode `0750`, restore copies are root-scoped, row `Close` errors are checked, the
archive read limit has an `int64` guard, and UUIDv7 timestamps are clamped
non-negative.

SQL migrations are under [internal/db/migrations](internal/db/migrations/). Useful
operator commands are `pandalibrary migrate status`, `pandalibrary migrate up`, and
`pandalibrary migrate down-to <version>` (development only). Internal developer notes
(architecture, decisions, plans and task history) are kept locally in `docs/dev/`, which
is Git-ignored and not published.
