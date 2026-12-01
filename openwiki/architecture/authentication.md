---
type: concept
title: Authentication and Access Control
description: How PandaLibrary establishes identity end to end — argon2id password credentials, database-backed browser sessions, first-run setup, rate limiting, device app passwords for OPDS and KOReader, and administrator guard rails.
tags: [authentication, security, sessions, authorization, admin]
verified:
  - by: openwiki/0.9.0
    at: 2026-12-01T04:12:03.490Z
sources:
  - id: openwiki-source-a009d602e55f848ea26930dd
    resource: repo://internal/app/app.go
  - id: openwiki-source-72be28e6fecf6acde56c7d02
    resource: repo://internal/auth/admin_users_pagination.go
  - id: openwiki-source-7fa8ace5d47e3a080465a0f7
    resource: repo://internal/auth/admin_users.go
  - id: openwiki-source-8c02b0386c3743d394800c4d
    resource: repo://internal/auth/password.go
  - id: openwiki-source-d02b15a9450827013935a15c
    resource: repo://internal/auth/rate_limit.go
  - id: openwiki-source-ace468ec27b4d43127dc35d8
    resource: repo://internal/auth/service.go
  - id: openwiki-source-896049da7a586f277084938a
    resource: repo://internal/db/migrations/00001_init.sql
  - id: openwiki-source-df6d65fc42e227f2e3a4e481
    resource: repo://internal/httpapi/auth.go
  - id: openwiki-source-34d124406ab985a9b33c4395
    resource: repo://internal/httpapi/kosync.go
  - id: openwiki-source-178067eacbf5259267c8bd2e
    resource: repo://internal/httpapi/middleware.go
  - id: openwiki-source-355f62a7eec9d5004dab2e43
    resource: repo://internal/opds/handler.go
generated: { by: "pi", at: "2026-12-01T04:12:03.490Z" }
---

# Authentication and Access Control

`internal/auth` owns every credential decision; `internal/httpapi` only translates
cookies, headers, and HTTP status codes into calls on that service. Three
credential kinds exist, all backed by the same `users` table: browser sessions
(cookie), OPDS app passwords (HTTP Basic), and KOReader app passwords (protocol
headers).

## Identity Model

`users` stores username (case-insensitive unique, 1–64 bytes), display name,
email, an argon2id PHC hash, `role` (`admin` or `user`), `locale` (`en` or `zh`),
and a `disabled` flag. Usernames are compared with `COLLATE NOCASE`, so login and
admin lookups are case-insensitive. Startup migrations create the schema; the
service never creates users implicitly beyond first-run setup and the
`pandalibrary user` CLI command.

## Password Credentials

Hashing is argon2id with fixed cost parameters (`m=64 MiB, t=3, p=4`), a 16-byte
random salt, and a 32-byte key, encoded as a PHC string. A two-slot semaphore
serializes hashing work so that a burst of logins cannot exhaust memory; callers
block on the context instead of failing. Passwords must be 8–32 characters
(counted in runes, not bytes) and valid UTF-8; logins additionally reject inputs
over 1024 bytes before any hashing work.

Cost parameters are embedded in the stored hash. `needsRehash` compares a stored
hash against the current parameters, and a successful login transparently rewrites
the hash inside the same transaction that creates the session. Because the
verifier accepts a bounded parameter range, database restores from older builds
still authenticate.

Login deliberately hashes a dummy password when the username does not exist (or
is malformed) so that failures cost comparable time. The transaction then re-reads
the user row and rejects the login if the account was disabled or its password
hash changed while hashing was in flight.

## Browser Sessions

Sessions are opaque 32-byte random tokens, base64url-encoded. Only
`sha256(token)` is persisted in `sessions`, so a database leak does not yield
session cookies, and `Authenticate` first rejects any token that does not decode
to exactly 32 bytes before touching the database.

Sessions live 30 days. `Authenticate` slides `expires_at` forward only when the
session has not been touched for an hour, and the `UPDATE ... WHERE last_seen_at <= ?`
guard keeps concurrent requests from stamping the row repeatedly. Expired
sessions are deleted lazily on the next lookup; disabled users are rejected
without extending the session.

The HTTP layer sets the cookie `pl_session` with `HttpOnly`, `Path=/`,
`SameSite=Lax`, and `Secure` enabled whenever the configured base URL is HTTPS.
`SessionMiddleware` requires the cookie on protected route groups, resolves it to
a user, and installs that viewer in the request context; `RequireRole("admin")`
adds role gating for administrative groups. Viewer identity is read from the
context, not from request parameters.

