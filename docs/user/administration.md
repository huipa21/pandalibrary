# Administration

These features are available to administrator accounts only. Installation,
configuration, backups and upgrades are in the [project README](../../README.md).

## First administrator

On first start, open `/setup` and enter the one-time setup token from the server
logs. Treat the token and server logs as credentials. You can also create or
reset accounts from the command line:

```sh
./pandalibrary user create --username admin --admin
./pandalibrary user reset-password --username admin
```

Accounts created or reset from the command line must choose a new password at
their next sign-in; until they do, only the password-change screen is reachable.
A user created in the **Admin → Users** panel starts in **Pending**
status for the same reason and leaves it once the account sets its own password.

Stop the server before running database CLI commands (`user` or `migrate`).
They now share the server's exclusive data lock and fail clearly if it is in use;
use the admin account UI for changes while the server is running.

## Roles and permissions

Every account has a global role: **Administrator** or **Reader**.
Administrators manage the catalog, the upload review queue and every
server-wide setting. Readers browse the public library, read its books, keep a
private shelf and submit books for review.

PandaLibrary keeps exactly one public library. It cannot be created, deleted or
archived from the interface, and it is visible to every signed-in account. Each
account also has one private library, called the **Private Library** in the
sidebar. Private-shelf books are private to their owner and stay invisible to
administrators.

Public-library books are readable by every signed-in user. Editing, deleting and
moving them is an administrator action.

## Adding books

There are three ways to add books:

- **Upload in a library.** Open the public library or your private library and
  use the upload button in its toolbar. The target is always that library.
  Administrators upload straight into the public library; readers use
  **Submit A Book**, and their submission waits for review. Private-library
  uploads are imported immediately.
- **Drop folder.** Files copied into the drop folder are imported
  automatically once they have stopped changing for three seconds. A subfolder
  named after a library's slug imports into that library; files at the top level
  need a default library.
- **Existing books** stay where they are; only administrators change library
  information.

The upload dialog checks each file's name, format and size, shows progress and
keeps failures in the list so they can be retried. Accepted uploads are
imported one by one; successful imports refresh the library, the sidebar and
any open shelf lists.

Book details are read from the files and can be filled in from online metadata
providers.

## Reviewing submissions

Reader submissions never create a book until an administrator approves them.
They wait in a sandbox, so they do not appear in the catalog, search,
statistics, reading history, OPDS or sync.

Open **Admin → Uploads → Pending Review** to see the queue. Each row shows the
title, file name, submitter, file size and submission time. A row whose file is
byte-identical to another pending submission says so, so two copies of one
document are told apart from two different documents. **Preview** opens the
cover and a PDF preview without touching reading data (other formats show
metadata only); **Approve** imports the submission into the public library and
records the submitter as the book's uploader; **Reject** requires a reason and
notifies the submitter. **Delete** removes a rejected submission and its sandbox
file. Several pending submissions can be approved together. A failed or
duplicate import returns to the queue so it can be retried or rejected.

Submitters and administrators receive a message for each outcome.

## Upload limits

Uploads are limited per account and per target: the public library and the
private library have separate sliding windows, so using one never consumes the
other. Administrators are exempt.

**Admin → Uploads → Upload Limits** configures, for each scope, the number of
books and the total size allowed in one hour and in six hours, plus the number
of public submissions that may wait for review at once. Sizes are entered in
MiB. The six-hour limit cannot be lower than the hourly limit.

Limits only affect new uploads. Rejecting, approving or deleting a submission
does not refund the used quota, and failed requests do not consume it. A
refused upload returns a message that names the scope, the window, the limit
and the time to wait.

## Messages

The envelope button in the header opens the persistent message center. It shows
all messages in one list; long messages are truncated until you select a row to
expand the full text. Unread messages are shown in bold, and opening an unread
message marks it read. An unread badge refreshes on focus and every minute while
the page is visible.

Select the checkbox on one or more messages, or select all loaded messages, then
choose **Delete Selected Messages** to remove them. Deletion only affects your
own inbox and cannot be undone.

