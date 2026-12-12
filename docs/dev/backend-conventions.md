# PandaLibrary Backend Conventions — Go Server Rules

Applies to: internal/**, cmd/**

## Query Parameterization

Every user-controlled value in a SQL statement is bound as a `?` argument. Never concatenate, format, or interpolate a value into SQL text — including values that were escaped, hashed, or "known to be numeric".

Reference implementations: `internal/catalog/default_file.go:27`, `internal/bookheap/assign_hook.go:46`, `internal/jobs/maintenance.go:512` (VACUUM INTO ? pattern).

Forbidden:

- `fmt.Sprintf`, `+`, `strings.Join`, or `strings.Builder` to insert request parameters, parsed IDs, filenames, database-read values, or any other runtime data into SQL text.
- Hand-quoting values (`"'" + strings.ReplaceAll(v, "'", "''") + "'"`), even for configuration paths; bind the value instead.
- A request-supplied string used as a table name, column name, sort key, or sort direction.

Exempt — the SQL text stays a compile-time-closed set and every value is still bound:

- **Fixed identifiers** from a literal slice or `switch` case: `[]string{"books_fts", "highlights_fts"}` in `internal/jobs/maintenance.go`, `case "highlights"` in `internal/reading/service.go`.
- **Whitelisted identifiers** looked up from a `map[string]string` whose keys are the complete accepted set; reject a miss, never interpolate the zero value: `annotationScrub` in `internal/trash/service.go`.
- **Dynamic `?` counts** from an integer length (`strings.Repeat("?,", len(ids))`), with all values still passed as arguments: `internal/trash/service.go`, `internal/words/words.go`.
- **Static filter fragments** appended under fixed conditions with bound values: the query builder in `internal/words/words.go`.

Identifier sources must be code literals — never a request field, path, config value, or database row. Where SQLite cannot bind a value (DDL identifiers), route it through an explicit allowlist and reject misses.

VACUUM INTO destinations use the bound form VACUUM INTO ? (internal/backup/backup.go, internal/db/migrations/migrations.go, internal/jobs/maintenance.go); never hand-quote a filename.

Tests: fixture SQL must bind runtime values with ? and arguments. Identifiers SQLite cannot bind (table names, PRAGMA names) must come from code-literal table cases or a switch with t.Fatalf on miss — never fmt.Sprintf or concatenation. FTS MATCH text is a bound argument; keep its FTS syntax (e.g. quotes) inside the argument.

Verification: `go test ./internal/...`

## Batch Shelf-Book Endpoints

Rationale: these routes are command-style operations on a shelf, not resource creation or replacement. The action stays in the URI while the JSON body carries parameters. `POST` is used because its body semantics are well defined and handled consistently by proxies, clients, and routers; `DELETE` with a body is forbidden because RFC 9110 defines no such semantics and intermediaries may ignore or strip it. Query parameters are not a substitute for batch IDs: they inflate logs and are subject to proxy/URI length limits. `:batch-remove` / `:batch-move` would also encode actions, but the chosen `books/remove` / `books/move` form matches the repository's existing `POST /admin/bookheap/assign` resource-action style and avoids route-template ambiguity from `:` prefixes. The tradeoff is that `POST` is not an idempotent HTTP method; retry safety and per-book outcomes Must come from the service contract below, never from assumptions about the method.

- Every batch route Must live in the secured group in `internal/httpapi/shelves.go`: `POST /api/v1/shelves/{id}/books/remove` with body `{ book_ids }`, and `POST /api/v1/shelves/{id}/books/move` with body `{ book_ids, from_shelf_id }`; `{id}` is the destination shelf.
- Every batch route Must mount `withViewer` and `cookieProtection`; Forbidden: `DELETE` with a request body (RFC 9110 defines no such semantics).
- Every handler Must decode with `decodeJSON` — `DisallowUnknownFields`, 2 MiB limit, trailing content rejected — and Must reject malformed JSON and query parameters itself; parameter validation (empty, duplicate, non-positive, or >500 `book_ids`, and `from_shelf_id < 1`) belongs in the service, which returns `invalid()` → 400. Handlers Must not duplicate that validation.

- Service contract in `internal/catalog/shelves_bulk.go`: `ShelfBookBulkResult{ Succeeded, Failed []int64 }`; `BulkRemoveShelfBooks` and `BulkMoveShelfBooks` Must return `(ShelfBookBulkResult, error)`.
- Every handler Must write success directly with `writeJSON(w, http.StatusOK, result)`; the frontend `BulkBookOutcome` Must stay 1:1 with `ShelfBookBulkResult`.

- `succeeded` Must mean the manual membership change took effect: remove clears the manual row even when a rule keeps the book visible; move adds to the destination and clears manual membership from the source shelf.
- Removing a visible non-member Must be an idempotent success; an invisible book Must enter only `failed` and Must not abort the batch.
- An invisible shelf Must yield 404; missing management right Must yield 403; malformed parameters Must yield 400; a DB error Must yield 500 and roll back the whole batch.

- Every call Must use one `db.WithTx` (`internal/db/db.go:178`); for each shelf, `shelfForViewer`, `checkShelfManager`, and `orderedShelfMembers` Must run exactly once.
- Batch DELETE/INSERT Must use dynamic `IN`/multi-row `VALUES` with only `?` placeholders derived from `len`; every value — including `shelf_id`, `book_id`, `position`, `added_by`, `added_at` — Must be bound as `?` under Query Parameterization.
- For each shelf, `saveShelfOrder` and `touchShelf` Must each run exactly once; per-book visibility and write checks Must use `viewerBook` (`internal/catalog/viewer_book.go`), with `visibleBook` only as the locked fallback — Never write a simplified visibility query.

- `internal/catalog/shelves_bulk_test.go` and `internal/httpapi/shelves_test.go` Must cover authorization, visibility, deduplication/limit, rule-matched retention, transaction rollback, and error redaction; fixture SQL Must bind runtime values with `?` as above.

## Private Shelf Visibility

`viewer.PrivateShelfUnlocked` is the single server-side source of truth: search, dashboard, collections, and export Must derive `IncludeHidden` from the session flag and Never gain a client-controlled `include_hidden` parameter. Per-book reads and write guards Must use `viewerBook` (`internal/catalog/viewer_book.go`), which resolves the viewer's own hidden personal books only while the shelf is unlocked and otherwise falls back to `visibleBook`; Never add an ad-hoc hidden filter. Any query that may return a hidden row Must pass `include_hidden` to both the list query and `hydrateBook` (`internal/catalog/read.go`); association queries, especially series, otherwise fail. Media, count, and notes paths follow the same flag. OPDS uses app-password Basic Auth with no browser session, so it Must keep `IncludeHidden: false` (`internal/opds/handler.go`) and Never expose hidden books.

## Upload Decisions

`bookheap.Service.resolveDecision` (`internal/bookheap/decision.go`) runs inside the commit transaction and Must yield at most one of: a `DuplicateError`, a `Decision` (`restore` / `candidates`), or a `Notice` (`cross_library`). `Decision.Kind == "none"` means the item imports normally.

- A live match inside the target library Must be a `DuplicateError`; the HTTP layer answers 409 and no `books` or `book_files` row is created.
- A tombstoned match inside the target library that the uploader may restore (owner for a personal shelf, administrator for public content) Must be `DecisionRestore`. A reader whose public submission awaits review only gets a hint candidate and stays in the review queue.
- A hash match in any other library Must Never pause the upload. The item imports into the target library and reuses the content-addressed blob; `Notice` names the other book only while that book is live or archived. Deleted and purged copies Must not be reported.
- Metadata candidates Must stay scoped to the target library; `CatalogBookCandidates` filters by `library_id`.
- `Decision.CanAttach` Must always be serialized (no `omitempty`), so `false` hides the attach action instead of offering one the server rejects.
- Tests Must cover each branch, including archived and deleted cross-library copies and the pending-review case where attach is refused.