## First-Run Setup

When the `users` table is empty at service construction, a 32-byte random setup
token is generated in memory and logged once at WARN level by the application
(`setup_token`). The token is never persisted, so restarting the server before
setup completes issues a new one.

`CreateInitialAdmin` compares the supplied token in constant time and forces the
created account to role `admin`. Inside a single write transaction it re-counts
users and returns `ErrSetupComplete` if anyone else won the race, guaranteeing
exactly one initial administrator. On success the in-memory token is cleared, and
subsequent `GET /api/v1/setup` reports that setup is no longer required. As a
second guard, generic user creation refuses to create a non-admin as the first
account.

## Rate Limiting

`auth.RateLimiter` is a bounded in-memory counter keyed by resolved client IP:
at most 5 attempts per 10-minute window, with expired entries swept at most once
per minute and a hard cap of 4096 tracked keys. Separate limiter instances protect
login, first-run setup, and KOReader header authentication, so one busy surface
cannot lock another out. The limits are per process; PandaLibrary is a
single-process server.

Client IP resolution happens in `realIPMiddleware`. Forwarded headers are honored
only when the immediate peer matches a configured trusted proxy CIDR; the chain is
walked from the right while peers remain trusted, and all forwarding headers are
deleted before handlers run so downstream code cannot be spoofed.

## App Passwords for Devices

OPDS and KOReader cannot carry the session cookie, so each user can mint labeled
app passwords with `kind` `opds` or `kosync`, bounded to a 1–64 byte label. The
secret is 16 characters from a 32-symbol alphabet (avoiding ambiguous glyphs,
≈80 bits) and is returned exactly once in the creation response.

Storage is a deliberate asymmetry. Because the server generates the secret,
a fast hash is sufficient: OPDS stores `sha256(secret)`; KOReader stores
`sha256(lower(hex(md5(secret))))` because KOReader transmits the MD5 of the
password. Verification ignores dashes in the OPDS secret, requires a real MD5
hex digest for KOReader, tolerates case differences in the username, rejects
disabled accounts, and stamps `last_used_at`. Revocation deletes the row, and
`ListAppPasswords` returns only metadata plus last use, never a hash or secret.

## Administrator Controls

Administrators manage accounts through `/api/v1/admin/users`, whose listing uses
signed-off JSON base64 cursors bounded to the active search query and category
(`all`, `username`, `display_name`, `role`, `locale`), a default page size of 50,
and an allowed range of 1–100. A cursor whose embedded search or category no
longer matches the request is rejected rather than silently reinterpreted.

Guard rails prevent lockout: an administrator cannot delete, disable, or demote
themselves, and cannot disable or delete the last enabled administrator. Role
changes to or from `admin` revoke that user's browser sessions so privilege
changes take effect immediately. An administrative password reset (including the
`pandalibrary user reset-password` CLI path) also revokes every browser session and
app password for that account, so all devices must re-authenticate. Self-service
`ChangePassword` is the deliberate exception: it requires the current password but
revokes nothing, leaving existing credentials intact.

## Request Integration

Unsafe requests on cookie-authenticated groups pass through
`CookieProtection`, built on Go's `http.NewCrossOriginProtection` with trusted
origins derived from the base URL plus any configured extra origins. Requests
from unlisted origins are denied with `403`, which removes cross-site request
forgery risk without per-form tokens. Group composition per mount is documented
in [HTTP API and Router](./http-api.md); viewer-scoped data rules are documented
in [Catalog, Libraries, and Visibility](../systems/catalog-and-visibility.md).

Authentication failures map to `401` (missing or invalid session, bad device
credentials), `403` (authenticated but not permitted), `409` (setup already
complete, username taken), and `400` for validation errors. Unexpected errors are
logged with the request ID and a generic problem response, so no credential
material reaches the client or the log beyond the one-time setup token warning.

## Focused Tests

`internal/auth/auth_test.go` and `internal/auth/admin_users_test.go` cover password
bounds, rehash-on-login, session expiry and sliding, setup-token races,
revocation, last-admin protection, and app-password hashing for both kinds.
`internal/httpapi/auth_test.go` checks cookie flags, rate-limit responses, and
problem payloads; `internal/httpapi/admin_users_test.go` covers search pagination
and the credential-revocation endpoints.
