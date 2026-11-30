# Agent Instructions — PandaLibrary

## Stack & Structure
- **Backend:** Go 1.27 (`chi/v5`, `modernc.org/sqlite`, `goose/v3`, `fsnotify`, `pdfcpu`).
- **Frontend (`web/`):** Svelte 5 + SvelteKit 3 (`adapter-static`) + TypeScript + Tailwind CSS 4 + Paraglide JS i18n, managed with `pnpm`.
- **Container:** Built via `scripts/build-container.mjs` (`scratch` runtime, UID/GID 65532).

## Code Exploration & Editing (Token Efficiency)
- **AST symbols first:** Call `list_symbols`, `find_definition`, `find_callers`, `find_callees`, and `get_symbol_body` (`pi-tree-sitter`) before reading entire `.go` or `.ts` files.
- **Svelte files (`.svelte`):** Use `rg` and targeted line ranges with `read`.
- **Ignore generated files:** Never read or edit `web/src/lib/paraglide/**` directly—those files are generated from `web/project.inlang`.
- **Syntax validation:** Rely on `pi-tree-sitter` pre-write validation for Go/TS edits and fix reported errors in the same turn.

## UI Conventions
- **Label casing:** User-visible page/dialog titles, section headings, menu items, tabs, field labels, table headers, legends, and option labels use Title Case: capitalize every word except articles, coordinating conjunctions, and short prepositions (unless first or last). Keep prose, hints, errors, placeholders, status/instruction text, and dynamic values in sentence case. Never alter Paraglide placeholders such as `{name}` when editing messages.
- **Page framing:** Top-level menu destinations render `.card` / `panelClass` surfaces directly on the shell background. Keep the page `<h1>` accessible but `sr-only`; do not add a visible page-title or description block above the first card. Put section headings and descriptions inside the card. Exceptions are the explicitly designed catalog pages (`/libraries`, `/shelves`) and auth pages.
- **Regression contract:** Extend `web/src/routes/menu-layout.e2e.ts` when adding a menu destination so repeated visible introductions cannot return.

## Frontend & Web Standards
- **Modern Web Guidance:** For HTML/CSS or client-side JS changes that affect behavior, layout, accessibility, or browser APIs, locate the relevant component first (`list_symbols` / targeted read), then consult the `modern-web-guidance` skill (`search` → `retrieve`) before implementing custom JavaScript. Skip pure copy/rename-only edits. Adapt vanilla guidance to Svelte 5/SvelteKit SSR, Tailwind, and Paraglide; do not replace existing project conventions.
- **Broad audits only:** For a broad, open-ended frontend modernization or legacy scan, run `pnpx modern-web-guidance@latest legacy-scan web --json`, verify each finding against its `keepWhen`/`dropWhen` rubric, then edit. `legacy-scan` covers only a subset (~20%); do not use it for feature-specific work.

## Web Research & Live Documentation

- **Fast-Moving APIs:** Before implementing code against a fast-moving library, third-party API, or post-2025 framework release—especially when this repo has no established usage pattern—use `web_search` to verify current syntax and deprecations. Check the version pinned in `go.mod` or `web/package.json` first; do not upgrade dependencies just because search results mention a newer version.
- **Pasted URLs:** When I paste an external HTTP(S) URL, call `fetch_content` before answering or editing. Use `read` for local files and project docs. Do not fetch `localhost`, private hosts, or URLs containing credentials unless explicitly asked. If I reference external docs without a URL, use `web_search` to find the current official page. If a fetch fails (auth, paywall, SSRF, JS-only), say so and ask for the relevant excerpt instead of guessing.
- **Unclear Failures:** If a build, dependency, or runtime error is not explained by local code, lockfiles, logs, or a minimal reproduction, run `web_search` against current official docs or GitHub issues before guessing. Cite the sources used.
- **Precedence:** This supplements the existing `modern-web-guidance` requirement for HTML/CSS/client-side JS and the AST-first/local-docs workflow; it does not replace them.

## Build, Typecheck & Test Commands
- **Go tests:** Run targeted package tests first (`go test ./internal/...`). For full suites, run `go test ./... | tail -50` so `pi-tool-guard` archives the complete output while keeping context compact.
- **Frontend typecheck (`web/`):** Run `pnpm --dir web check` (compiles Paraglide messages, runs `svelte-kit sync`, and executes `svelte-check`). Never use `pnpm --dir web check:watch`.
- **Frontend unit tests (`web/`):** Run `pnpm --dir web test` (`vitest run`). Only run `pnpm --dir web test:e2e` (Playwright) when explicitly requested.
- **Frontend build (`web/`):** Run `pnpm --dir web build`.

## Paragraph Decomposition & Wave Orchestration (`pi-subagents`)
Delegation to subagents is explicitly authorized for multi-part requests. When the user sends a dense paragraph or multiple requests in one prompt, execute this workflow before editing code:

1. **Activate Subagents:** If `subagent` is not yet active in this session, call `subagents_enable({})` immediately.
2. **Parse & Summarize Tasks:** Read the entire user message carefully, extract every distinct requirement (even if written as a single unformatted paragraph), and output a brief numbered task list (`T1`, `T2`, `T3`...) showing:
   - **Goal:** One-line summary of the change or question.
   - **Scope:** Target files/directories (`internal/...`, `web/src/...`, or `read-only`).
   - **Dependencies:** Which earlier task IDs (if any) must finish first.
3. **Classify & Partition Waves:**
   - **Wave 1 (Parallel Fan-Out):** Group all read-only discovery tasks (`scout`) and all independent write tasks (`worker`) with disjoint file paths. Dispatch them simultaneously in parallel (up to 6–8 concurrent subagents) with self-contained prompts, exact file boundaries, and instructions not to run full test suites inside workers.
   - **Wave 2 (Dependent / Same-File Tasks):** Queue tasks that edit the same file as a Wave 1 task or depend on a new Wave 1 Go API endpoint/TypeScript type to run sequentially after their dependency completes.
   - **Single-Task Fallback:** If the prompt contains only one small, localized edit, execute it directly without spawning subagents.
4. **Single Verification Gate:** After all waves finish, run the relevant commands from **Build, Typecheck & Test Commands** once in the parent session (`go test ./... | tail -50`, `pnpm --dir web check`, `pnpm --dir web test`, and `pnpm --dir web build` when needed).
5. **Optional Audit:** For complex cross-stack changes, run a `reviewer` subagent on the final diff before summarizing.

## Security
- Never echo one-time `/setup` tokens, session secrets, or unredacted server startup logs in responses.

