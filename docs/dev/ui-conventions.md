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
  menu, mark toolbar, note editor).

Reference implementation: `web/src/lib/bookheap/UploadDialog.svelte`, the upload dialog opened from a library toolbar (header X + confirm-on-busy close guard). Its
header X is a bare inline `<svg>` and is an explicit exemption from the forbidden bare-`<svg>` rule above, because the
X runs its own in-progress-confirm close flow; the rule still applies everywhere else.

## Icon Button Frames

Every standalone icon-only control (a button or link whose only visible content is an icon) carries the
bordered rounded-square frame shared by the toolbar control system: a `1px` `var(--shell-border)` border,
`border-radius: var(--control-radius)`, and a `var(--shell-surface)` background. Hover keeps the tinted wash
(`--shell-hover` background, `--shell-active` color); focus uses the standard inset/offset outline.

Implementations:

- Shell controls use `.shell-icon-button` (defined in `web/src/routes/layout.css`), optionally with `size-9`
  in the header: header language and theme triggers (`LanguageMenu.svelte`, `ThemeToggle.svelte`) and the
  header hamburger.
- Toolbar/catalog controls use `iconControlClass` (`control-button control-square` from
  `web/src/lib/catalog/filter-styles.ts`): favorites, bookheap, upload, view toggles, admin page
  refresh/clear-cache buttons. Danger-tinted icon controls (admin users delete) add the `control-danger`
  class on top of `iconControlClass`.
- Avatar initials are square with `var(--control-radius)` corners (`web/src/routes/layout.css`
  `.avatar-initials`), never a circle. The header avatar trigger (`AvatarMenu.svelte`, `.avatar-trigger`)
  is frameless by design: the control itself is the initials square and its green fill covers the entire
  box instead of sitting inside a framed icon button.

Frameless exception (bare glyph, shared tinted hover wash, no border):

- Info help triggers use `helpControlClass` (`control-help` from `web/src/lib/catalog/filter-styles.ts`)
  and open an anchored help popover via `web/src/lib/ui/HelpPopover.svelte`: the info icon buttons on
  `admin/users`, `admin/dictionaries`, and `admin/providers`. They are disclosure controls, not toolbar
  actions, so they never carry the bordered frame. Help content must never expand inline and push page
  content down — always render it in the anchored popover panel (`.help-popover-panel` on top of
  `.header-menu-panel`), which closes on outside click, focus-out and Escape (with focus returned to the
  trigger). Any future info button joins this exception and reuses `HelpPopover.svelte`.

Forbidden: a standalone icon button rendered without the frame outside the info help exception
above (bare hover-only background), and any circular avatar presentation. Do not hand-roll the
frame with Tailwind utilities; use the shared class.

Exempt: reader chrome (`web/src/lib/reader/**`) keeps its own control system, and the compact `shell-menu-row`
drawer rows are text rows, not icon buttons. Inline row/chip removal controls rendered via the shared classes
(for example the pending-file delete in `AddFileButton`) simply inherit the frame at their compact size.

## Search Fields

Every search bar uses the shared `web/src/lib/search/SearchField.svelte`. Its layout is fixed:

- The magnifier icon is a decorative glyph inside the input on the left (`aria-hidden`, `pointer-events:
  none`); it turns `--shell-active` while the field has focus. It is never a button.
- The clear control is a small delete icon inside the input on the right and appears only while the field
  has text and `clear`/`onclear` are provided. It is a red glyph (`--shell-danger`) with no bordered
  frame and no surface/hover wash, so it blends into the search bar background — the red color carries
  the "remove" intent. There are no buttons outside the input.
- Search is triggered by Enter: fields inside a `<form role="search">` submit natively; fields with an
  `onsearch` prop call it on Enter (`preventDefault`, so an empty `onsearch` suppresses submission). Click-to-
  search submit buttons are forbidden.

Live-filter fields (annotations tabs, wordbooks header, history dashboard) keep filter-as-you-type and simply
render the same component; a surrounding form with `onsubmit preventDefault` is the accepted pattern there.

Reference styling: the `.search-field*` component classes in `web/src/routes/layout.css` built on
`.control-field` tokens.

## Label Casing

- **Label casing:** User-visible page/dialog titles, section headings, menu items, tabs, field labels, table headers, legends, and option labels use Title Case: capitalize every word except articles, coordinating conjunctions, and short prepositions (unless first or last). Keep prose, hints, errors, placeholders, status/instruction text, and dynamic values in sentence case. Never alter Paraglide placeholders such as `{name}` when editing messages.

