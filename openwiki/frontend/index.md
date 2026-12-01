# Files

- [Web App Shell and API Client](app-shell.md) - How the SvelteKit static SPA is built and bootstrapped, how routes, navigation, layout authentication, settings dialogs, the typed API client, Paraglide localisation, and the Tailwind design tokens fit together.
- [Offline Library and Sync Engine](offline-sync.md) - How PandaLibrary keeps reading state, downloaded books, and local-file bindings in IndexedDB, and how the sync engine pushes queued mutations and pulls revisions with stale-detection and conflict rechecks.
- [Browser Reader](reader.md) - How the PandaLibrary reader loads a book file through a shared range-backed source abstraction, dispatches to the foliate-js reflow engine or the pdf.js viewer with OCR, and persists progress, sessions, highlights, bookmarks, notes, and page annotations.
