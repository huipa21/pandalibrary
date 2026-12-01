---
type: concept
title: Browser Reader
description: How the PandaLibrary reader loads a book file through a shared range-backed source abstraction, dispatches to the foliate-js reflow engine or the pdf.js viewer with OCR, and persists progress, sessions, highlights, bookmarks, notes, and page annotations.
tags: [frontend, reader, epub, pdf, ocr, annotations]
verified:
  - by: openwiki/0.9.0
    at: 2026-12-01T04:12:03.490Z
sources:
  - id: openwiki-source-d7810cf2f43ffbcc2928c26c
    resource: repo://web/src/lib/reader/assets/asset-cache.ts
  - id: openwiki-source-f617225f44782d2ea126a430
    resource: repo://web/src/lib/reader/index.ts
  - id: openwiki-source-b6cc1342ee84ec2e53eaa507
    resource: repo://web/src/lib/reader/page-annotations.ts
  - id: openwiki-source-b8fef4e091ab05d8370a51ce
    resource: repo://web/src/lib/reader/pdf/engine.ts
  - id: openwiki-source-a361ebfd023ae2e64f3c5881
    resource: repo://web/src/lib/reader/pdf/ocr/detect.ts
  - id: openwiki-source-f4a7a7f600a711a2733adc05
    resource: repo://web/src/lib/reader/search.ts
  - id: openwiki-source-85ffd1c96c9affaa169fa9ed
    resource: repo://web/src/lib/reader/session/progress-gate.ts
  - id: openwiki-source-bf658fc79907b99c5f6e1c2b
    resource: repo://web/src/lib/reader/session/reader-controller.svelte.ts
  - id: openwiki-source-558975522d7faea79eb52453
    resource: repo://web/src/lib/reader/source.ts
  - id: openwiki-source-198b718c27d413c903b5d4f7
    resource: repo://web/src/lib/reader/streamed-book.ts
  - id: openwiki-source-4cf27574abd72ffd5957af1a
    resource: repo://web/src/lib/reader/types.ts
  - id: openwiki-source-7a42422ec55ba269bb243203
    resource: repo://web/src/routes/read/%5BbookId%5D/%5BfileId%5D/%2Bpage.svelte
generated: { by: "pi", at: "2026-12-01T04:12:03.490Z" }
---

# Browser Reader

The reader is the largest frontend subsystem. It has two layers: a
format-agnostic controller that owns loading, settings, persistence, and
annotations, and two engines — `FoliateReader` for reflowable formats and
`PdfViewerEngine` for PDF — behind one `Reader` interface.

## Routes

- `/read` is the launcher. It lists reader-capable formats from the catalog,
  paginates with cursors, falls back to downloaded books when offline, and offers
  "open a local file", which hashes a file the user picks, resolves it to a
  catalog book (by hash or interactive match), and stores a binding.
- `/read/[bookId]/[fileId]` is the reader itself. It reads the same optional
  query parameters in both engines: `bookmark`, `highlight`, `annotation`,
  `locator`, `fraction`, and `local` (a SHA-256 referring to a local file
  binding). The route renders `PdfReaderView` when the resolved format is `pdf`
  and `ReflowReaderView` otherwise, so all engine-specific UI lives in the views.

`readerFormat()` accepts `epub`, `mobi`, `azw3`, `fb2`, `fbz`, `cbz`, and `pdf`,
and returns `null` for anything else — the single source of truth for "can this
file be opened in the browser?" used by catalog, launcher, and API guards.

## Source Abstraction

Both engines consume a `ReaderSource`, which extends a Blob-like shape with
`name`, `type`, explicit `read(offset, length, signal)`, an optional
`warmup()`, and `close()`:

- `BlobSource` wraps an in-memory blob (downloaded books, local files).
- `HttpRangeSource` streams from `/api/v1/books/{id}/files/{id}/content` using
  HTTP Range requests with 2 MiB chunks.

`HttpRangeSource` is the reason large scanned PDFs open without a full download:

