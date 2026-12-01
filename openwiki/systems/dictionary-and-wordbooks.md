---
type: concept
title: Dictionary Lookups and Wordbooks
description: How PandaLibrary answers word lookups through administrator-configured dictionary providers with an on-disk response cache, records per-book lookup history with dictionary snapshots, and manages wordbook collections with imports, exports, and custom covers.
tags: [dictionary, wordbooks, vocabulary, cache, providers]
verified:
  - by: openwiki/0.9.0
    at: 2026-12-01T04:12:03.490Z
sources:
  - id: openwiki-source-caa3f878941488b6feb3dc2a
    resource: repo://internal/dictionary/cache.go
  - id: openwiki-source-735ebe241b524683ae67021c
    resource: repo://internal/dictionary/catalog.go
  - id: openwiki-source-bcf695828eb4794a6f5a6e0c
    resource: repo://internal/dictionary/service.go
  - id: openwiki-source-2c1359cb52da5335f782a24d
    resource: repo://internal/dictionary/types.go
  - id: openwiki-source-c3b09e2ca3c61b14b5d31b6f
    resource: repo://internal/wordbooks/covers.go
  - id: openwiki-source-2450aab68ddc72e2a4bf9f08
    resource: repo://internal/wordbooks/wordbooks.go
  - id: openwiki-source-30b6fcb1d4dd097c77cc7189
    resource: repo://internal/words/words.go
generated: { by: "pi", at: "2026-12-01T04:12:03.490Z" }
---

# Dictionary Lookups and Wordbooks

Three cooperating packages cover vocabulary features: `internal/dictionary`
resolves a selection to definitions through online providers,
`internal/words` stores per-book lookup history, and `internal/wordbooks` stores
personal collections of saved words with their own snapshots.

## Languages and Providers

Lookups run between English, Simplified Chinese, and Japanese (`en`, `zh`, `ja`);
Chinese is always Simplified. Providers are **code-defined, not arbitrary URLs by
default**: `ProviderCatalog()` enumerates the built-in presets, and an
administrator configures credentials for them.

| Preset kind | Directions | Endpoint |
| --- | --- | --- |
| `merriam-webster-collegiate` | English → English | `dictionaryapi.com` v3 collegiate JSON |
| `merriam-webster-thesaurus` | English → English | `dictionaryapi.com` v3 thesaurus JSON |

Presets carry a default priority, a signup URL, a source identifier used in
results, and a request base URL; both require an API key entered under **Admin →
Dicts**. A third kind, `custom`, exists for an HTTP endpoint that speaks the
PandaLibrary lookup schema (`q`, `from`, `to`, `limit` → `Result` JSON). Custom
providers are deliberately **not** offered in the catalog picker because their
response schema is unbounded, and their status must be tested before use.

Changing a key or a custom provider's address disables that provider until it is
tested again — configuration edits never silently keep serving with stale
credentials. `TestProvider` performs a real lookup (or a health probe for presets)
and records the resulting status and per-direction availability.

## Lookup Flow

`Service.Lookup`:

1. Trims the query and enforces 1–64 runes; rejects unknown languages; clamps the
   limit to a default of 20 and a maximum of 50.
2. Loads the enabled providers and a **generation counter** that changes whenever
   provider configuration changes.
3. Normalizes the term with NFC + lowercase and queries every usable provider
   **concurrently**, each writing into its own slot.
4. Aggregates entries in priority order, truncates to the limit, fills missing
   `from`/`to`, ensures `definitions` is never null, and prefers the first entry's
   headword as the returned term.

The aggregation is honest about partial failure. If no provider serves the
requested direction, the result is `ErrNotConfigured`. If every serving provider
failed, the caller gets `ErrUnavailable` ("every dictionary provider failed"),
except when the failure was a validation error, which is reported as `ErrInvalid`.
If at least one provider succeeded, the merged result is returned with whatever
entries are available — one flaky provider never blanks a working lookup.

Matching kinds are explicit: `exact` (headword, reading, or script variant),
`lemma` (inflected form reduced to its dictionary form), and `prefix` (longest
dictionary word at the start of the selection).

## Response Cache

Successful provider responses are cached in a **separate SQLite database** at
`<data-dir>/dictionaries/cache.db`, not in the application database:

```sql
responses(provider_id, request, body BLOB, empty, fetched_at, expires_at)
```

- Keyed by `(provider_id, request)` where the request string encodes the preset
  word or the custom provider's direction and normalized term.
- Entries with results live 365 days; empty responses live 7 days so a newly added
  word is retried sooner.
