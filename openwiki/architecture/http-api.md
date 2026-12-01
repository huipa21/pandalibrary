---
type: concept
title: HTTP API and Router
description: How PandaLibrary composes its chi router, orders global middleware, mounts domain APIs with session or device authentication, returns RFC 9457 problems, and serves the embedded SPA with a per-request CSP nonce.
tags: [http, api, routing, middleware, spa]
verified:
  - by: openwiki/0.9.0
    at: 2026-12-01T04:12:03.490Z
sources:
  - id: openwiki-source-a009d602e55f848ea26930dd
    resource: repo://internal/app/app.go
  - id: openwiki-source-85067a71ddb42ce49a088b95
    resource: repo://internal/httpapi/backups.go
  - id: openwiki-source-143cde67192990128d154ec0
    resource: repo://internal/httpapi/catalog.go
  - id: openwiki-source-e1c1ca2369f420bd106d9116
    resource: repo://internal/httpapi/dev_frontend.go
  - id: openwiki-source-07c9bcacc9489e2362ea5667
    resource: repo://internal/httpapi/display.go
  - id: openwiki-source-34d124406ab985a9b33c4395
    resource: repo://internal/httpapi/kosync.go
  - id: openwiki-source-178067eacbf5259267c8bd2e
    resource: repo://internal/httpapi/middleware.go
  - id: openwiki-source-140fe49bba67f034a8d709a4
    resource: repo://internal/httpapi/problem.go
  - id: openwiki-source-f0d5fbdb35e4602ac2842bf9
    resource: repo://internal/httpapi/routes.go
  - id: openwiki-source-62ca887ce72d6de669ef3840
    resource: repo://internal/httpapi/spa.go
generated: { by: "pi", at: "2026-12-01T04:12:03.490Z" }
---

# HTTP API and Router

`internal/httpapi.NewRouter` builds one chi router. It owns the global middleware
chain, the `/healthz` endpoint, the mount registry supplied by the application,
404/405 fallbacks, and the embedded SPA handler. Domain packages never import chi
directly except through the `Mount` type: a mount receives the router and the
cookie-protection middleware and registers its own groups.

## Router Composition

```go
type Mount func(router chi.Router, cookieProtection Middleware)
```

`RouterOptions` carries the shared infrastructure every mount needs: the reader
database, a readiness function, the embedded asset filesystem, the logger,
trusted proxy prefixes, body-size limit, base URL, trusted origins, and the dev
frontend port. Construction validates that a database, readiness check, assets,
logger, and positive body limit exist, then:

1. Builds the SPA handler from `index.html` and rewrites it into segments for
   nonce injection.
2. Builds `CookieProtection` from the base URL plus extra trusted origins.
3. Registers global middleware in order.
4. Registers `/healthz`.
5. Invokes each mount, rejecting nil mounts.
6. Walks the router to collect the set of allowed methods for `405` responses.
7. Installs the not-found handler (dev redirect or SPA) and the
   method-not-allowed handler.

Because mounts register into the same router, a duplicate path fails at startup
rather than silently shadowing another domain.

## Global Middleware Order

| Order | Middleware | Effect |
| --- | --- | --- |
| 1 | `requestIDMiddleware` | Generates a 16-byte hex `X-Request-ID`, stores it in context, fails the request if entropy is unavailable. |
| 2 | `loggingMiddleware` | Logs method, path, resolved client IP, status, byte count, and duration with the request ID. |
| 3 | `recoveryMiddleware` | Recovers panics, logs type plus stack, and returns a generic 500 unless the handler already wrote a status. |
| 4 | `realIPMiddleware` | Resolves client IP and scheme through trusted proxies, then strips all forwarding headers. |
| 5 | `securityHeadersMiddleware` | Sets CSP, `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer`. |
| 6 | `bodyLimitMiddleware` | Rejects declared bodies over the limit with 413 and wraps the body in `http.MaxBytesReader`. |

The base CSP allows only same-origin scripts ('self' plus `wasm-unsafe-eval`,
needed by the PDF/OCR workers), inline styles, blob/data images and fonts, blob
media and frames, and blocks objects, framing, and base-URI rewriting.

## Route Surface by Domain

Cookie-authenticated JSON APIs live under `/api/v1`. Device protocols have their
own prefixes and their own authentication.

