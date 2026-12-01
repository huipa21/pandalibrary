---
type: concept
title: Metadata Providers and Covers
description: How PandaLibrary looks books up in external metadata providers — code-defined providers with hardened egress, token buckets, a cached per-book lookup, field-level provenance, and provider covers normalized into the content-addressed cover store.
tags: [metadata, providers, covers, ssrf, provenance, caching]
verified:
  - by: openwiki/0.9.0
    at: 2026-12-01T04:12:03.490Z
sources:
  - id: openwiki-source-36ff1ddf2314818eed10eb48
    resource: repo://internal/catalog/metadata.go
  - id: openwiki-source-896049da7a586f277084938a
    resource: repo://internal/db/migrations/00001_init.sql
  - id: openwiki-source-5553f3bccce96a9dd8db99ba
    resource: repo://internal/metadata/apply.go
  - id: openwiki-source-7399498c981b652672b1b92b
    resource: repo://internal/metadata/network.go
  - id: openwiki-source-64b481acc52330f89d8bdc90
    resource: repo://internal/metadata/providers.go
  - id: openwiki-source-fc7a452d7826a28052bed66f
    resource: repo://internal/metadata/service.go
generated: { by: "pi", at: "2026-12-01T04:12:03.490Z" }
---

# Metadata Providers and Covers

`internal/metadata` lets an administrator enrich a book from external providers.
It is deliberately narrow: providers are code-defined, the network is
restricted by origin allow-lists and public-IP dialing, results are cached per
(query, provider), and applying metadata records which provider supplied which
field.

## Provider Set

| Provider | Base origin |
| --- | --- |
| `openlibrary` | `https://openlibrary.org` |
| `googlebooks` | `https://www.googleapis.com` |
| `neodb` | `https://neodb.social` (or an operator-supplied instance) |
| `hardcover` | `https://api.hardcover.app` |
| `crossref` | `https://api.crossref.org` |
| `openbd` | `https://api.openbd.jp` |
| `douban` | `https://book.douban.com` |
| `goodreads` | `https://www.goodreads.com` |
| `amazon` | `https://www.amazon.com` |

Adding a provider means adding an adapter (`newAdapter` in `providers.go`), not
accepting arbitrary configuration: the origin table is the allow-list, so an
administrator cannot point a built-in provider at an arbitrary host. The single
exception is `neodb`, which accepts an operator-supplied instance base URL because
self-hosted NeoDB is a normal deployment; even then the URL must be a bare origin —
no path, query, fragment, userinfo, or unusual characters — and only that origin
may resolve to a private address.

Providers that need credentials (`googlebooks`, `neodb`, `hardcover`) take an API
token. Provider settings are stored in `metadata_providers` with `enabled`,
`priority`, optional `base_url`, and the token; settings reads never return the
token, only `has_token`, and every configuration change invalidates that
provider's cache.

## Network Policy

Every request from a provider adapter or a cover download goes through
`networkPolicy.client()`:

- **Origin allow-list.** HTTPS only, port 443 only, no userinfo, no fragment, no
  opaque URLs, no `\`, `%`, CR/LF/tab in the host. Non-cover requests must match
  the provider base origin or a declared redirect host (`m.douban.com`,
  `goodreads.com`). Cover downloads must match the provider's cover-host list
  (`covers.openlibrary.org`, `books.googleimages…`, the `imgN.doubanio.com` family,
  `m.media-amazon.com`, and similar).
- **Public-IP resolution.** `DialContext` resolves the host, rejects the request if
  any returned address is not globally routable unicast, and then dials the
  **validated IP**, not the hostname — closing the DNS-rebinding window. Private,
  loopback, link-local, CGNAT, documentation, and reserved ranges are rejected
  outright.
- **Bounded redirects.** At most five hops, and every hop is re-validated against
  the same rules. The NeoDB private-instance exception is carried in the request
  context and re-checked in the dialer, so a redirect cannot smuggle it to a
  different origin.
- **No proxy, no keep-alives**, 4 s dial/TLS, 5 s response-header, and 8 s overall
  timeout per request.

Failures are mapped to sanitized codes (`provider_error`, `timeout`, or the
adapter-supplied code such as `unsafe_url` or `cache_read_failed`) with a fixed
message, so an internal address or DNS error is never reflected to a client.

## Rate Limiting

Each provider owns a one-token-per-second bucket (`tokenBucket`). Lookups wait up to
the request budget for a token instead of failing immediately, so a burst of
lookups against Douban degrades into a few slow lookups rather than a wall of
errors. The wait honors the context deadline.

## Lookup and Cache

`Lookup(bookID)` derives the query from the catalog book: ISBN-13 first, then
ISBN-10, otherwise title + first `author`-role contributor + language. An
administrator may override this with a custom query (`LookupWith`), validated as:
each field ≤ 256 runes, no control characters, ISBN normalized (dashes/spaces
stripped, uppercased) to 10/13 digits with a possible trailing `X`, at least one of
ISBN or title present, and a provider filter whose names must be known.

The whole lookup runs under an 8-second budget, with each provider capped at 7
seconds (leaving room to persist a timeout result). Enabled providers are queried
concurrently in configured priority order. Results are cached in
`metadata_cache` keyed by `book:<id>:<sha256 of the normalized query>`; provider
filters are excluded from the key because they never change an individual
provider's answer. The cached row stores the serialized `ProviderResult`, its
HTTP-ish status, a schema version, and an expiry:

| Outcome | TTL |
| --- | --- |
| Success with candidates | 30 days |
| Not found / no candidates | 7 days |
| Transport or provider failure | 10 minutes |

Bumping `cacheSchema` invalidates older rows on read, so adding candidate fields
(genres, moods, ratings, series totals) does not require a migration.

The response is `LookupResponse{request_key, query, providers[]}`, where each
provider result is either candidates or a `LookupError`. **Partial failure is
normal**: one provider erroring does not fail the lookup, and the key is bound to
the book (`book:<id>:…`) so a key from another book's lookup is rejected later.

## Applying Metadata

`Apply` merges server-cached selections with optional manual edits:

1. Verify admin and book visibility, then validate the request key prefix, a
   non-empty field map, and at most 17 distinct merge fields.
2. For each selected field, load the cached candidate for
   `(provider, reference)` and translate it into a `catalog.BookPatch` value.
3. Record `book_field_sources` provenance `{field: {provider, reference}}`.
4. Special cases: `ratings` **replaces only the selected provider's row** in the
   provider-rating table (keeping other providers' rows, or removing this one when
   the candidate has no rating); `cover` downloads and normalizes the provider
   image instead of patching a field.
5. Hand the patch, provenance map, normalized cover, and the manual patch to
   `catalog.ApplyMetadataWithPatch`, which merges manual edits over provider
   values per field and performs the write.

Provenance is not cosmetic: `book_field_sources` is how the UI shows which fields
came from a provider rather than the file or an editor, and it is written in the
same transaction as the book update. Applying is admin-only, and `CheckVisible`
runs first so a book the admin cannot see (another user's private book) cannot be
enriched through this path.

### Cover Pipeline

`downloadCover` validates the candidate's `cover_url` against the cover-host
allow-list, rejects responses over `covers.MaxInputBytes`, reads at most that many
bytes, and runs `covers.Normalize` (24-hour-grace shared logic lives in the blob
store). The resulting full + thumbnail JPEGs are published by hash, so the same
provider cover for two books stores one blob — see
[Storage Layout and Content-Addressed Blobs](../architecture/storage-and-blobs.md).

`Cover` exposes the same download as an admin preview without applying it.

## Covers Package

`covers.Normalize` is the single image entry point for both import and metadata:

- Accepts JPEG, PNG, GIF, and WebP up to 20 MiB and 20 million pixels; rejects
  anything else (`covers.MaxInputBytes`, `MaxInputPixels`).
- Produces a full JPEG (long edge ≤ 1200 px, `MaxFullEdge`) and a 400 px thumbnail,
  both quality 85, Catmull-Rom resampled, transparency composited onto white, and
  never upscaled.
- Returns the full JPEG's SHA-256 as the storage key plus both byte slices, so the
  caller publishes bytes it can verify.

Because normalization is deterministic per input, identical provider covers dedupe
across books and libraries, and re-importing the same file does not create a second
cover blob.

## Degraded and Offline Behavior

There is no offline metadata lookup — providers are online by definition. What
matters operationally:

- **Failures are cheap.** Failed lookups are cached for 10 minutes and reported as
  per-provider errors, so the UI remains usable and a retry storm is avoided.
- **Nothing is required.** A library with no configured providers works fully;
  import supplies metadata from the file itself (see
  [Import Pipeline and Bookheap](./import-pipeline.md)).
- **Timeouts are bounded end to end.** The 8-second lookup budget bounds the total
  request, so an unreachable provider cannot hold an admin request open
  indefinitely.
- **Configuration edits take effect immediately.** Changing a provider's enabled
  flag, priority, base URL, or token clears its cache and replaces the config under
  a cancellable lock (`waitForLock`, 10 ms retries), so in-flight lookups either
  finish with the old configuration or fail fast — they never wait indefinitely for
  a lock.
- **Cover downloads cannot reach internal services.** The public-IP dial rule
  applies to cover URLs as well, which is the difference between "fetch this image"
  and an SSRF primitive.

## HTTP Surface

Provider administration lives under `/api/v1/admin/metadata/providers` (list,
create, patch, delete, test). Book-level operations live under
`/api/v1/books/{id}/metadata/{lookup,apply,cover}` and require the admin role plus
visibility, with cookie protection on mutations. All routes are documented as part
of [HTTP API and Router](../architecture/http-api.md).

## Focused Tests

`internal/metadata/service_test.go` covers query normalization, cache keys and
TTLs, provider priority, partial failure, and apply merge semantics (including
rating replacement and provenance). `network_test.go` covers origin validation,
redirect handling, private-range rejection, DNS-rebinding defense, and the
NeoDB private-instance exception. `providers_test.go` covers each adapter's parsing
from fixtures, and `cover_test.go` covers cover download validation and
normalization bounds.