- Pruning runs at most hourly and after every 1000 inserts, deleting expired rows.
- Cached bodies are re-parsed on read; a body that no longer parses falls through
  to a live fetch instead of failing the lookup.
- `ClearCache` (admin) empties the table.

Because the file is separate, it is **not** part of full-data backups and can be
deleted safely — a fact the deployment docs call out explicitly.

## Per-Book Lookup History

`internal/words` records every lookup against the book being read:

- `Lookup` verifies the viewer can see the book through the catalog, normalizes
  the term into a lookup key, validates `kind` (`word` or `phrase`), validates the
  language pair, and normalizes the reading source (`book_file_id`, `locator`
  JSON, `fraction` in 0–1, chapter).
- The dictionary result is stored as a **snapshot** on the history row, so a later
  provider change or outage does not rewrite what the reader already saw.
- A failed or empty lookup is still recorded with status `no_result`, and the error
  is returned to the caller after the record is written — history never lies about
  an attempt.
- History is capped at 1000 words per book and 10000 per wordbook; exceeding the cap
  reports `limit_reached` rather than silently discarding.
- `Record` stores a wordbook capture in the same history, even with no entries.
- Listing is cursor-paginated (`book_words` kind, scope `userID:bookID` plus the
  search query) with the same signed-cursor rules as the catalog, and rows carry
  their wordbook references so the UI can show where a word was saved.

## Wordbooks

A wordbook is a personal collection. Entries carry `kind` (`word`, `phrase`,
`sentence`, `passage`), `text`, an optional user `definition` and `note`, a
dictionary **snapshot** (`dictionary_entries`, up to 100 entries, ≤ 256 KiB of
JSON), and a source reference back to the book, file, locator, fraction, and
chapter.

Validation is strict and server-side:

- `sentence`/`passage` entries may not carry a user definition; unknown kinds are
  rejected.
- Text, definition, and note are limited to 100 000 characters; titles and
  chapters to 2000.
- Each dictionary entry needs a source, headword, valid language pair, one of the
  three match kinds, a non-null definitions array, and an `https` audio URL when
  present.
- Names are 1–200 characters, descriptions ≤ 2000, and each wordbook holds at most
  10 000 entries.

Capturing enriches live: `Capture` looks the text up across **every** available
direction from `Status` and appends deduplicated snapshots (max 100), recording a
`dictionary_warning` instead of failing the save when lookups fail. The word is
always saved — the warning states the snapshot is incomplete.

`Export`/`Import` round-trip a wordbook to JSON with timestamps validated on import
so an older export stays restorable, and `DeleteWithMerge` can fold one wordbook
into another instead of dropping its entries.

## Covers

Wordbook covers avoid server-side image work entirely. The client crops and
compresses a JPEG to exactly 600×900 and uploads it as a base64 data URL, which
the server validates hard: the `data:image/jpeg;base64,` prefix is mandatory,
strict base64 decoding must round-trip, the payload must be ≤ 600 KiB decoded, the
JPEG header must report exactly 600×900 (checked before decoding pixels to bound
allocation), and the full decode must succeed. Empty color and image fall back to
the automatic palette plus a generated cover, using the fixed palette enumerated in
`covers.go`.

## HTTP Surface

`WordbookMount` and the dictionary mount sit behind a session; provider
administration (`/api/v1/admin/dictionary/*`) additionally requires the admin role,
and mutation routes are cookie-origin protected. Reader lookups use
`/api/v1/books/{id}/words` for history plus the dictionary lookup endpoint, and
`/api/v1/wordbooks/{id}/entries` for saved entries. Wordbook covers are served
inline from the stored data URL rather than a blob store, so they need no
storage-side bookkeeping (unlike annotation images — see
[Storage Layout and Content-Addressed Blobs](../architecture/storage-and-blobs.md)).

## Related Pages

The reader UI that launches lookups from a selection is documented in
[Browser Reader](../frontend/reader.md); the visibility rule applied to the book
behind a history entry is in
[Catalog, Libraries, and Visibility](./catalog-and-visibility.md); admin
configuration of provider keys is described in
[Deployment and Configuration](../operations/deployment-and-configuration.md).

## Focused Tests

`internal/dictionary/service_test.go`, `cache_test.go`, `mw_test.go`, and
`types_test.go` cover provider configuration, precedence and aggregation,
partial-failure semantics, cache TTLs and pruning, and Merriam-Webster parsing.
`internal/words/words_test.go` covers history recording, caps, and cursor paging;
`internal/wordbooks/wordbooks_test.go` (and `covers_test.go`) cover validation,
capture enrichment, export/import round-trips, merge deletion, and cover rules.
