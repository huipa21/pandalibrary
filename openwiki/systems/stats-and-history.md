---
type: concept
title: Statistics and Reading History
description: The read-only statistics package — bounded date ranges, IANA timezone handling with DST-correct day boundaries and offset intervals, per-user visibility scoping, dashboard/year/book/recent aggregates, and the display defaults that feed the UI.
tags: [stats, history, timezone, aggregation]
verified:
  - by: openwiki/0.9.0
    at: 2026-12-01T04:12:03.490Z
sources:
  - id: openwiki-source-dde25847c09e9df840b0d7e2
    resource: repo://internal/display/settings.go
  - id: openwiki-source-07c9bcacc9489e2362ea5667
    resource: repo://internal/httpapi/display.go
  - id: openwiki-source-b17ba658b612e4dd4532bc58
    resource: repo://internal/httpapi/stats.go
  - id: openwiki-source-a0ee1600e020bd38af6abcc2
    resource: repo://internal/stats/history.go
  - id: openwiki-source-1d4f88b946adee0562cbaab7
    resource: repo://internal/stats/reading.go
  - id: openwiki-source-05bab808caf5e4874d5b15c7
    resource: repo://internal/stats/recent.go
  - id: openwiki-source-c0c04841d891045dfd350293
    resource: repo://internal/stats/service.go
generated: { by: "pi", at: "2026-12-01T04:12:03.490Z" }
---

# Statistics and Reading History

`internal/stats` is a read-only package over the reader pool. Every export is
scoped to the authenticated viewer and computed from `reading_sessions`,
`user_books`, and catalog visibility — there is no materialized statistics table
and no background aggregation job, so numbers cannot drift from the rows they
describe.

## Timezone-First Design

Every stats endpoint takes an explicit IANA `timezone` and rejects anything else:

- Empty, `Local`, over 255 bytes, or whitespace-padded values are invalid.
- The name must load from the bundled `time/tzdata` database, so the container
  image needs no system zoneinfo and results are identical on every host.
- Invalid zones return `ErrInvalid` with "timezone must be an IANA timezone".

Days are **not** derived by dividing milliseconds. `parseCalendar(from, to, tz)`
expands an inclusive date range into `[{date, start, end}]` boundaries where
`start`/`end` come from `localMidnight`, which scans zone transitions within
±48 h of the nominal midnight and picks the earliest instant that is local
midnight. That handles DST jumps, ambiguous midnights (repeated hours), and even a
skipped calendar date — cases where a naive `date.Add(24h)` arithmetic produces
days of 23 or 25 hours, or two identical dates.

Range bounds are explicit:

| Limit | Value |
| --- | --- |
| Dashboard range | 1–366 inclusive calendar days (`maxDays`) |
| History all-time expansion | 366 × 200 days (`maxHistoryDays`) |
| Per-book rows | 1000 (`maxBooks`), exceeding it is an error, not truncation |
| Timezone intervals | 20 000 (`maxZoneIntervals`) |
| Query timeout | 10 s per request |

The zone-interval expansion is the second half of the timezone story.
`historyZones` walks the requested span, emitting `{start, end, offset}` intervals
that change only at real offset transitions, then passes them to SQL as JSON. SQL
can therefore bucket an arbitrary lifetime of sessions into local hours and dates
without per-row timezone math — and a corrupt future timestamp cannot force an
unbounded interval list (the cap fails the request instead).

## Viewer Scoping

Every query carries `user_id` and `is_admin`, and the same visibility predicate used
by catalog reads gates the joined `active_books` rows:

```sql
b.visibility = 'public' OR b.owner_id = :user_id
OR (b.visibility = 'library' AND (:is_admin = 1 OR EXISTS (
      SELECT 1 FROM library_access la
      WHERE la.library_id = b.library_id AND la.user_id = :user_id)))
```

plus the per-user hidden-book exclusion. Reading history is *per user* — a book
shared by two readers contributes only the viewer's sessions — but a book the
viewer can no longer see stops contributing at all. Statistics are therefore never
a side channel for library contents; see
[Catalog, Libraries, and Visibility](./catalog-and-visibility.md).

## Endpoints and Aggregates

`StatsMount` registers five session-authenticated routes:

| Route | Handler | Returns |
| --- | --- | --- |
| `GET /api/v1/stats?from&to&timezone` | `Get` | Daily activity, books finished per month, time per book, current and longest streak |
| `GET /api/v1/stats/history?year&timezone&limit&cursor` | `History` | Reading history grouped by date and book/cycle with a bound cursor |
| `GET /api/v1/stats/books?timezone` | `Books` | Per-book totals for library-wide statistics |
| `GET /api/v1/stats/reading?year&timezone` | `Reading` | Year grid of daily time, hour-of-day heatmap (12 months × 24 hours), completions |
| `GET /api/v1/stats/reading/recent?unit&anchor&timezone` | `ReadingRecent` | One local-calendar period of recent reading |
| `GET /api/v1/stats/reading/recent/book?book_id&unit&anchor&timezone` | `ReadingRecentBook` | The same period scoped to one book, with weekly comparison |

All of them run a single read transaction (or a single statement for the largest
aggregates) so every number in a response comes from one snapshot. `Get` builds
the empty calendar first, fills it from `StatsDaily`, folds
`StatsFinishedDays` into per-month counts, reads `StatsTimePerBook` for the range,
then computes streaks from the full-history bounds and the zone intervals. The
`Reading` year view keeps activity, counts, and completions in **one** statement
for the same reason.