System messages cover six events. New submissions waiting for review are sent
to administrators, and approval or rejection results are sent to the submitter.
Import failures are sent to the uploader, or to administrators when a job has no
owner, such as one found in the drop directory. When an import fails during the
review conversion, the item returns to the review queue for administrators to
retry or reject, so no separate import failure message is sent. Scheduled
database backup failures are sent to administrators. Account role changes are
sent to the user whose role changed. Each user keeps at most 100 read messages;
read messages older than 30 days are removed automatically. Unread messages are
never deleted automatically.

Messages are stored, so they survive navigation and restarts; an approved book
link is still shown when the message is opened after the book was removed.

## Moving books

Each book belongs to exactly one library. Moving your own private book back to
the public library publishes it; administrators can move any book they can see
into a public library. A reader's publication copy waits for review in
**Pending Review**, while an administrator's copy is imported immediately and
never enters the review queue. A book can enter only its owner's private
library, and administrators cannot move books into or out of another reader's
private shelf.

Collections are logical groups and can include books from different libraries.
Duplicate detection applies within the destination library. Uploading a file
whose content already exists in another library still imports it into the
destination library and reuses the same blob; the upload dialog only adds a
notice naming that other book, and the notice is skipped when that copy is in
the trash. A duplicate inside the destination library is rejected, and a book
already in the destination library cannot be imported twice. A hidden state is
cleared on a move.

On disk, immutable content-addressed files and covers are shared between
library copies, rather than duplicated into per-library folders. Moving a book
does not rename its blobs. Deleting a book never immediately deletes shared
media; orphan cleanup retains blobs while any book still references them.

## Storage

**Admin → Storage** (`/admin/storage`) reports how much space the server uses and sets the
private-shelf quota.

**Site Storage** totals the site's Libraries, Books, Files, Logical size,
Physical size and Staging size, then shows a Trash subtotal for books, files and
bytes. The **Libraries** table repeats the figures for each library with Books,
Files, Logical Size, Trash and Types. **Types** is the format distribution: each
format's file count and size. Private shelves appear as **Private Library ·
username** and show only the owner's username and usage; the table never shows
their book titles, file names or covers. The **Staging** card separates the
public heap from **Private Heap**, which lists each account's staged item count
and size.

### Logical and physical sizes

Logical size counts a file once in every library that references it, so a file
shared by several libraries is counted in each one. Physical size counts each
`(sha256, format)` pair once across the whole server. **Disk** shows the space
the data directories actually occupy; when that scan takes longer than ten
seconds, the report shows **—** rather than an incomplete figure.

### Private-shelf quota

**Private Library Quota** sets **Max Books** (default 100), **Max Files** (default
unlimited) and **Max Size** (default 1 GiB) for non-administrator private
shelves. Enter **0** to make a limit unlimited. Public-library uploads do not
count toward the private quota, and an administrator's own private shelf is
exempt. Private uploads are imported into the private shelf automatically; staged
files that have not been imported yet count toward the file and size limits.

Books and files in the Trash continue to count toward the quota — book count,
file count and bytes — until the Trash is emptied or the items are deleted
permanently. The quota card keeps **Save** and **Discard** for unsaved changes.
**Refresh** reloads the storage report and the saved limits; confirm the current
values before saving.

## Cloud backup

**Admin → Cloud Backup** (`/admin/cloud`) shows one card per configured target.
Each card reports **Backed Up**, **Queued**, **Failed** and **Too Large** object
counts plus the uploaded bytes, and offers an **Enabled** switch and **Retry
Failed**. **Sync Now** starts the `cloud-sync` maintenance job, which otherwise
runs every five minutes in the background. The panel is only available when a
target URL is configured; otherwise it explains which environment variable is
missing.

Targets are WebDAV bridges, one slot each for `onedrive` and `baidu`. The bridge
owns provider OAuth and token refresh, so the application only needs a base URL
and optional Basic credentials. Uploads are per-object and content-addressed:
re-running sync never duplicates data, and a cut-off upload resumes on the next
run with exponential backoff.