## Page Framing

- **Page framing:** Every top-level menu destination renders one or more `.card` (or `panelClass`) surfaces directly on the shell background: the first content block is a card, never a bare heading or a bare toolbar on the shell grey. Keep the page `<h1>` accessible but `sr-only`; when a destination needs a visible title, render it as an in-card `<h2>` inside the first card's header row. Do not add a visible page-title or description block above the first card. Put section headings, descriptions and toolbars inside the card; a toolbar row under a visible `<h2>` is separated with `border-b border-slate-200 pb-4`, while catalog grids with only an `sr-only` `<h1>` (for example `/library/[id]` and `/shelves`) place the toolbar directly above the grid with no rule. The only remaining exception is auth pages (`/login`, `/setup`, `/reset-password`).
- **Card contents:** the card is the surface, so content inside it must not paint its own `bg-white` background. Use `bg-transparent` for rows that only need dividers, `bg-slate-50` for recessed or inset blocks and nested tiles, and `hover:bg-slate-50` for row hovers. A `.card` inside a `.card` is a bug.

## Catalog Filters

- **Filters popover:** Catalog facets (author, series, tag, reading status) live in one `Filters` popover
  trigger (`web/src/lib/catalog/CatalogFilters.svelte`), never as permanent toolbar controls. The trigger is an
  icon-only `iconControlClass` button with the `sliders` icon, `aria-expanded`, `aria-controls`, and an
  `aria-label` of `catalog.books.filters` / `catalog.books.filters_active`; it carries `data-active` and a small
  count badge whenever at least one filter is set. It renders no label text and no chevron. The panel owns the
  `#filter-author`, `#filter-series`, `#filter-tag` ids, closes on Escape (focus returns to the trigger) and on
  outside pointerdown.
- **Type-to-narrow facets:** Each entity facet is a `FacetCombobox` (`web/src/lib/catalog/FacetCombobox.svelte`):
  a `role="combobox"` text field that filters its `role="listbox"` options as the reader types, with the
  "All Authors"/"All Series"/"All Tags" entry first as the clear action. Reading status keeps its checkbox grid and
  adds the same narrowing search field. Never render a plain `<select>` for a catalog facet.
- **Active filters on their own row:** Every active filter renders as one removable chip on a second row directly
  below the toolbar row, ordered author, series, tag, reading status. Clicking a chip removes exactly that filter;
  a reading-status chip keeps the other selected statuses in the parameter. Chips use
  `catalog.books.remove_filter` as their accessible name and `catalog.books.active_filters` as the group label.
- **Clear control:** The chip row leads with an icon-only clear control (`iconControlClass`, `Icon name="x"`,
  `catalog.books.clear_all_filters`). It appears and disappears with the chips and is never a permanently disabled
  icon; there is no text "Clear filters" button in the toolbar.
- **Sort is an icon menu:** Sort is the icon-only control immediately right of the Filters trigger
  (`web/src/lib/catalog/CatalogSort.svelte`, id `#sort-books`, `arrow-down-up` icon, `catalog.books.sort` label).
  Its menu offers `A–Z` (`sort=title`), `Z–A` (`sort=title_desc`), `Recently Added` (`sort=added`), `Recently Read`
  (`sort=read`), plus `Series Order` (`sort=series`) only while a series filter is set. Sort is a view setting and
  never becomes a chip; it must never render as a `<select>`.
- **Icon-only action group:** View toggle, cover size ("resize"), the selection checkbox, the private-shelf
  visibility eye and the upload action all sit in the row's right-hand group (`ml-auto`) as icon-only
  `iconControlClass` controls. The upload action opens the same dialog as before but renders only the `upload` icon
  (accessible name from `upload.open` / `upload.open_submit`).
- **Empty state:** With no filters set the filter group renders only the filters trigger, the sort menu and view
  controls — no empty selects, no clear control, no placeholder chips.

## Selection Mode & Bulk Actions

