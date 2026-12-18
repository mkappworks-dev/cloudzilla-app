# 03: History query parser and bounded filtered scan

Created: 2026-12-15
Category: enhancement
Status: done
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

- [x] `commitquery` round-trips every key; a bad date, `merges:maybe` and a lone `author:` stay text and are reported
- [x] `FilterCommits` returns the same commits as `git log --author --since --until --grep` on a fixture history (author
      match, a boundary day, a merge, an amended commit whose author date is older than its committer date)
- [x] `merges:hide` drops commits with two or more parents; `merges:only` keeps only them
- [x] A search that matches nothing in a 100k history stops at the cap and says `Truncated` (test with a small cap)
- [x] A one-month window near the tip does not scan the whole history (assert `Scanned`)
- [x] Page 2 and beyond return the right commits and never re-report `Truncated` falsely
- [x] Benchmark numbers in the comments; the worst filtered request stays under 2 s
- [x] `golangci-lint` clean

## Comments

2026-12-15 (implementation): `commitquery.Parse` reports bad tokens through `Query.Invalid()` (a known key with a
rejected or empty value) rather than a second return value, the shape `listquery.Unrecognized` has; it also has `With`,
`IsZero` and `SinceDate`/`UntilDate` for the page's forms. `FilterCommits` returns `FilteredCommitLog` (`CommitLog`
embedded, plus `Scanned` and `Truncated`); the scan is `filterLog`, which takes the cap and budget so tests can shrink
them.

Deviation: matching compares the author date, as specified, but the `since:` stop reads the committer date. The walk is
in committer-time order, so a rebased run authored long ago sits above newer work; stopping on five author dates older
than `since` would end the search there and miss the in-window commits below (pinned by
`TestFilterCommits_SinceReadsPastRebasedCommits`). Since an author date is normally no later than its committer date,
nothing after a run of committer dates older than `since` can match. The fixture test agrees with
`git log -i --author --grep --since --until` on every query except the amended commit, which git places by its committer
date and this places by its author date. Truncation is exact: a history that ends at the cap is not truncated, and a page
whose extra lookahead match is found under the cap is not either.

Benchmark: a 100k-commit fast-import history (`main` only, 50 minutes apart, so about 860 commits a month; every
5,000th commit by a rare author), one run of 3 on an M5, repository opened and `CodeService` fresh per op. Before is
the unfiltered `GetCommits` at the same depth (page `depth/30`), since nothing filtered existed.

| Request | Scanned | Filtered | `GetCommits` at that depth |
| --- | --- | --- | --- |
| One-month window at the tip, page 1 | 31 | 19-26 ms, 30 MB | 42 ms at depth 900 |
| Rare author (`author:rare`), cap 10,000 | 10,000, truncated | 0.31 s, 136 MB | 0.32 s, 136 MB |
| One-month window 50k back, cap 10,000 | 10,000, truncated | 0.39 s | 0.32 s |
| Message matching nothing, cap 10,000 | 10,000, truncated | 0.58 s | 0.32 s |
| Same, cap 20,000 | 20,000 | 0.62-0.97 s, 241 MB | 0.73 s |
| Same, cap 50,000 | 50,000 (window found at 49,589) | 1.56-1.77 s, 557 MB | 1.64 s |
| Same, uncapped | 100,000 | 2.6-4.5 s, 1.08 GB | 3.15 s |

The filter adds nothing measurable over reading the commits: the cost is go-git's walk, ~30-60 ms per 1,000 commits
and ~13 KB each. The cap stays at 10,000 (worst request ~0.6 s, ~136 MB) and the budget at 1.5 s as a backstop for a
slower disk or larger commits: 20,000 would still fit under 2 s but doubles the memory per request, and 50,000 doesn't
fit. A window 50k commits back is out of reach under the cap and reports `Truncated`, which is what the page's
"Searched the latest 10,000 commits" note is for.