- Chunks are fetched on demand, de-duplicated in flight, and kept in an LRU map
  bounded by a 256 MiB default budget.
- A sliding prefetch window (4 chunks, two concurrent requests) follows the read
  direction and aborts windows that the reader moves away from.
- `warmup()` fetches the first and last chunks in parallel, which is what makes
  a linearized PDF's header and trailer available immediately.
- Chunks are persisted to Cache Storage per account and book (see
  [Offline Library and Sync Engine](./offline-sync.md)), so a second visit can
  open from cache.
- If the server ignores `Range` and returns the whole file, the source accepts it
  only up to 32 MiB; larger ignored responses abort rather than silently becoming
  a full download. Short or inconsistent reads raise `ReaderSourceError`.

For local files the reader uses a different path (`local-source.ts`,
`LocalProgressWriter`), which reads the user's `File` handle directly and routes
writes through the local queue instead of the shared outbox.

## Engine Dispatch

`createReader(format, container, events)` dynamically imports the engine, so the
pdf.js bundle is only downloaded for PDFs. The reflow engine builds a foliate-js
book from the source:

- ZIP-based formats (`epub`, `cbz`, `fbz`) are read through a lazy zip loader
  built on `foliate-js/vendor/zip.js`, with `useWebWorkers: false`, so entries are
  decompressed on demand from the range source rather than from a materialized
  file.
- `cbz` becomes a comic book, `fbz` extracts the FB2 entry, `epub` uses foliate's
  EPUB parser, `mobi`/`azw3` use foliate's MOBI reader with `fflate` inflate, and
  `fb2` is parsed directly.
- The next spine section is prefetched during idle time
  (`requestIdleCallback`, falling back to a 250 ms timer) to keep page turns
  instant.
- `safe-content.ts` captures blob resources and isolates sections so book content
  cannot navigate or reach parent state; `book.destroy` chains source close.

The PDF engine wraps `pdfjs-dist`'s viewer: it creates the loading task and
`PDFViewer`, renders continuous or single-page layouts
(`single`, `single-continuous`, `split`, `split-continuous`), supports zoom
presets plus rotation, keeps a page render cache, paints highlights into
dedicated layers, and exposes the same `Reader` events — `relocate`, `select`,
`highlight`, `bookmark`, `annotation`, `error`.

## Progress, Sessions, and Persistence

The controller (`session/reader-controller.svelte.ts`) is shared by both views
and owns persistence:

- **Progress** goes through `PeriodicProgressWriter`: the first position after
  opening is written immediately, later positions at most once per 10 seconds and
  only when the position actually changed. Writes fan out to the sync outbox (or
  the local queue for local files) and are flushed on tab hide, visibility loss,
  and close.
- **Reading sessions** are tracked by a session clock that counts real activity
  (visibility, interaction) and emits `reading_sessions` mutations, so the server
  can compute time spent per book rather than trusting wall-clock deltas.
- **Retired writers** are kept until their flush completes, so an engine swap or
  file change cannot drop the last position.
- **Settings** are layered: server display defaults, per-user overrides, per-book
  and per-format overrides. Personal settings writes are serialized, revision
  checked, and only marked dirty when something actually changed, which is what
  keeps a reading session from spamming `user_settings` mutations.
- **Errors** are surfaced in two channels: `pendingError` mirrors outbox sync
  failures and clears itself once the queue drains, while `actionError` is for
  immediate user actions. The reader also exposes `savedMessage` transitions
  (queued → saved) so "saved" is only claimed once the outbox is empty.

Leaving the reader is guarded: unsaved drafts (note editor, selection toolbar,
page-annotation edits) register draft guards, and `beforeNavigate` cancels in-app
navigation until they resolve, stops the session clock, saves the view state, and
flushes writes in the background.

## Annotations

Four separate concepts, deliberately not merged:

| Concept | Anchor | Notes |
| --- | --- | --- |
| Highlight | CFI range or PDF rects | Text selection with `highlight`, `underline`, or `strikeout` style and a resolved colour |
| Bookmark | CFI or PDF page | Shown when `bookmarkForPosition` matches the current file |
| Note | Optional highlight id | Markdown body plus optional colour |
| Page annotation | Normalized page locator | Freehand ink, positioned text, or an uploaded image |

Page annotations are validated client-side against `PAGE_ANNOTATION_LIMITS`
(locator ≤ 16 KiB, data ≤ 64 KiB, text ≤ 4000 code points, stroke width in
0.1–2% of page width, ≤ 200 strokes / 10 000 points, images ≤ 8192 px) and are
generated with UUIDv7 ids, so they sort by creation time. Annotation images are
uploaded as blobs to `/api/v1/me/annotation-assets` and rendered from an asset
cache with a 200 MiB budget; asset URLs are pinned per account and revoked on
account change.

Highlights and bookmarks get their positions back through
`firstVisibleLine`/CFI helpers for reflow, and through PDF rect normalization for
PDF, so both engines can restore a location from the same stored locator union
(`cfi` or `pdf`). `isCfiLocator`/`isPdfLocator` guard every read of stored
locators, which is why a locator written by the other engine is ignored instead
of crashing.

## PDF OCR

Scanned PDFs have no text layer, so OCR is layered on top of the pdf.js page:

- `needsOcr` triggers when a page has fewer than 20 text characters and at least
  one image XObject is painted.
- Detection, language selection, queueing, caching, and rendering live under
  `pdf/ocr/`, with the worker producing per-page word boxes and an `OcrLayer`
  painting them over the page.
- The OCR cache is a separate IndexedDB database, results are reused across
  sessions, and a manual trigger exists for pages the heuristic skipped.
- OCR text participates in search and selection through the same word-box model
  the native text layer uses, so a scanned page can be searched and annotated.
- Model assets are large, so OCR has its own Playwright project and the OCR
  worker is what requires `wasm-unsafe-eval` in the server's CSP.

## Search

`ReaderSearchEngine` is implemented once per engine: foliate searches sections and
returns excerpts with a CFI to jump to, PDF searches the text content (plus OCR
word boxes) and returns page numbers. `search-state.svelte.ts` owns the panel
state, debouncing, and cancellation via `AbortSignal`, and
`goToSearchResult`/`clearSearch` keep the engine and the panel in sync.

## Related Systems

Server-side semantics for progress, sessions, highlights, bookmarks, notes, and
page annotations are in
[Reading State and KOReader Sync](../systems/reading-state-and-kosync.md).
Word and dictionary interactions launched from the reader's selection toolbar are
in [Dictionary Lookups and Wordbooks](../systems/dictionary-and-wordbooks.md), and
the offline download/caching behaviour is in
[Offline Library and Sync Engine](./offline-sync.md).

## Focused Tests

Engine-agnostic logic has vitest coverage next to it:
`source.test.ts`/`local-source.test.ts` (range parsing, fallback caps, close
semantics), `progress.test.ts`, `sessions.test.ts`, `progress-gate.test.ts`,
`page-annotations.test.ts`, `annotations.test.ts`, `bookmarks.test.ts`,
`foliate.test.ts`, `foliate-bookmarks.test.ts`, `foliate-display.test.ts`,
`foliate-rotation.test.ts`, `reflow-display.test.ts`, `pdf/zoom`, `pdf/layout`,
`pdf/search`, `pdf/page-cache`, `pdf/ocr/*`, and
`session/reader-controller.test.ts` for the persistence orchestration. Browser
behaviour is covered by one-worker Playwright specs: `reader.e2e.ts`,
`reader-frame.e2e.ts`, `reader-pane.e2e.ts`, `pdf-view.e2e.ts`,
`reflow-annotations.e2e.ts`, `reflow-display.e2e.ts`, `search.e2e.ts`,
`toolbar.e2e.ts`, and `pdf/ocr/ocr.e2e.ts`.
