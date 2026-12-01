---
type: concept
title: Web App Shell and API Client
description: How the SvelteKit static SPA is built and bootstrapped, how routes, navigation, layout authentication, settings dialogs, the typed API client, Paraglide localisation, and the Tailwind design tokens fit together.
tags: [frontend, sveltekit, spa, i18n, api-client, tailwind]
verified:
  - by: openwiki/0.9.0
    at: 2026-12-01T04:12:03.490Z
sources:
  - id: openwiki-source-cca2e064c8f830a83bea896d
    resource: repo://web/project.inlang/settings.json
  - id: openwiki-source-25fac36cf1aacb96416c0155
    resource: repo://web/src/app.html
  - id: openwiki-source-7373db28e10ead7b14909c88
    resource: repo://web/src/lib/api/client.ts
  - id: openwiki-source-4fb459a1dfbd281e5c9ce8de
    resource: repo://web/src/lib/nav.ts
  - id: openwiki-source-2acc9310b07611e833f91405
    resource: repo://web/src/lib/settings/tabs.ts
  - id: openwiki-source-0c33432780f5b8facf108855
    resource: repo://web/src/lib/shell/AppShell.svelte
  - id: openwiki-source-9c3f0c6a3f0f4cd4ffe7fb0d
    resource: repo://web/src/lib/shell/locale-preference.ts
  - id: openwiki-source-e830f0dad0e3683383da2af6
    resource: repo://web/src/lib/shell/theme.ts
  - id: openwiki-source-2395bffcc26ac9160481184f
    resource: repo://web/src/routes/%2Blayout.svelte
  - id: openwiki-source-1eba5c0b32565281901851b2
    resource: repo://web/src/routes/%2Blayout.ts
  - id: openwiki-source-3dc542b4101fb4df5bc49e15
    resource: repo://web/src/routes/layout.css
  - id: openwiki-source-d9b28f691af698304a6f2f32
    resource: repo://web/vite.config.ts
generated: { by: "pi", at: "2026-12-01T04:12:03.490Z" }
---

# Web App Shell and API Client

The web app in `web/` is a Svelte 5 + SvelteKit application built as a static
single-page app and embedded in the Go binary. There is no Node process in
production: `adapter-static` emits `build/` with `index.html` as the fallback, the
Go router serves those files, and every unknown client route resolves to the same
shell.

## Static Build Contract

`web/src/routes/+layout.ts` disables both SSR and prerendering, so all rendering,
data fetching, and authorization happen in the browser against `/api/v1`. The
Vite config wires:

- `sveltekit({ adapter: adapter({ fallback: 'index.html' }), paths: { relative: false } })`
  for an absolute-path static build,
- `@tailwindcss/vite` for Tailwind CSS 4,
- `paraglideVitePlugin` with output directory `src/lib/paraglide` for builds and
  `src/lib/paraglide-dev` for the dev server, plus an alias mapping
  `#lib/paraglide/*` to whichever is active — separate outputs because Paraglide's
  message-module output (~3k files) otherwise rewrote the dev locale output on
  every run and stalled startup,
- a custom `ocrAssets` plugin for OCR model assets,
- a preview-server keep-alive tweak so Chromium does not reuse a just-expired
  socket during end-to-end runs, and
- the Vitest config (node environment, `requireAssertions`).

`app.html` is the only pre-hydration code path. Two inline scripts run before
Svelte boots. The first resolves the theme from `localStorage` or
`prefers-color-scheme` and sets `data-theme`, `color-scheme`, and the
`theme-color` meta so there is no flash of the wrong theme. The second installs a
one-shot recovery for transient chunk failures: an error whose target looks like
`/_app/immutable/…` triggers a single document reload, guarded by a
`sessionStorage` flag that is cleared after 15 seconds, so the app never loops.
Because the Go SPA handler injects a fresh CSP nonce into every script tag at
response time, these inline scripts remain allowed without `unsafe-inline`.

## Route Map