- **Selection entry:** Every book list page offering bulk operations — library scope in `web/src/routes/library/[id]/+page.svelte` and collection scope in `web/src/routes/shelves/[id]/+page.svelte`, both through `web/src/lib/catalog/BookBrowser.svelte` — Must render the same single toggle in the filter/toolbar row's right-hand action group (`div.ml-auto.flex.flex-wrap.items-center.gap-3` inside `div.flex.flex-wrap.items-center.gap-3`): a button using `iconControlClass` (`control-button control-square`) from `web/src/lib/catalog/filter-styles.ts`, containing `Icon name="check"`, with `aria-pressed` and labels/titles from `catalog.books.multi_select` / `catalog.books.exit_multi_select`. Library scope Must gate that entry on `isAdministrator` from `web/src/lib/shelves/form.ts`; collection scope Must gate it on `offersShelfManagement(shelf, viewer)` from the same file. Never gate collection scope on a fixed admin check: a private-collection owner Must get the same entry.
- **Scope-correct actions:** Every bulk bar Must offer only mutations that match the page scope. Library scope (`web/src/lib/catalog/BulkBookActions.svelte`) always offers Delete with `catalog.selection.*` copy and the `deleteBooks` API in `web/src/lib/catalog/api.ts`; administrators additionally get Archive (`archiveBooks`, admin-only server endpoint, never on the private shelf) with the same `catalog.selection.archive_*` copy. Whether it also offers Copy/Submit is decided by `bulkCopy` on `web/src/lib/catalog/BookBrowser.svelte`: the public library passes `bulkCopy="none"` (Delete only, no Copy), the private library passes `bulkCopy="submit"` (`Submit for Review` copy, still calling `copyBooks`; the backend returns `pending_review` for private books and `published` when the caller is an administrator, leaving the source book unchanged in both cases), and `/books` omits the prop to keep `Copy or Submit`. Removing a book from the public library is administrator Archive only; library copy never removes the source. Collection scope offers Move and Remove with `shelves.bulk.*` copy: Move means moving books to another collection via `moveBooksToShelf` and Remove means clearing manual membership in the current collection via `removeBooksFromShelf`, both from `web/src/lib/shelves/api.ts`. Never route a collection Remove to `deleteBooks` or any other book-destructive API.
- **Inline bulk actions:** The bulk bar (`role="group"`, `data-testid="selection-bulk-bar"` in `web/src/lib/catalog/BulkBookActions.svelte`, buttons styled with `controlButtonClass` / `controlIconClass` from `web/src/lib/catalog/filter-styles.ts`) Must render inline in the same toolbar row (`data-testid="catalog-toolbar-row"` in `BookBrowser.svelte`), after the multi-select toggle and before the page's trailing controls. Filter and sort controls stay visible at all times; never cover them with an absolutely positioned layer, and never hide the row with `inert` or `invisible`. Inline elements may wrap (`flex-wrap`); do not introduce an absolute-positioned overlay. Actions per page: `/books` keeps `Copy or Submit`; the public library offers `Delete` (`bulkCopy="none"`, no Copy); the private library uses `Submit for Review` (`bulkCopy="submit"`, which calls `copyBooks`; the backend returns `pending_review`); collection pages offer `Move to Collection` / `Remove`. Administrators also get `Archive` in the `/books` and public-library bulk bars and in public-library book details, placed before `Delete`. On the private shelf the eye control stays last in the right-hand group via `toolbarTrailingActions`. `BulkBookActions` Must render its count in a span with `aria-live="polite"`, and Must provide an explicit Exit control using `catalog.books.exit_multi_select`. Every exit, and every bulk operation whose selected items all succeed, Must return focus to the selection toggle button (`button[aria-pressed]` with `iconControlClass`) in `BookBrowser.svelte`.
- **Confirmation dialogs:** Every destructive or scope-changing bulk action — library Delete/Archive/Copy/Submit and collection Remove/Move — Must confirm through `web/src/lib/bookheap/HeapDialog.svelte`. Its X comes from `web/src/lib/shell/DialogCloseButton.svelte`, already built in; consumers Must not hand-roll a second header close control. Confirmation, success, failure and partial-result copy Must follow the Messages section: floating receipts through `pushToast` and `web/src/lib/ui/ToastRegion.svelte`, inline batch results through `web/src/lib/ui/AppMessage.svelte`.
- **Collection membership:** For collection scope, Remove clears only manual membership; no books are deleted. Confirm and success copy Must say this explicitly (`shelves.bulk.remove_confirm`, `shelves.bulk.remove_success`, `shelves.bulk.remove_partial`); never borrow a `catalog.selection.delete_*` message. The API contract is `removeBooksFromShelf` and `moveBooksToShelf` in `web/src/lib/shelves/api.ts` — client and copy Must agree with those semantics.
- **Post-success refresh:** After a successful collection bulk operation, `web/src/lib/catalog/BulkBookActions.svelte` dispatches only `pandalibrary-shelves-changed` (for sidebar/count consumers); it does not refresh the current book list. The list refresh is owned by `BookBrowser.finishBulk`: on full success it increments `reloadVersion`, while a partial failure removes the succeeded books locally so failed selections — including books on later pages — stay selected for retry. `pandalibrary-shelves-changed` does not refresh the current list, and the event dispatched by other sources does not refresh it either; `web/src/routes/shelves/[id]/+page.svelte` Must not add its own reload listener for it. Never call `notifyBooksChanged()` from `web/src/lib/catalog/events.ts` or dispatch `pandalibrary-libraries-changed` from collection scope. Library scope keeps its existing semantics (`notifyBooksChanged()`, plus `pandalibrary-libraries-changed` after Copy).
- Forbidden:
  - Using an `absolute inset-0` overlay for the bulk bar instead of rendering it inline in the toolbar row.
  - Hiding the `BookBrowser.svelte` toolbar row in bulk mode with `inert`, `invisible`, `hidden` or `display:none`; the filter and sort controls Must stay visible.
  - Mixing book-destructive actions (`catalog.selection.*` Delete, `deleteBooks`) into a collection bulk bar, or offering collection-scope Move/Remove on a library page.