Limits are validated rather than clamped: `year` must be 1–9998, `limit` 1–100,
a recent `anchor` must be an aligned start date for its unit, and a range beyond
366 days is rejected. Everything invalid returns `ErrInvalid` with a message
describing the offending field.

## History Pagination

History rows are grouped by `(date, book, cycle)` and ordered by date descending,
latest session descending, then book and cycle — so re-reads of the same book are
separate entries. The cursor contains the **complete grouping key**
(`v, year, tz, user, admin, date, book, cycle, latest`), is bound to the viewer,
year, and timezone, and rejects a mismatched request. `HistoryAll` uses the same
mechanism over the full range and also returns page-independent summaries, which is
why the all-history view does not change its totals while paging.

Reading past completion does not open a new cycle: cycles only advance when an
explicit reread starts (see
[Reading State and KOReader Sync](./reading-state-and-kosync.md)).

## Recent Dashboard

`ReadingRecent` returns one local-calendar snapshot for a single period, identified
by `unit` (`week`, `month`, or `year`) and an `anchor` that must be that unit's
inclusive start date — a Monday, the first of a month, or January 1. The span runs
from the anchor to the unit's own last day, so it includes days that have not
happened yet, and it is expanded with the same local-midnight rules as every other
range, which keeps day boundaries DST-correct. A misaligned anchor fails with
`ErrInvalid` before any query runs; a year span is 365 or 366 local days.

The response carries `unit`, `anchor`, `from`, `to`, `timezone`, `summary`,
`books[]`, `daily[]`, and `current[]`:

- `summary` — `active_seconds`, `session_count`, `books`, `active_days`,
  `avg_active_day_seconds` (integer division, zero when nothing was read), and a
  `previous` object with the same totals.
- `previous` is the calendar period immediately before the anchor rather than an
equal-length window: February compares against January and a week against the
previous Monday–Sunday. The percentage change is derived in the web client from
the two `active_seconds` totals; the server reports the totals only.
- `books[]` — one row per book touched in the period, ordered by latest session,
  with active time, pages turned, first and latest percentage, and
  `last_read`/`started_at` cast into the viewer's zone.
- `daily[]` — one bucket per calendar day of the span, present even when empty,
  each holding the day total plus its per-book breakdown in time-descending order,
  which is what the stacked timeline renders.
- `current[]` — books in `reading` or `rereading` status, independent of the
  selected period, each with the local day of its latest session. The
  client splits them into *slowing* (read within the last 30 calendar days) and
  *inactive* (anything older), and a book with no session at all is *inactive* and
  labelled as never read.

Bucketing happens in SQL against the JSON calendar passed in as `json_each` day
intervals, so each session lands in exactly one local day and no per-row timezone
arithmetic is needed; the same statement additionally scans the previous span for
the baseline totals. Sessions are attributed once and only through visible books,
and a period that touches more than 1000 books fails rather than truncating the
row list.

The comparison endpoint `GET /api/v1/stats/reading/recent/book` takes `book_id`
alongside `unit`, `anchor`, and `timezone`, and adds what a single row cannot show:

- `weekly[]` — eight calendar weeks ending at the period end, the last one clipped
to that end instant, so the client can chart week-over-week change.
- `progress[]` — one sample per calendar day of the span, keeping that day's latest
  end percentage, ordered by date.
- `progress_per_hour` — the percentage gained across the samples per hour of active
  time, withheld below two samples or when the period has no time.
- `estimated_completion_on` — a least-squares fit through the samples, withheld when
  there are fewer than five samples, the samples span under six days, the slope is
  not positive, or the projection falls more than three months past the period.

A book outside the viewer's visibility returns `ErrInvalid` ("book is not
visible") instead of an empty payload.

## Display Defaults

`internal/display` stores the *presentation* defaults that statistics and the rest
of the UI format against, in `server_settings` under `display.defaults.v1`:

- `time_zone` — an IANA zone or `"auto"` (browser resolves it).
- `date_format` / `time_format` — either a preset (`iso`, `short`, `medium`,
  `long`, `full`, `zh`; `short`, `12h`, `24h`, `zh_*` variants) or a custom
  Excel-style pattern capped at 64 characters.

Validation rejects unknown presets, empty patterns, control characters, and
unloadable zones; a stored value that later fails validation is reported as
`ErrCorrupt` rather than silently replaced, so an administrator sees the problem.
`GET /api/v1/display` is public (the SPA needs defaults before it can render
timestamps) and `PUT /api/v1/admin/display` requires an admin session.

The split matters: **the zone used for aggregation is always the request's
`timezone`** — statistics never fall back to a server-local or display default
implicitly. The frontend resolves `"auto"` and passes a concrete zone, so a user
in another timezone sees their own days while the site default still governs
untouched new accounts.

## Focused Tests

`internal/stats/service_test.go` covers calendar expansion, validation bounds, and
viewer scoping; `reading_timezone_test.go` exercises DST transitions, ambiguous
midnights, and skipped dates; `history_test.go` covers grouping and cursor binding;
`reading_test.go` covers the year grid and heatmap; `period_test.go`,
`recent_test.go`, and `recent_book_test.go` cover period resolution, summary and
previous-period totals, daily bucketing, current-shelf grouping, and the per-book
comparison payload.
`internal/display/settings_test.go` covers preset/pattern validation, `auto`
handling, and corrupt-value reporting.
