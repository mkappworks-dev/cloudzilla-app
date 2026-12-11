# 13: Search: log swallowed errors and page past 20 results

Created: 2026-12-11
Category: bug
Status: ready-for-agent

Spec: [spec.md](../spec.md) (Stream 2: self-hoster operations)

Type: bug · Effort: S-M · Evidence: verified in code

## Evidence

- `internal/service/search_service.go:16` `const searchLimit = 20`; each per-type error is dropped (`return nil // non-fatal`, lines 52-100)
- `internal/handler/search_page_handler.go:27` `results, _ :=`
- Search-results-ui spec, Out of scope: "Filter sidebar, sorting, pagination"

## User impact

A database error looks like an empty search and leaves no log line; result 21 and later can't be reached.

## What to build

- [ ] Errors are logged and the page shows an error state (S)
- [ ] Per-type paging with the shared pager, and a sort (M)
