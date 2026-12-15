# Whole-log search endpoint

Created: 2026-12-15
Category: enhancement
Status: done
Blocked by: —

Spec: [../spec.md](../spec.md)

## What to build

Server-side search over a Job's entire stored log.

- `WorkflowLogService.SearchLog(ctx, jobID, query, matchCase, limit)` streams the chunk objects in order, strips ANSI
  with the same rule as `ParseANSI` (so a coloured word still matches), and returns `{matches: [{line, snippet}],
  total, capped}`. `query` is 1–200 bytes, plain text, never a regexp. At most 1,000 matches; `capped` says more exist.
  The scan stops at the `ci.max_log_bytes` already in the counters and treats an expired chunk as the end.
- `GET /api/repos/{owner}/{repo}/actions/runs/{number}/jobs/{id}/logs/search?q=&case=1&limit=` (JSON, `CanRead`, the
  same `repo not found` `404`), and the HTML flavour used by the viewer under the page's `/jobs/{jobID}/log-search`.
- A per-viewer rate limit (the middleware the repo already uses for expensive reads) so a 20 MiB scan is not a free
  loop.
- Empty or over-long `q` is a `400`; a Job with no chunks returns zero matches.

## Acceptance criteria

- [x] Matches across chunk borders, a match split by ANSI codes, case folding on and off
- [x] The 1,000 cap sets `capped` and is documented
- [x] Unreadable repo, unknown Job and a Job of another repo all `404` alike
- [x] A 20 MiB log is searched in one pass without loading it whole (benchmark or allocation test)
- [x] `docs/api-reference.md` lists the endpoint

## Comments

2026-12-15 (implemented): the viewer's own copy of the route, `/jobs/{id}/log-search`, answers JSON as well (the page script reads it) and has its own 60-per-minute limit; the JSON API route sits under the API rate limit. A test checks that a 20 MiB search holds one chunk object at a time.
