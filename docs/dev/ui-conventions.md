# PandaLibrary UI Conventions — Web App Rules

Applies to: web/src/**
Canonical examples: see each section

## Close Buttons

Every modal `<dialog>` (native or `web/src/lib/bookheap/HeapDialog.svelte`) has exactly one visible close control:
an X icon at the top-right of its header. There is no text "Close"/"Cancel" dismiss button in a dialog header; a
footer may keep a text Cancel/Close button, and it must call the same close path as the X.

Use the shared `web/src/lib/shell/DialogCloseButton.svelte`. Props: `label` (Paraglide message), `onclick`,
`disabled`, `title`, `class`, `testid` (defaults to `dialog-close`), `buttonElement` bindable. It renders a
`size-8`/`rounded-md` button with `Icon name="x"` at `size-5`.

`HeapDialog` renders the X itself (`closeable` default true, `closeLabel`, `closeTestId`); consumers must not
hand-roll their own header close button.

The X must go through the dialog's guarded close path (busy/saving/unsaved-work guard), never a bare `onclose` when
a guard exists.

Forbidden:

- The literal characters `×` `✕` `✖` `✗` inside a button (chip removals included — use `Icon name="x"`).
- A bare inline `<svg>` X where `Icon name="x"` exists.
- More than one close control in a dialog header.

Exempt:

- Themed-surface X controls, which keep their existing styling and must not be forced onto slate Tailwind
  classes: `web/src/lib/reader/pdf/sidebar/annotations/AnnotationDialog.svelte`,
  `web/src/lib/dictionary/LookupPanel.svelte`, `web/src/lib/reader/views/ReflowReaderView.svelte`,
  `web/src/lib/reader/StickyNote.svelte`, `web/src/lib/reader/frame/ReaderCloseButton.svelte`.
- Popovers and menus that dismiss on outside-click/Escape without a visible X (shelf popover, format menu, wordbook
  menu, mark toolbar, text box editor, insert layer).
- Panel-level (non-dialog) dismiss buttons, which stay text buttons because they dismiss an inline panel rather than
  a dialog: "Close access" in `web/src/routes/admin/libraries/+page.svelte` and "Choose another user" in
  `web/src/routes/admin/hidden-books/+page.svelte`.

Reference implementation: `web/src/lib/bookheap/UploadDialog.svelte` (header X + confirm-on-busy close guard). Its
header X is a bare inline `<svg>` and is an explicit exemption from the forbidden bare-`<svg>` rule above, because the
X runs its own in-progress-confirm close flow; the rule still applies everywhere else.

## Label Casing

- **Label casing:** User-visible page/dialog titles, section headings, menu items, tabs, field labels, table headers, legends, and option labels use Title Case: capitalize every word except articles, coordinating conjunctions, and short prepositions (unless first or last). Keep prose, hints, errors, placeholders, status/instruction text, and dynamic values in sentence case. Never alter Paraglide placeholders such as `{name}` when editing messages.

## Page Framing

- **Page framing:** Every top-level menu destination renders one or more `.card` (or `panelClass`) surfaces directly on the shell background: the first content block is a card, never a bare heading or a bare toolbar on the shell grey. Keep the page `<h1>` accessible but `sr-only`; when a destination needs a visible title, render it as an in-card `<h2>` inside the first card's header row. Do not add a visible page-title or description block above the first card. Put section headings, descriptions and toolbars inside the card; a toolbar row is separated with `border-b border-slate-200 pb-4`. The only remaining exception is auth pages (`/login`, `/setup`).
- **Card contents:** the card is the surface, so content inside it must not paint its own `bg-white` background. Use `bg-transparent` for rows that only need dividers, `bg-slate-50` for recessed or inset blocks and nested tiles, and `hover:bg-slate-50` for row hovers. A `.card` inside a `.card` is a bug.

## Regression Contract

- **Regression contract:** Extend `web/src/routes/menu-layout.e2e.ts` when adding a menu destination so repeated visible introductions cannot return. That test asserts the `sr-only` page `<h1>` for every destination and, for destinations listed in its `cardified` array, that `main` opens with a `.card` surface; add a route to that array in the same change that cardifies it.

## Color Consistency (Statistics Charts)

- **Single-metric fills:** Weekday/hour bars, heatmap cells, progress fills, and single-series lines/points use the `--chart-*` tokens defined in `web/src/routes/layout.css` only (`--chart-accent`, `--chart-level-1..4`).
- **Categorical series:** Per-book/shelf/format segments (pie/treemap by value, per-book timeline, completion race) use the green depth ramp from `web/src/lib/stats/chart-colors.ts` only: `rampColor` built on `--chart-accent` and `--shell-surface`, assigned by value rank, activity rank, or series order. Deterministic for a fixed dataset and series order; not a per-book identity guarantee. Text on series fills uses a translucent `--shell-surface` scrim with `--shell-text`.
- **Chart chrome:** Axis text, gridlines, tooltips, borders, and focus rings use `--shell-*` tokens or theme-remapped Tailwind slate utilities.
- **Forbidden:** Raw hex, `rgb()`, `hsl()`, and named-color literals in statistics chart data fills and chrome. `currentColor` and `transparent` are permitted.
- **Exceptions:** Out of scope are the `layout.css` token definitions themselves, generated book-cover artwork (`cover.ts`, `BookCover.svelte`, and generated-cover overrides in `RecentActivity.svelte`), `web/src/lib/reader/**`, and semantic status colors (for example error borders).

## Verification

- `pnpm --dir web check`
- `pnpm --dir web test`

`web/src/lib/ui/close-buttons.test.ts` enforces the X rule and the glyph ban.