The bridge is optional. With `PANDA_CLOUD_ENABLED=false` the server creates no
client and no maintenance job, so leaving OpenList or Alist stopped changes
nothing: startup, reading and importing never contact the network. Credentials
come from the process environment and are sent as a Basic auth header; they are
never written to the database, embedded in a URL, logged, or returned by this
page, which reports counts only. Keep the bridge on a private network or a
loopback port.

Objects above a target's maximum size are marked **Too Large** instead of
retrying forever. Baidu Netdisk's public API caps a single file at 4 GiB
regardless of membership, so a large book can only be mirrored to OneDrive.

### Tiered storage

With `PANDA_TIER_ENABLED=true`, the hourly `tier-sweep` job removes local book
bytes that have not been read for `PANDA_TIER_EVICT_DAYS` **and** are confirmed
on every enabled target that can hold them. The confirmation is a fresh `HEAD`
whose size must match the catalog; when it fails the object is requeued and the
local file stays. Catalog rows, covers, metadata, reading progress, annotations
and the book's place in every shelf are untouched, so an evicted book still
appears in the catalog.

Opening an evicted book fetches it back once, verifies the SHA-256, and publishes
it atomically before serving. The reading client retries while that runs, so the
first open shows a loading state rather than an error. `PANDA_TIER_CACHE_BYTES`
adds a hard local budget: when `files/` exceeds it, the oldest warm blobs are
evicted first. Nothing is ever evicted while no target is enabled, or before the
first full sync has a verified copy.

### Restoring cloud copies

Cloud targets hold the blob tree and the newest database snapshots, not the full
`.tar.gz.age` archive. After restoring a database snapshot, run with the server
stopped:

```
pandalibrary cloud restore --target onedrive --data-dir /data
```

The command re-downloads every object recorded as backed up, verifies each
SHA-256 and writes it through the blob root, then reports restored, skipped and
failed counts. A non-zero failure count exits non-zero so a script can retry.
The daily `cloud-verify` job samples recorded objects and requeues any that
disappeared from the target.

A full archive only contains blobs that were on disk when it was created, so an
evicted book is absent from it. Restore the database first and then run the
cloud restore above to bring those books back. Keep at least one cloud target
reachable whenever tiered storage is enabled, because an evicted book's only
copy lives there.

## Admin pages