| Area | Routes |
| --- | --- |
| Dashboard and catalog | `/`, `/books`, `/books/[id]` with tab children `activities`, `activities/cycles`, `files`, `highlights`, `metadata`, `reading-log`, `words`; `/books/[id]/edit` |
| Browsing | `/authors`, `/authors/[id]`, `/series`, `/series/[id]`, `/tags`, `/tags/[id]`, `/search` |
| Libraries | `/libraries` (all libraries), `/libraries/[id]` (settings), `/library/[id]` (browse) |
| Collections | `/shelves`, `/shelves/[id]`, `/shelves/system/[key]` (favorites and other system shelves) |
| Reading | `/read/[bookId]/[fileId]` — the immersive reader |
| Notes | `/notes`, `/wordbooks` |
| Statistics | `/stats`, `/stats/books`, `/stats/reading`, `/stats/history` |
| Ingestion and trash | `/bookheap` (admin), `/trash` |
| Settings | `/settings` and `/settings/[tab]` with tabs `profile`, `datetime`, `appearance`, `storage`, `conflicts`, `app-passwords` |
| Administration | `/admin` plus `general`, `users`, `hidden-books`, `libraries`, `imports`, `providers`, `dictionaries`, `maintenance`, `backup` |
| Auth | `/login`, `/setup` |
| Appearance | `/appearance` |

The split between `/libraries` and `/library/[id]`, and between `/shelves` and
`/shelves/[id]`, is deliberate: the plural route is the card-overview/settings
surface, the singular route browses contents.

## Layout Bootstrapping

`+layout.svelte` owns the session lifecycle, and every child route assumes the
viewer is already resolved:

1. Apply the saved theme and document locale synchronously.
2. On mount, initialise book display sizing, load display settings, read the
   language mode, then call `checkAuth`.
3. `checkAuth` requests `/auth/me`. On success it prefetches dashboard settings
   for `/`, activates the offline library **without** re-verifying the session it
   just validated, loads per-user display overrides, applies the account locale,
   and redirects away from `/login` or `/setup`.
4. On `401` it clears any local language override, tries to align with the system
   locale, deactivates offline mode, and sends the visitor to `/login` (or probes
   `/setup` to decide whether first-run setup is required). The `/setup` probe is
   only made for unauthenticated visitors, avoiding an extra round trip on every
   page load.
5. A `pandalibrary-account-invalid` window event clears the viewer and reloads, so
   a revoked session cannot leave stale authenticated UI.
6. `afterNavigate(cancelConfirmation)` closes any pending confirmation dialog when
   the route changes.

Route awareness lives in `#lib/nav.ts` rather than being duplicated in components:
`isActive` supports `exact` and `section` matching plus extra `sections` (so
`/library/3` highlights Libraries), and `isImmersiveRoute` matches
`/read/<bookId>/<fileId>` to give the reader the full width with the sidebar as an
on-demand drawer. `AppShell.svelte` uses that flag plus a `readerChrome` store to
decide between a fixed sidebar column, an overlay drawer, and a full-bleed reader,
and holds the focus trap for the drawer.

## Navigation Model

`web/src/lib/nav.ts` is the single source of navigation truth: `homeNavigation`
(dashboard, admin bookheap, favorites, notes), `navigation` (the three statistics
views), `otherNavigation` (wordbooks, trash), and `adminNavigation` (the admin
tabs). Each item carries a label getter from Paraglide, a typed `IconName`,
optional `role`, and match semantics. `*For(role)` filters are the only place
role gating is expressed on the client — explicitly documented as cosmetic,
because the server authorizes every request independently.

## API Client

`web/src/lib/api/client.ts` is a thin, typed wrapper over `fetch`:

- `createApiClient({ basePath = '/api/v1', fetcher = fetch })` joins paths
  tolerantly (trailing/leading slashes) and exposes a single `request` method.
