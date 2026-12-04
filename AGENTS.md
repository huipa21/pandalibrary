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

### Color Consistency (Statistics Charts)
- **Single-metric fills:** Weekday/hour bars, heatmap cells, progress fills, and single-series lines/points use the `--chart-*` tokens defined in `web/src/routes/layout.css` only (`--chart-accent`, `--chart-level-1..4`).
- **Categorical series:** Per-book/shelf/format segments (pie/treemap by value, per-book timeline, completion race) use the green depth ramp from `web/src/lib/stats/chart-colors.ts` only: `rampColor` built on `--chart-accent` and `--shell-surface`, assigned by value rank, activity rank, or series order. Deterministic for a fixed dataset and series order; not a per-book identity guarantee. Text on series fills uses a translucent `--shell-surface` scrim with `--shell-text`.
- **Chart chrome:** Axis text, gridlines, tooltips, borders, and focus rings use `--shell-*` tokens or theme-remapped Tailwind slate utilities.
- **Forbidden:** Raw hex, `rgb()`, `hsl()`, and named-color literals in statistics chart data fills and chrome. `currentColor` and `transparent` are permitted.
- **Exceptions:** Out of scope are the `layout.css` token definitions themselves, generated book-cover artwork (`cover.ts`, `BookCover.svelte`, and generated-cover overrides in `RecentActivity.svelte`), `web/src/lib/reader/**`, and semantic status colors (for example error borders).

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
- **Go build prerequisite:** `web/embed.go` embeds `all:build`, so `go build ./...` needs a populated `web/build/`. A committed `web/build/.gitkeep` keeps an empty tree buildable; run the frontend build first whenever you need the real UI assets in the binary.

## Workspace Hygiene (Mandatory Cleanup)
- **Delete transient artifacts before reporting done.** Remove anything the work created that is not part of the change: `tmux-*.log`, `web/test-results/`, `web/playwright-report/`, ad-hoc reproduction scripts/fixtures, temporary binaries, and copied logs. Ignore rules are a safety net, never a substitute for cleanup.
- **Never leave runtime or debug logs in the repo.** `tmux -v` writes `tmux-client-<pid>.log` / `tmux-server-<pid>.log` into its starting CWD, so launching it from the repo root litters the tree; delete those files and avoid `-v` there. A verbose server log can capture keystrokes, so treat one left behind as a leak.
- **Verify at the end:** `git status --short` shows only intended edits. Every untracked file must be either committed by design or deleted, and no build/test output directory may remain inside the tree.

## Complexity-Tiered Subagent Orchestration (`pi-subagents`)
Delegation to subagents is explicitly authorized for multi-part requests and for any request classified **Medium** or **Complex**. Before implementing a request that is not a trivial single-file edit, classify it into a complexity tier; for Medium and Complex, state the tier and a one-line reason before any code changes. If evidence (e.g., a `scout` report) reveals higher complexity than initially estimated, raise the tier, restate the classification, and follow the stricter pipeline before editing.

1. **Tiers:**
   - **Simple:** One small, localized edit with clear requirements and no architectural ambiguity — execute directly in the main session without spawning subagents.
   - **Medium:** A feature or fix touching 2–4 related files in one stack, a refactor of existing logic, or a bug whose root cause is unknown.
   - **Complex:** Cross-cutting work — both Go `internal/` and `web/src/` (or 5+ files), schema/API migrations, concurrent or stateful systems, or several independent sub-modules. The parent session acts strictly as orchestrator and never edits files directly.
2. **Activate Subagents:** For Medium and Complex requests, if `subagent` is not yet active in this session, call `subagents_enable({})` immediately.
3. **Parse & Task List:** For Medium and Complex requests, read the entire user message carefully, extract every distinct requirement (even if written as a single unformatted paragraph), and output a brief numbered task list (`T1`, `T2`, `T3`...) showing:
   - **Goal:** One-line summary of the change or question.
   - **Scope:** Target files/directories (`internal/...`, `web/src/...`, or `read-only`).
   - **Dependencies:** Which earlier task IDs (if any) must finish first.
4. **Tier Pipelines:**
   - **Medium:** `scout` (map affected modules, callers, types, tests) → concise plan in the main session → `oracle` when two or more reasonable approaches exist (read-only challenge of assumptions and edge cases) → `worker` (sequential; parallel only with disjoint file paths) → verification gate. A `reviewer` pass on the final diff is optional.
   - **Complex:** Parallel `scout`s (2–4, split by domain: schema/data, backend/API, frontend/UI, tests) → parent partitions work into **disjoint file sets** — zero overlap; same-file or dependent tasks (including new Go API endpoints feeding TypeScript types) run sequentially after their dependency completes → `oracle` gate: validate architecture, interface contracts, and the task split before spawning workers → parallel `worker`s, one per file set (up to 6–8 concurrent subagents) → verification gate → mandatory `reviewer` on the combined diff for cross-module integration bugs and missed edge cases.
5. **Single Verification Gate:** After all workers finish, run the relevant commands from **Build, Typecheck & Test Commands** once in the parent session.
6. **Delegation Rules:** Every subagent starts with zero conversation history — pass exact file paths, interface specs, constraints, and expected validation in each brief, and instruct scouts and workers to follow the **Code Exploration & Editing (Token Efficiency)** rules. Workers run targeted tests only, never full suites. Never dispatch Complex work directly to a worker without scouts and the oracle gate; never assign overlapping files to parallel workers; never let a `worker` act as its own reviewer; never fan out parallel agents for Simple requests.

## Security
- Never echo one-time `/setup` tokens, session secrets, or unredacted server startup logs in responses.

<!-- OPENWIKI:START -->

## OpenWiki

This repository has a generated `openwiki/` evidence index. It is optional just-in-time context, not required startup reading.

- Do not enumerate, preload, or search wikis at task start. Use retrieval when the user asks for it, when unfamiliar architecture or dependency behavior materially affects the task, or when source inspection leaves an important uncertainty. Stop once the question is grounded.
- When those conditions apply and OpenWiki retrieval tools are available, use `openwiki_search` for just-in-time context and `openwiki_read` for the relevant complete sections. If search returns `workspace_required`, ask which listed workspace to use and retry with its ID.
- Use `openwiki_list_workspaces` or `openwiki_list_wikis` when workspace membership itself needs to be discovered.
- If the retrieval tools are unavailable, read `openwiki/quickstart.md` and follow its links to the relevant pages.
- Treat source code and tests as authoritative. A brief's unknowns and review items are verification gaps, not automatic requirements.
- Prefer the narrowest quiet validation that proves the changed behavior. Preserve complete failure output.

Use the repository's documented maintenance process to refresh generated pages after source changes. Check its configuration and completed runs before relying on automatic updates. Do not hand-edit generated OpenWiki pages unless explicitly asked; prefer updating source code/docs and letting OpenWiki regenerate.

<!-- OPENWIKI:END -->