## Regression Contract

- **Regression contract:** Extend `web/src/routes/menu-layout.e2e.ts` when adding a menu destination so repeated visible introductions cannot return. That test asserts the `sr-only` page `<h1>` for every destination and, for destinations listed in its `cardified` array, that `main` opens with a `.card` surface; add a route to that array in the same change that cardifies it.

## Sidebar Navigation

- The sidebar is a flat five-row menu: **Dashboard** (`/`), **Public Library**
  (`globe`), **Private Library** (`lock`), **Collections** (`list-tree`) and **Others**
  (`/others`). It prints no section headings, no disclosure chevrons and no divider
  lines; grouping comes from the roughly 10px gaps between the Dashboard row, the
  catalog block and Others (`space-y-2.5` on the scroll container in
  `web/src/lib/shell/Sidebar.svelte`, `space-y-0.5` inside a block). Never reintroduce
  a `.shell-heading` title or a `border-t` divider inside the sidebar.
- Dashboard owns the statistics tabs (**Overview**, **Reading**, **Books**,
  **Annotations**) and is marked `aria-current="page"` on all four routes through
  the `sections` list in `web/src/lib/nav.ts`. Others owns **Wordbooks** and
  **Trash** the same way. Tabs are route links with `aria-current`, never a
  custom `role="tablist"`.
- The catalog block (`web/src/lib/shelves/ShelfNavigation.svelte`) renders only the two
  system library rows plus the Collections entry; it never lists individual
  collections and never fetches `/api/v1/shelves`. Public Library and Private Library
  keep the globe/lock icons. **Collections** is a plain link to `/shelves` and is
  marked `aria-current="page"` on `/shelves` and every `/shelves/*` page (single
  collection, its settings view, and system shelves).
- Library row counts use `.shell-count-quiet` (muted `tabular-nums`, no capsule fill).
  Collections carries no count. The Annotations count lives on its tab label, not in
  the sidebar; the Wordbooks tab carries no count.
- The sidebar is navigation only: creating a collection lives in the `/shelves`
  toolbar (`New Collection` button opening `ShelfCreateDialog`), collection settings
  live in the collection page toolbar, and no section keeps an actions menu.
- `/shelves` follows the catalog page framing: one card, an `sr-only` `<h1>`, no
  visible title, a toolbar row with **New Collection** on the left and the view toggle
  on the right, then the collection grid. It lists personal collections only —
  Favorites lives in the header and never appears here. Collection cards link straight
  to book browsing (`/shelves/{id}`); settings are reachable through the collection
  toolbar only.
- Collection cards keep a one-line caption: the name (truncated) followed by the
  visible book count as a number. Descriptions are never rendered in
  All Collections; a collection page shows its description as one truncated line
  directly below the browser toolbar, and the full text remains in the settings form.
- Collection covers (`web/src/lib/shelves/CollectionCover.svelte`) compose up to nine
  viewer-visible book covers in manual order (`preview_cover_urls`, capped in
  `internal/catalog/shelves.go`): one cover fills the 2:3 frame, 2–4 use 46%-wide
  cells, 5–9 use 31%, centered with 2px gaps so a partial last row never leaves a
  hole. An empty or coverless collection falls back to the deterministic
  `coverCloth(id)` board with the folder glyph. Collections carry no icon field.
  Never grow the mosaic past nine, and never print the collection name twice (cover
  and caption).

