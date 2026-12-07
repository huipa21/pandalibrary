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

- **Fixed identifiers** from a literal slice or `switch` case: `[]string{"books_fts", "highlights_fts"}` in `internal/jobs/maintenance.go`, `case "highlights", "page_annotations"` in `internal/reading/service.go`.
- **Whitelisted identifiers** looked up from a `map[string]string` whose keys are the complete accepted set; reject a miss, never interpolate the zero value: `annotationScrub` in `internal/trash/service.go`.
- **Dynamic `?` counts** from an integer length (`strings.Repeat("?,", len(ids))`), with all values still passed as arguments: `internal/trash/service.go`, `internal/words/words.go`.
- **Static filter fragments** appended under fixed conditions with bound values: the query builder in `internal/words/words.go`.

Identifier sources must be code literals — never a request field, path, config value, or database row. Where SQLite cannot bind a value (DDL identifiers), route it through an explicit allowlist and reject misses.

VACUUM INTO destinations use the bound form VACUUM INTO ? (internal/backup/backup.go, internal/db/migrations/migrations.go, internal/jobs/maintenance.go); never hand-quote a filename.

Tests: fixture SQL must bind runtime values with ? and arguments. Identifiers SQLite cannot bind (table names, PRAGMA names) must come from code-literal table cases or a switch with t.Fatalf on miss — never fmt.Sprintf or concatenation. FTS MATCH text is a bound argument; keep its FTS syntax (e.g. quotes) inside the argument.

Verification: `go test ./internal/...`
