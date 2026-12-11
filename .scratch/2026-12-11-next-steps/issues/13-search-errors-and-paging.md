# 13: Search: log swallowed errors and page past 20 results

Created: 2026-12-11
Category: bug
Status: done

Spec: [spec.md](../spec.md) (Stream 2: self-hoster operations)

Type: bug · Effort: S-M · Evidence: verified in code

## Evidence

- `internal/service/search_service.go:16` `const searchLimit = 20`; each per-type error is dropped (`return nil // non-fatal`, lines 52-100)
- `internal/handler/search_page_handler.go:27` `results, _ :=`
- Search-results-ui spec, Out of scope: "Filter sidebar, sorting, pagination"

## User impact

A database error looks like an empty search and leaves no log line; result 21 and later can't be reached.

## What to build

- [x] Errors are logged and the page shows an error state (S)
- [x] Per-type paging with the shared pager, and a sort (M)

## Comments

**Claude, 2026-12-11:** `SearchService.Search` takes `SearchParams` and returns partial results plus every failure
joined; the page logs it and shows a destructive alert instead of "No results found". A single-type tab pages by 20 with
`components.Pager` (capped at 100 pages), the All tab shows each type's first 20 with a "View all N" link, and tab counts
are now totals from count queries. Sort is best match, newest or recently updated, with an id tiebreak so pages don't
overlap. The topnav suggestions and the ⌘K palette also log their swallowed lookup errors now (no UI change there).