## Color Consistency (Statistics Charts)

- **Single-metric fills:** Weekday/hour bars, heatmap cells, progress fills, and single-series lines/points use the `--chart-*` tokens defined in `web/src/routes/layout.css` only (`--chart-accent`, `--chart-level-1..4`).
- **Categorical series:** Per-book/shelf/format segments (pie/treemap by value, per-book timeline) use the green depth ramp from `web/src/lib/stats/chart-colors.ts` only: `rampColor` built on `--chart-accent` and `--shell-surface`, assigned by value rank, activity rank, or series order. Deterministic for a fixed dataset and series order; not a per-book identity guarantee. Text on series fills uses a translucent `--shell-surface` scrim with `--shell-text`.
- **Chart chrome:** Axis text, gridlines, tooltips, borders, and focus rings use `--shell-*` tokens or theme-remapped Tailwind slate utilities.
- **Forbidden:** Raw hex, `rgb()`, `hsl()`, and named-color literals in statistics chart data fills and chrome. `currentColor` and `transparent` are permitted.
- **Exceptions:** Out of scope are the `layout.css` token definitions themselves, generated book-cover artwork (`cover.ts`, `BookCover.svelte`, and generated-cover overrides in `RecentCoverGallery.svelte`), `web/src/lib/reader/**`, and semantic status colors (for example error borders).

## Messages

One vocabulary (`web/src/lib/ui/message.ts`), one look, two placements. The look is a neutral card — white
surface, `1px` border, `rounded-xl`, a `3px` severity rail on the left and a `28px` tinted icon badge — so five
kinds can be on screen at once without the page turning into a colour chart. Severity is carried by the rail, the
badge and the icon, never by a tinted body.

- **One-line receipts float.** A momentary receipt — created, saved, deleted, copied, queued, exported, or a
  failure needing no repair — defaults to a top-right Toast. If it needs one next-step entry, give the Toast a
  `ToastAction`: `pushToast({ kind, message, action: { label, onclick } })` or
  `<AppMessage kind message action={...} />`. Do not force a lone `<a>` into `children` just to keep the receipt
  inline.
- **Rich messages stay anchored.** Arbitrary `children` — body links, multiple buttons, lists, long copy, or
  copy that must sit beside the thing it describes — remains inline, as do field/form validation, a panel or
  page load failure with Retry, a permissions/offline state that replaces the surface, batch result lists, static
  advisory blocks, and reader chrome. Choose in this order: is it a momentary receipt? If not, must it stay close
  to, or replace, a surface? Retry alone is not the criterion: Retry that repairs a failed surface stays with that
  surface; a failure needing no repair floats.
- **Floating notification** (`web/src/lib/ui/ToastRegion.svelte`, queue in `web/src/lib/ui/toast.svelte.ts`) is
  raised by the receipt APIs above, or by rendering `<AppMessage kind message />` without `inline`, which draws
  nothing locally. Toast actions are hidden during `dialog[open]`; if a receipt is raised in a still-open modal
  and its action must be immediately available, push after the dialog closes or choose inline.
- **Anchored message** (`web/src/lib/ui/AppMessage.svelte` with `inline`, or with a `children` snippet) renders
  the card in place. Keep anchored copy short unless the case above needs rich `children`.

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
- **Stacking:** at most three notifications, newest at the bottom; a repeated kind+message refreshes the same live
  card instead of adding a duplicate, and the latest push's `action` replaces the earlier action. Eviction drops
  the oldest card nobody is holding: a paused card survives until every card is paused. The `visibilitychange`
  handler resumes only the cards that are not held, so returning to the tab never restarts a card the reader is
  still pointing at.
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
- `pnpm --dir web exec vitest run src/lib/shelves/api.test.ts src/lib/shelves/addable.test.ts`

`web/src/lib/shelves/collection-bulk.e2e.ts` covers the collection selection entry, scope-correct Move/Remove, the inline bulk bar/focus return and the shelves-only refresh event. Every collection bulk change Must extend it.
`web/src/lib/ui/close-buttons.test.ts` enforces the X rule and the glyph ban.
`web/src/lib/ui/message-tokens.test.ts` enforces dark-theme remaps for every message colour class.
`web/src/lib/ui/message-surfaces.test.ts` forbids hand-rolled message boxes outside `messageBox(kind)`.