- Bodies may be plain JSON (serialised, `content-type: application/json`) or a
  `Blob` (sent as-is, using the blob's type when no header is set), which is how
  uploads and annotation images are posted.
- `204 No Content` resolves to `undefined`; everything else is parsed as JSON.
- Non-2xx responses throw `ApiError` carrying `status`, `statusText`, the raw
  response body, and, when the response is `application/problem+json`, a parsed
  `ProblemDetails` — matching the server's RFC 9457 errors. Malformed problem
  documents are surfaced as explicit "invalid application/problem+json response"
  errors instead of being silently coerced, and the error message prefers the
  problem `detail`, then `title`, then the HTTP status line.

The default export `api` is what nearly all components import. Tests in
`client.test.ts` pin body handling, header precedence, 204 behaviour, and problem
parsing. Pages that need richer semantics (pagination cursors, optimistic updates)
build on this client rather than calling `fetch` directly.

## Localisation

Paraglide owns translations: `project.inlang/settings.json` declares English as
the base locale with `en` and `zh`, message files at `./messages/{locale}.json`,
and the message-format plus `m`-function matcher plugins. Components import
`* as m from '#lib/paraglide/messages.js'` and call `m['key']()`; the generated
`web/src/lib/paraglide/**` tree is build output and must never be edited by hand.

Two independent language questions are kept apart in
`#lib/shell/locale-preference.ts`:

- **Mode** — `'system'` (follow the browser) or `'account'` (use the user's
  saved locale). Devices with no stored choice default to `system`, so a stale
  cookie or account cannot pin the UI to the wrong language.
- **Resolution** — `resolveLanguage(mode, accountLocale, navigatorLanguages)`
  returns the effective locale; `browserLocale` maps the browser's language list
  onto supported locales.

`app.html` contains `%paraglide.lang%` and `%paraglide.dir%` placeholders, and the
layout rewrites `document.documentElement.lang`/`dir` after navigation because the
static document cannot know the viewer's locale.

## Styling and Icons

Styling is Tailwind CSS 4 with a CSS-first token layer in
`web/src/routes/layout.css`: an `@theme` block defines shell colours
(`--color-shell-*`), header/sidebar/book spacing, and a 2:3 book aspect ratio,
while `:root` adds shared control tokens (`--control-height`, radius, padding,
font size) and shell gap variables. Light and dark themes are driven by the
`data-theme` attribute on `<html>`, set pre-hydration and by `applyTheme`, with
`meta[name=color-scheme]` and `meta[name=theme-color]` kept in sync.
`components.json` records shadcn-svelte conventions (neutral base colour,
`lucide` icon library), while the project's own components live in `#lib/**`.
Icons come from `@lucide/svelte` through a typed `IconName` union, so a misspelled
icon fails typecheck.

Two layout conventions matter for review:

- Top-level menu destinations render their `.card`/`panelClass` surface directly
  on the shell background. The page `<h1>` stays `sr-only`, and headings plus
  descriptions live inside the card. `menu-layout.e2e.ts` guards this.
- `/libraries` and `/shelves` are the designed catalog pages and are exempt from
  that framing.

## Settings Surface

`#lib/settings` holds the dialog components (`ProfileSettings`,
`DatetimeSettings`, `AppearanceSettings`, `AppPasswordsSettings`,
`ResetPasswordDialog`, plus a reusable `SearchableSelect`). `tabs.ts` defines the
canonical tab list and URL mapping (`settingsPath`, `settingsTabFromPath`,
`isSettingsTab`), so `/settings/<tab>` deep links are validated rather than
treated as arbitrary strings. The layout opens the dialog for a recognised tab
path and pushes history state, which is why an unknown tab is not a dialog.

## Focused Tests

`web/src/lib/api/client.test.ts`, `web/src/lib/nav.test.ts`,
`web/src/lib/settings/tabs.test.ts`, `web/src/lib/shell/theme.test.ts`,
`locale-preference.test.ts`, `languages.test.ts`, and `focus.test.ts` cover the
unit-level contracts. `menu-layout.e2e.ts` and `shell.e2e.ts` cover the rendered
shell, and every page route has a colocated `*.e2e.ts` where behaviour is
non-trivial. Command set and Playwright project structure are documented in
[Testing and Development Tooling](../development/testing-and-tooling.md).
