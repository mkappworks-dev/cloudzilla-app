# Tied contributors sort differently on the sidebar and on Contributors and Pulse

Created: 2026-12-15
Category: bug
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/wave-9-insights-followups` | `.worktrees/fix+wave-9-insights-followups` | — | polish (wave 9 review follow-ups) | XS | — |

## Problem

Ticket 100 made `rankContributors` (`internal/service/contributor_stats_service.go:84`) sort by commits, then
username. Two other sorts break ties on different keys:

- `GetContributors` (`internal/service/code_service_insights.go:90`) breaks ties by email.
- `mergeContributorsByUser` (`internal/service/repo_service_push.go:63`) breaks ties by name.

Two contributors with equal commits can therefore appear in different orders on the repo sidebar and on the
Contributors page.

## Scope

Use one ordering everywhere: commits descending, then username, then email for unlinked authors. A shared comparator
is fine.

## Acceptance criteria

- [x] A service test with two tied contributors gets the same order from all three paths

## Verification

`go test ./internal/service/ -run Contributor`.

## Comments

2026-12-15 (wave 9 post-merge review): opened from the read-only review of the merged wave 9 PRs.


2026-12-15 (fix/wave-9-insights-followups): `compareContributors` is now the one order (commits, name, email); `rankContributors` and `sortContributorStats` (sidebar, `GetContributors`) share it.