| Domain | Prefix | Access |
| --- | --- | --- |
| Auth, profile, app passwords | `/api/v1/setup`, `/api/v1/auth/*`, `/api/v1/me/*` | Public setup/login; session for the rest |
| Catalog, libraries, entities, files, covers | `/api/v1/books`, `/api/v1/libraries`, `/api/v1/{authors,series,tags}` | Session; `/api/v1/admin/*` additionally admin |
| Shelves and collections | `/api/v1/shelves`, `/api/v1/shelves/system/{key}` | Session, owner/admin rules in the service |
| Dashboard and reviews | `/api/v1/dashboard/*`, `/api/v1/books/{id}/reviews` | Session |
| Search | `/api/v1/search` | Session |
| Reading state, sync, annotations search | `/api/v1/me/books/*`, `/api/v1/me/bookmarks`, `/api/v1/me/settings`, `/api/v1/sync/{push,pull}`, `/api/v1/reading/progress`, `/api/v1/me/notes/export`, `/api/v1/me/annotation-assets` | Session |
| Uploads and imports | `/api/v1/uploads`, `/api/v1/imports`, `/api/v1/books/{id}/files` | Session |
| Bookheap staging | `/api/v1/admin/bookheap/*` | Admin |
| Metadata providers and application | `/api/v1/admin/metadata/*`, `/api/v1/books/{id}/metadata/*` | Admin for provider config, session for candidates/apply |
| Dictionary and wordbooks | `/api/v1/dictionary/*`, `/api/v1/wordbooks*`, `/api/v1/books/{id}/words` | Session; provider administration under `/api/v1/admin/dictionary/*` |
| Stats and display | `/api/v1/stats*`, `/api/v1/display`, `/api/v1/admin/display` | Session for stats; display defaults are public to read, admin to write |
| Trash | `/api/v1/trash*` | Session, admin-aware disposal rules |
| Backup and maintenance | `/api/v1/admin/backups*`, `/api/v1/admin/maintenance*` | Admin |
| Local-book lookup | `/api/v1/books/by-hash/{sha256}`, `/api/v1/books/match`, plus `/api` aliases | Session |
| Version | `/api/v1/version` | Public |
| OPDS 1.2 | `/opds` | HTTP Basic app password |
| KOReader sync | `/kosync` | `X-Auth-User` / `X-Auth-Key` app password |
| Health | `/healthz` | Public |

Authentication details for each credential kind are in
[Authentication and Access Control](./authentication.md). Handler-level
permissions (owner checks, visibility, library access) belong to the domain
services documented in [Catalog, Libraries, and Visibility](../systems/catalog-and-visibility.md).

## Mount-Level Access Composition

Most mounts follow one pattern: `router.Group` with `SessionMiddleware`, then an
inner `admin` group adding `RequireRole("admin")`. Unsafe methods (POST, PUT,
PATCH, DELETE) opt into `cookieProtection` individually via
`secured.With(cookieProtection)`, so GET/HEAD downloads and cover streams stay
free of origin checks while mutations are cross-origin protected.

Two mounts deliberately diverge. `KOSyncMount` ignores cookie protection and
authenticates request headers, because KOReader is not a browser and has no
origin. `BackupMount` exists outside the snapshot-gated wrapper in
`internal/app` so backup creation can acquire the exclusive gate without
deadlocking against its own requests.

## Response Conventions

Success payloads are JSON with `Cache-Control: no-store` on sensitive endpoints.
Errors are RFC 9457 `application/problem+json` documents with `type:
"about:blank"`, the HTTP status text as `title`, the numeric `status`, and an
optional human-readable `detail`. `WriteProblemWith` adds extension members for
clients that need structured context, and always overwrites the standard
members so a handler cannot forge them.

Internally, handlers translate sentinel errors (`ErrNotFound`,
`ErrInvalidCredentials`, `ErrAdminRequired`, `ErrPending`, `ErrPassphrase`, …)
into status codes; anything unrecognized is logged with the request ID and
returned as a generic 500 with no internal detail. Authentication error mapping
is centralized in `writeAuthError`.

## SPA Fallback and CSP Nonces

The SvelteKit build is embedded and served by `spaHandler`, which is installed as
the router's not-found handler. Its rules:

- Paths under `/api`, `/opds`, or `/kosync` are reserved: unknown paths there
  get a problem `404` instead of HTML.
- Only GET and HEAD are allowed; other methods return `405` with
  `Allow: GET, HEAD`.
- Existing files are served with `http.ServeContent`; `_app/immutable/*` gets a
  one-year immutable cache header.
- Anything else, including unknown extensionless route paths, serves
  `index.html` with `Cache-Control: no-store` and a freshly generated base64
  nonce spliced into every `<script>` tag. The document's CSP then adds
  `'nonce-…'` to `script-src`.

To keep that splice safe, `newSPAHandler` tokenizes `index.html` at startup and
refuses to start if a script tag already carries a nonce attribute or a tag is
malformed. Directory-like paths resolve to the SPA index except under `_app`,
which stays a hard 404 so missing bundles are visible rather than masked by HTML.

`MethodNotAllowed` recomputes the allowed methods for the requested path with
`router.Match`, sets the `Allow` header, and returns a problem response. With the
dev frontend enabled, browser `GET`/`HEAD` navigations (`Accept: text/html`) that
are not reserved paths are redirected with `307` to the Vite port on the same
host, preserving path and query; non-HTML requests still reach the embedded
application.

## Health and Readiness

`/healthz` returns 503 while the application reports not-ready (during startup
and shutdown) and pings the reader database with a 2-second timeout before
returning `200 ok`. The container healthcheck invokes `pandalibrary healthcheck`,
which calls the same endpoint over HTTP. Startup and shutdown ordering that
drives readiness is described in [System Overview](./overview.md).

## Focused Tests

`internal/httpapi/routes_test.go` pins the middleware chain, health and
readiness behavior, 404/405 handling, and security headers. `spa` behavior
(including nonce injection and reserved prefixes) is covered alongside the
handler tests, and each domain has its own `*_test.go` file exercising status
codes and problem payloads.
