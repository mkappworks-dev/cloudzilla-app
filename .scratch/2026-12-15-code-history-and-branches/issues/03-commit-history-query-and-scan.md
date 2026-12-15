# 03: History query parser and bounded filtered scan

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent
Blocked by: —

Spec: [../spec.md](../spec.md) (History). No UI in this ticket.

## What to build

- `internal/commitquery`: `Parse(raw string) Query` with `Text`, `Author`, `Since`, `Until` (UTC `time.Time`) and
  `Merges` (`only`|`hide`), `String()` in canonical order (`author since until merges`, then text), `Without(key)`, `Has`.
  Same token grammar as `internal/listquery` (quoted values, repeated key keeps the last, an unknown key or a bad value
  stays free text) and returns the bad tokens so the page can warn. Do **not** edit `listquery`: the
  list-filtering-and-triage branch is changing it. A date is `YYYY-MM-DD`; `until` is the end of that day.
- `CommitSummary` gains `Parents []string` (full hashes), set by `summarizeCommit`, and `IsMerge()`. Nothing else reading
  `CommitSummary` changes.
- `CodeService.FilterCommits(ctx, owner, repoName, ref string, q commitquery.Query, page, pageSize int)` returning a
  `CommitLog` plus `Scanned` and `Truncated`. Walks in committer-time order from the resolved tip like `GetCommits`. Per
  commit: skip newer than `until`; for `since`, stop after a run of commits older than it (the slop idea of
  `rangeWalkSlop`, say in one line why), comparing author time; then `merges`, then author (substring of name or email,
  case-insensitive), then message (whole message, case-insensitive). It stops at the page's last match, at `historyScanCap`
  commits examined (start at 10,000) or at the time budget (1.5 s), and sets `Truncated` in the last two cases. An empty
  `Query` is not this function's concern: the caller keeps `GetCommits`.
- Benchmark on the 100k-commit fast-import repository (before: none, so compare the filtered scan against the unfiltered
  `GetCommits` at the same depth): a rare author, a one-month window at the tip, a one-month window 50k commits back,
  and a message search that matches nothing. Settle the cap and budget from the numbers.

## Acceptance criteria

- [ ] `commitquery` round-trips every key; a bad date, `merges:maybe` and a lone `author:` stay text and are reported
- [ ] `FilterCommits` returns the same commits as `git log --author --since --until --grep` on a fixture history (author
      match, a boundary day, a merge, an amended commit whose author date is older than its committer date)
- [ ] `merges:hide` drops commits with two or more parents; `merges:only` keeps only them
- [ ] A search that matches nothing in a 100k history stops at the cap and says `Truncated` (test with a small cap)
- [ ] A one-month window near the tip does not scan the whole history (assert `Scanned`)
- [ ] Page 2 and beyond return the right commits and never re-report `Truncated` falsely
- [ ] Benchmark numbers in the comments; the worst filtered request stays under 2 s
- [ ] `golangci-lint` clean