| Page | What it does |
|---|---|
| **Appearance** | Set the server-wide default cover size and spacing for phone, tablet, small-screen desktop and large-screen desktop layouts |
| **Users** | Search accounts by category; select numbered rows for single-account editing or bulk enable, disable, revoke and delete actions. Server CLI help is at the bottom |
| **Uploads** | Three tabs: **Uploads History** lists every accepted upload with its status; **Pending Review** previews, approves and rejects reader submissions; **Upload Limits** sets the per-scope sliding windows and the pending-review cap |
| **Metadata Providers** | Configure the nine built-in online sources, which are defined in server code; the page only offers enabled-state, priority and credential settings, with no controls to add or remove sources. Amazon, Open Library, Goodreads and Google Books are enabled by default; Crossref, OpenBD and Douban are off by default; NeoDB and Hardcover need an API token and start disabled. Select a source to enable or disable it, change its priority or API token, and set its base URL (NeoDB only). See [Metadata providers](#metadata-providers) |
| **Dicts** | Manage the dictionary providers used by **Look up** (Merriam-Webster presets), their priority and the lookup cache; see [Dictionaries](#dictionaries) |
| **Maintenance** | See scheduled jobs and run one now: database backup, cleanup, unused annotation images, orphaned file removal, database optimization, search index checks, database checkpoint, cloud sync, cold-file eviction and cloud verification |
| **Storage** | See site and per-library storage totals and format distribution, and set the private-shelf quota; see [Storage](#storage) |
| **Cloud Backup** | See per-target backup counts, enable a target, retry failed uploads and start a sync; see [Cloud backup](#cloud-backup) |
| **Backup Restore** | Save an encrypted database `.tar.gz.age` archive plus a hardlink media snapshot; download media as resumable `.tar` volumes; restore a backup, which closes the site, restarts the server automatically and replaces the database; the header lock switch closes the whole site for maintenance |

Hiding books is personal, not an admin task: each reader hides personal-shelf
books and unlocks the private shelf with the eye icon and their account password
to show them again. Administrators cannot see personal shelves or the books
hidden on them, and do not manage other readers' hidden books.

Resetting a password or disabling an account signs the user out everywhere and
revokes their app passwords.

The daily **Unused annotation images** job removes image ownership older than
24 hours when no live highlight references it (`highlights.asset_sha256`).
Shared image files are kept while another account still owns them. Orphaned
file removal also cleans up abandoned images and images belonging to deleted
accounts. Permanently deleting a trashed book or purging deleted annotations
removes the comment images they own.

## Editing book metadata

On a book page, administrators have a **Metadata** tab between **Details** and
**Files**; **Edit metadata** in the **Details** card opens it as well. Other
users do not see the tab. The tab initially shows the saved metadata read-only,
including tags, genres, moods, age rating, content rating and series total.
A small badge beside each field shows where its saved value came from. Select
the **Edit** pencil under the cover to enable editing; it becomes the **Save
metadata** icon. The adjacent restore icon is enabled when there are unsaved
changes and restores the values from before editing. Saving returns to read-only
mode and disables restore. No provider lookup is required for direct edits.
Contributors retain their order and roles, and series positions and
identifiers can also be edited. Identifiers and provider ratings are in the
initially expanded **Provider metadata** section; ratings can only be copied from
search results. Remove every tag to save an empty tag list. Leaving the tab
with unsaved changes asks for confirmation.

Select the **Search metadata** icon next to restore under the cover to search
providers. The ISBN, title and author are prefilled from the book and can be
changed; uncheck providers to search only some of them. With an empty ISBN and
title, the search uses the book's saved metadata. Select **Search providers**
to search the chosen sources concurrently. Only sources that return candidates
have a tab. Select a source tab and, if it
has several matches, an alternative to compare with your draft values on the
same rows. Buttons between the columns copy a found value or restore that
field's saved value. You can mix fields from several sources; switching tabs
does not discard edits. **Use all found values** copies available values without
clearing fields the source does not supply. Individual empty values can still
be chosen to clear a field.

Copying values only changes the draft. **Save metadata** commits manual edits
and selected provider values together, preserving their field sources, then
returns to the read-only **Metadata** tab. Use the **Metadata** back button to
return without saving and continue editing the draft. Editing
a copied value manually makes that field a manual edit. Covers are previewed
through the server, not downloaded directly from a provider in your browser.
Failed saves keep the draft for retry. Expired provider results must be searched
and chosen again before saving.

For API clients, `POST /api/v1/books/{id}/metadata/apply` accepts
`{request_key, fields: {field: {provider, reference}}, patch?}` and returns
`{book}`. The optional `patch` uses the catalog metadata patch shape; it cannot
include `library_id` or a field already selected in `fields`. Selected values
come from the server's cached candidates. Requests without provider selections
should use `PATCH /api/v1/books/{id}` instead.

## Metadata providers

The nine built-in metadata sources are defined in server code. The page only
offers enabled-state, priority and credential settings and has no controls to
add or remove sources. Amazon, Open Library, Goodreads and Google Books are
enabled by default; Crossref, OpenBD and Douban are off by default; NeoDB and
Hardcover need an API token and start disabled. Select a source to change its
enabled state, priority, API token, and — for NeoDB only — its base URL.

The **Auto-Complete** switch at the top of the page is off by default and is
available to administrators only. When it is on, each newly imported book fills
only its empty fields from the first enabled source that returns a usable
result, sending the book's ISBN or title to those sources. Existing books are
never revisited, and fields that already have a value are left untouched.

**Check All Sources** and the **Check** action on a single source run a live
probe rather than reusing a cached result. Each probe runs three stages: a
network connection check, a real lookup with a fixed ISBN, and a cover
download. The report shows the latency of each stage and a specific failure
code when a stage fails, such as `cover_url_missing`, `cover_url_unsafe`,
`cover_dns_failed`, `cover_connect_failed`, `cover_http_status`,
`cover_too_large`, `cover_decode_failed`, `cover_timeout` or
`cover_upstream_error`. A probe may recommend changes, but nothing is applied
until an administrator confirms it; a check never enables a source or reorders
priorities on its own.

Covers are previewed through the server, never downloaded directly from a
provider in the browser, and are prefetched when a metadata search returns its
results. If a cover cannot be fetched, an administrator can upload a local
cover instead, and the UI shows the specific failure code so the reason is
visible. Cover download behaviour can be tuned in the metadata settings: an
outbound proxy, a cover User-Agent, a cover Referer and additional allowed
cover hosts. These settings do not weaken the SSRF protections: cover and
lookup targets must still resolve to public IP addresses and match the host
allowlist.

## Dictionaries

The reader's **Look up** action uses online dictionary providers configured by
an administrator. PandaLibrary does not ship dictionary data itself.
**Admin → Dicts** lists the providers, their priority and status, and the
lookup cache.

### Merriam-Webster presets

Two built-in presets provide English → English lookups:

- **Merriam-Webster's Collegiate Dictionary:** definitions, pronunciation,
  audio pronunciation that readers can play from the lookup panel, etymology
  and examples.
- **Merriam-Webster's Collegiate Thesaurus:** synonyms, antonyms, related words
  and concise definitions.

Each preset needs its own free API key from
[dictionaryapi.com](https://dictionaryapi.com/register/index). The provider
list always shows every adapter supported by the server. Selecting an
available preset adds it disabled. Save its key, run **Test** (which checks
discovery and a real lookup), and then enable it. Changing the key clears that
verification. Removing a preset leaves it in the list as **Available**, where
it can be selected to add it back. The presets query
`https://www.dictionaryapi.com/api/v3/references/{collegiate|thesaurus}/json/<word>?key=<key>`.

Use of the Merriam-Webster API is subject to its terms, including the
non-commercial conditions of the free tier and attribution requirements;
review them at [dictionaryapi.com](https://dictionaryapi.com/) before enabling
the presets.

### Provider catalog

The provider list contains every provider defined in PandaLibrary code. Each
provider has its own request builder and response parser, so adding a provider
is a code change covered by tests rather than accepting an arbitrary URL and
key. The server owns defaults such as priority, the signup link and credential
rules. Selecting an **Available** provider adds it to the configured list.

After adding a provider, save its key, run **Test**, then enable it. **Test**
performs a real lookup. Changing the key clears verification and disables the
provider until it is tested again.

Custom dictionary providers from older releases are removed automatically by
the next startup migration. Their cached responses may remain in the lookup
cache until it is cleared.

### Keys, priority and results

API keys are stored on the server and are write-only: they are not shown again
after saving. Provider settings, including keys, are stored in the main
PandaLibrary database, so they are included in full-data backups.

Each provider has a **priority**; lower numbers are queried and shown first.
A lookup combines the results of all enabled providers that serve the chosen
direction, and readers see each dictionary's name with its entries. If one
provider fails, the others still answer. Without an enabled provider, lookup
offers no directions. If no provider for a direction can be reached, readers
see the dictionary as unavailable (HTTP 503); collecting words into wordbooks
still works, without dictionary snapshots.

### Lookup cache

Meanings and pronunciations rarely change, so successful provider responses
are cached in a separate SQLite file, `<data-dir>/dictionaries/cache.db`.
Responses with results are kept for 365 days and empty results for 7 days.
The cache reduces API usage and speeds up repeated lookups. **Admin → Dicts**
shows each provider's cached word count and a clear-cache icon in the
top-right corner. The cache is not included in backups and can be deleted
safely; it is rebuilt as readers look up words.

### Dictionary API

| Request | Purpose |
|---|---|
| `GET /api/v1/admin/dictionary/providers` | List providers and their status |
| `POST /api/v1/admin/dictionary/providers` | Add a catalog provider |
| `PATCH /api/v1/admin/dictionary/providers/{id}` | Change a provider's key, address, name, priority or enabled state |
| `DELETE /api/v1/admin/dictionary/providers/{id}` | Delete a configured provider |
| `POST /api/v1/admin/dictionary/providers/{id}/test` | Test a provider's connection |
| `DELETE /api/v1/admin/dictionary/cache` | Clear the lookup cache |

## Backups

A full-data backup is a set: an encrypted database archive plus a media snapshot.

- `full-<timestamp>-<set>.tar.gz.age` in `<data-dir>/backups/` holds a consistent
  SQLite snapshot (accounts, reading state, settings and credentials) and its
  manifest. It is encrypted with `age` using a passphrase supplied at creation;
  the server never stores it, and **if the passphrase is lost the database archive
  cannot be recovered**.
- `sets/<set>/` in the same directory mirrors `files/`, `covers/`, `assets/`,
  Bookheap and drop contents with hardlinks, copying only when a configured
  external folder lives on another filesystem. Unchanged media shares inodes, so a
  new backup adds mostly directory entries; deleting a backup unlinks only the
  snapshot and never touches live files. **The media snapshot is not encrypted.**
- `tmp/` (import staging) is not part of a backup: it is transient and rebuilt from
  the database.

Configured external Bookheap/drop folders are included and restored to the
directories configured on the target server. Managed directories must not overlap
each other or the backups/database directory, and must not be symlinks. Do not copy
into or otherwise externally change managed folders while a backup is running; the
snapshot would fail validation.

A hardlink snapshot protects against accidental deletion and supports rollback, but
it is not a second physical copy: it does not survive disk failure. Download the
media volumes for an off-site copy, and store them securely because they are not
encrypted.

### Maintenance mode

The lock switch in the **Backup Restore** page header closes the whole site
immediately. While it is on, every write is refused with `503`: uploads,
drag-and-drop imports, reading-progress sync and metadata edits all pause, while
`GET`/`HEAD` reads, restore and cancel, the switch itself, sign-in and sign-out,
the health check and the version endpoint keep working. Turning the switch off
reopens the site at once.

The state is persisted in `<data-dir>/maintenance.json`, so it survives a
restart and is **not** rolled back when a database backup is restored. A
restore-driven window stays on after the restart so you can check the restored
data before reopening the site.

Maintenance mode does not pause background work. The drop folder and Bookheap
importers keep running and keep writing; with a manual window those rows stay,
but a restore-driven window discards them together with the old database. The
files they import are content-addressed shared blobs, so some may remain as
orphans until the scheduled orphan sweep removes them.

### Full-data API

All routes require an administrator session cookie. POST and DELETE routes enforce the same
origin protection as other administration APIs. Errors use the normal problem
JSON response.

| Request | Successful response |
|---|---|
| `GET /api/v1/admin/backups` | `200 {"backups":[{"name":"full-….tar.gz.age","set":"…","size_bytes":123,"created_at":"RFC3339","encrypted":true,"media":{"entries":1,"bytes":2,"linked":true,"parts":1,"part_size":536870912}}],"restore_pending":false,"restart_required":false,"progress":{"state":"idle",…},"max_archive_bytes":17179869184}` |
| `POST /api/v1/admin/backups` | `202 {"status":"accepted"}`; poll the list for `progress` and the new row |
| `GET /api/v1/admin/backups/{name}` | `200` encrypted age attachment (supports range downloads) |
| `GET /api/v1/admin/backups/media/{set}[?part=N]` | `200 application/x-tar` attachment; supports `Range`, `ETag` and `If-Range`. Each volume is at most 512 MiB |
| `DELETE /api/v1/admin/backups/{name}` | `204` with no body; deleting a database archive also removes its media snapshot; unknown or invalid names return `404` or `400` |
| `POST /api/v1/admin/backups/restore` | `202 {"status":"staged","kind":"database","set":"…","missing":0,"total":42,"restore_pending":true,"restart_required":true,"message":"…","staged_at":"RFC3339"}` |
| `POST /api/v1/admin/backups/restore` (media volume) | `202 {"status":"media_staged","added":7,"skipped":1,"restore_pending":true}` |
| `POST /api/v1/admin/backups/apply` | `202 {"status":"restarting","restart_in_seconds":30,"restart_at":"RFC3339"}`; closes the site and schedules the automatic restart (0–300 seconds) |
| `DELETE /api/v1/admin/backups/restore` | `204` with no body; discards a staged restore and closes a maintenance window opened by it |

Creation is asynchronous. While it runs the site is **read-only**: `GET`/`HEAD`
keep working, other mutations answer `503` with `Retry-After: 3`, and the Backup
Restore page shows a progress bar with the current file, entry counts and byte
counts.
The exclusive window covers the database snapshot, the media hardlink pass and the
database archive verification — seconds for the media pass, plus compression and
encryption of the database.

Create an encrypted backup with a JSON passphrase:

```sh
curl --fail -b cookies.txt -H 'Content-Type: application/json' \
  -d '{"passphrase":"correct horse battery staple"}' \
  https://books.example.org/api/v1/admin/backups
```

The passphrase is sent in the request body over HTTPS and is never returned or
logged. It is not stored by the server.

Restore accepts either `application/json` with
`{"name":"full-….tar.gz.age","confirm":true,"passphrase":"…"}` for a
server-saved archive, or a `multipart/form-data` upload with
**`confirm=true` first, then `kind` (`database` or `media`), optionally
`passphrase` (database only), then `file`**. For a legacy unencrypted `.tar.gz`
archive, omit the passphrase or send an empty string. For example:

```sh
curl --fail -b cookies.txt -H 'Content-Type: application/json' \
  -d '{"name":"full-….tar.gz.age","confirm":true,"passphrase":"correct horse battery staple"}' \
  https://books.example.org/api/v1/admin/backups/restore

curl --fail -b cookies.txt -F confirm=true -F kind=database \
  -F 'passphrase=correct horse battery staple' -F file=@full-backup.tar.gz.age \
  https://books.example.org/api/v1/admin/backups/restore

curl --fail -b cookies.txt -F confirm=true -F kind=media \
  -F file=@full-20261215-055447-<set>-media-part001-of002.tar \
  https://books.example.org/api/v1/admin/backups/restore
```

The database archive is bounded to 16 GiB encrypted, 64 GiB expanded, 16 GiB per
file, 100,000 entries and 32 nested path separators. Media volumes are limited to
512 MiB of entries each so they fit the default `PANDA_MAX_UPLOAD_MB` request cap;
an entry larger than that occupies its own oversized volume. Decryption happens
during staging, before validation. Validation checks the archive format/version,
safe paths, regular files and directories only, duplicate entries, file
sizes/checksums, the gzip footer, SQLite integrity, foreign keys, the binary schema
version and that every referenced managed blob exists in the live store or the set
snapshot. Media volumes accept only regular files under a managed media root and
skip blobs that already exist. Symlinks, hard links and special files are rejected.
Use the same schema version of PandaLibrary to restore a database archive.

A missing, too short, or incorrect passphrase returns `400` and does not stage
anything. An invalid archive also returns `400` without changing live data.
Oversized HTTP requests return `413`; an already staged restore returns `409`
(it is not silently overwritten). Missing saved archives return `404`.

### Restore lifecycle and recovery

Restoring from the page stages first, then closes and restarts the site. The
server validates the archive, keeps only the verified SQLite snapshot
(`backups/.pending-restore.db`, mode `0600`) plus a `.pending-restore.json`
marker, and starts a maintenance window with a countdown of about 30 seconds.
Any change made after the backup point, including uploads and reading progress
during the countdown, is discarded. A `202` response means staged, not yet
restored.

The restart is performed by the same PandaLibrary process (`syscall.Exec`), not
by the container runtime, and usually takes one to two seconds. After the
restart, and before SQLite is opened or workers and listeners start, the
snapshot is validated once more and the database is replaced. The maintenance
window stays on after the restart, so review the restored accounts, libraries
and reading state before turning the lock switch off. Readers see the
site-wide maintenance banner within about 10 seconds — the administrator who
started the restore sees it immediately — including the restart
countdown and a warning that records made during the window will not be kept.
If the restart does not come back, the server log says so and the process or
container must be started by hand.

Before the countdown ends, **Cancel Staged Restore** discards the staged
snapshot and turns off a maintenance window that the restore opened (a window
opened by hand stays on). With the UI unavailable, stop the server and remove
`backups/.pending-restore.json` together with `backups/.pending-restore.db`
(version 2), or `backups/.pending-restore.tar.gz` for a legacy archive,
**provided no `.restore-journal.json` exists**.

Staging errors are reported on the page and leave live data untouched: a
missing, too short or incorrect passphrase, an invalid, damaged or incompatible
archive, and a restore that is already staged. A failed restore no longer
prevents the server from starting. If the staged database is missing or
corrupt, or referenced media files are still missing, the server starts on the
current data instead of refusing to start and reports the reason at the top of
the Backup Restore page as an error notice: the localized conclusion, the
failure time and the original reason stay visible until the next successful
staging. An unusable staged database is moved to
`backups/.failed-restore-*` and its rejection is recorded in
`backups/.restore-failure.json`. Only a failure while rolling back a recovery
journal still aborts startup.

The server decrypts an uploaded database archive while staging, so startup never
needs the passphrase again. Protect the data directory accordingly; the
passphrase itself is not persisted. Media volumes merge into the live store as
they are uploaded: blobs are immutable and content addressed, so an existing
file is skipped and re-uploading a volume is harmless. A recovery journal and
same-filesystem sibling renames permit rollback after replacement errors or an
interrupted process. Legacy version-1 archives still replace the database and
every managed directory.

Allow free disk space for the snapshot database, the encrypted upload while it is
decrypted, and the old database kept during the rename. Media volumes only write
files that are absent. Ordinary process interruption is recoverable;
filesystem/device failure and sudden power loss still require off-site backups
(Windows does not support directory fsync here).

For an offline recovery when the UI is unavailable:

```sh
# Stop every PandaLibrary process using this data directory first.
PANDA_DROP_DIR=/media/drop PANDA_BOOKHEAP_DIR=/media/heap \
  ./pandalibrary restore --data-dir /data --file full-backup.tar.gz.age \
  --passphrase-file /secure/backup-passphrase --confirm

# With off-site media volumes, repeat --file for each volume:
PANDA_DROP_DIR=/media/drop PANDA_BOOKHEAP_DIR=/media/heap \
  ./pandalibrary restore --data-dir /data --file full-backup.tar.gz.age \
  --file full-…-media-part001-of002.tar --file full-…-media-part002-of002.tar \
  --passphrase-file /secure/backup-passphrase --confirm

# Legacy unencrypted archive:
PANDA_DROP_DIR=/media/drop PANDA_BOOKHEAP_DIR=/media/heap \
  ./pandalibrary restore --data-dir /data --file full-backup.tar.gz --confirm
# Start with the same data/drop/bookheap configuration to apply the staged restore.
```

When `--passphrase-file` is omitted for an encrypted archive, the CLI prompts
without echo. Do not pass the passphrase as a command-line argument. The CLI
validates and stages only; it reports that restart/startup is required.
The server and database CLI commands share a process data lock, so restoration
cannot replace a database still open by another cooperating PandaLibrary process.
Do not run older binaries or external SQLite tools against the same directory.
Keep the configured external folders exclusive to this application.

The pending database is plaintext; keep the data directory private. Never delete
or edit the recovery journal or `.panda-old-*` siblings during an interrupted
restore; let startup recover them first. Restoring also restores
sessions, app passwords, setup state and account credentials from the backup.
It does **not** automatically invalidate restored credentials or sessions:
password changes, account disabling and credential revocations made after the
backup are undone. An unexpired session or app password in the backup can become
valid again. Browser/PWA caches and offline queues are not reset by the server.
Clear stale offline data/queues before reconnecting clients, and revoke sessions
or rotate credentials as appropriate before allowing sync against restored data.
