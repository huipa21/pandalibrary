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
  classes: `web/src/lib/dictionary/LookupPanel.svelte`,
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

## Messages

One vocabulary (`web/src/lib/ui/message.ts`), one look, two placements. The look is a neutral card — white
surface, `1px` border, `rounded-xl`, a `3px` severity rail on the left and a `28px` tinted icon badge — so five
kinds can be on screen at once without the page turning into a colour chart. Severity is carried by the rail, the
badge and the icon, never by a tinted body.

- **Floating notification** (`web/src/lib/ui/ToastRegion.svelte`, queue in `web/src/lib/ui/toast.svelte.ts`) is the
  default for anything the reader does not have to answer: saved, deleted, queued, copied, exported, plus failed
  attempts that need no repair work. New code calls `pushToast({ kind, message, title?, action? })` directly, or
  renders `<AppMessage kind message />` without `inline`, which raises the same notification and draws nothing.
- **Anchored message** (`web/src/lib/ui/AppMessage.svelte` with `inline`, or with a `children` snippet) is the
  exception. Use it only when the copy must stay next to the thing it describes: field/form validation, a panel or
  page whose own load failed and offers Retry, a batch result list, a permissions/offline state that replaces the
  surface, or a static advisory block. Rich `children` content always stays inline because it cannot travel into a
  notification.

Five kinds, with fixed rail/badge colours, live semantics and lifetimes:

| Kind | Rail | Badge | Icon | Role | Duration |
| --- | --- | --- | --- | --- | --- |
| Primary | `bg-slate-400` | `bg-slate-100 text-slate-600` | `message` | `status` | 4000ms |
| Success | `bg-emerald-600` | `bg-emerald-50 text-emerald-700` | `check` | `status` | 3000ms |
| Warning | `bg-amber-500` | `bg-amber-50 text-amber-700` | `triangle-alert` | `status` | 6000ms |
| Info | `bg-sky-500` | `bg-sky-50 text-sky-700` | `info` | `status` | 4000ms |
| Error | `bg-red-600` | `bg-red-50 text-red-700` | `circle-alert` | `alert` | 8000ms |

- **Every notification expires.** An explicit `durationMs` always wins and `0` means persistent (reserved for a
  surface that replaces the whole page). The X is available on every card regardless of duration; hovering or
  focusing a card pauses its timer, and leaving restarts it from the full duration. A message pushed while the tab
  is hidden starts paused, and the `visibilitychange` handler restarts the queue when the tab is visible again.
- **Title and copy:** the card renders a Title Case heading (`toast.title`, or the kind's default label from
  `ui.toast.*`) above the message copy, which stays sentence case. Action labels follow the existing Title Case
  rule.
- **Roles:** only `error` is assertive (`alert`); primary, success, warning and info are `status`, so advisories
  such as ignored files or a stalled scan never interrupt assistive technology. Each card carries `role` and
  `aria-atomic="true"`; there is no `aria-live` on the container, and no competing announcement from the inline
  variant.
- **One close control:** dismissals use `web/src/lib/shell/DialogCloseButton.svelte` with
  `label={m['common.close']()}`, `testid="toast-close"` for notifications and `testid="app-message-close"` for
  anchored messages. Never a `×`/`✕` glyph, and never a second close affordance on the same surface.
- **Top layer:** the notification region is a manual popover (`<div popover="manual">` + `showPopover()`), so it
  joins the top layer and stays visible above a `showModal()` dialog. Do not move a receipt into the dialog body to
  work around stacking; do not re-add a modal-open console warning. Browsers without the Popover API fall back to a
  plain fixed region.
- **Positioning:** top-right, `right: 0.75rem` (`1rem` from `sm`), `top: calc(var(--spacing-shell-header) + 0.75rem)`,
  or `calc(44px + 0.5rem)` while `$readerChrome` is `full` because the reader toolbar owns the top 44px. Width is
  `min(22rem, 100vw - 1.5rem)` and stacks vertically with a `0.625rem` gap. The region is `pointer-events-none` so it
  never swallows clicks, and every card is `pointer-events-auto` for its own buttons.
- **Stacking:** at most three notifications, newest at the bottom; a repeated kind+message refreshes the live card
  instead of adding a duplicate. Eviction drops the oldest card nobody is holding: a paused card survives until
  every card is paused. The `visibilitychange` handler resumes only the cards that are not held, so returning to the
  tab never restarts a card the reader is still pointing at.
- **Empty state:** the region renders nothing at all while the queue is empty — no wrapper element, no empty live
  region. A non-empty queue renders one `data-testid="toast-region"` element hosting every card, so that testid
  identifies the region and never counts messages; `data-testid="toast"` plus `data-kind` identify each card. Assert
  on `data-testid="toast"` for a count and on `data-testid="toast-region"` for presence. A receipt that used to
  carry its own `data-testid` inside a panel is now found at page level with
  `page.getByTestId('toast').filter({ hasText: … })`.
- **Motion:** cards slide in from the right by 18px with a fade (180ms) and slide out by 12px (140ms), suppressed
  under `prefers-reduced-motion: reduce`. The region never traps focus and its cards carry no `tabindex`.
- **Route change:** the layout drops every error notification after a navigation whose path differs from the
  previous one, so a failure raised on one page never floats over the next, while in-page state updates keep it.
- **Dark theme:** the card uses `bg-white`/`border-slate-200`/`text-slate-900` inside `.message-surface`, all
  remapped by the `:root[data-theme='dark'] :is(.app-panel, .message-surface)` block in `layout.css`. A new kind or
  shade must add its `--color-<family>-<shade>` remap in that block; `message-tokens.test.ts` fails otherwise.

## Verification

- `pnpm --dir web check`
- `pnpm --dir web test`

`web/src/lib/ui/close-buttons.test.ts` enforces the X rule and the glyph ban.
`web/src/lib/ui/message-tokens.test.ts` enforces dark-theme remaps for every message colour class.
`web/src/lib/ui/message-surfaces.test.ts` forbids hand-rolled message boxes outside `messageBox(kind)`.
