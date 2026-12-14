# Contributors with equal commits swap places on every load

Created: 2026-12-14
Category: bug
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/wave-9-data-accuracy` | `.worktrees/fix+wave-9-data-accuracy` | — | polish (wave 9 findings) | S | Content +0.1 |

## Problem

The light and dark captures of the Contributors page, taken a minute apart on the same data, list beatriz-fischer and
siteadmin (8 commits each) in opposite orders, and amara-silva and anika-jansen (4 each) too. The Pulse page's Top
contributors orders the same ties a third way (`contributors`, `pulse`).

`CodeService` builds the list from a map and sorts it with `sort.Slice` on commit count alone
(`internal/service/code_service_insights.go:90`), so ties come out in map order.

## Scope

- Sort by commits descending, then by a stable key (username), on Contributors and wherever Pulse's top contributors
  are ordered, so both pages agree.
- A unit test with tied counts.

## Acceptance criteria

- [x] Tied contributors appear in the same order on every load and on both pages
- [x] No visual change, so no mock update; the PR says so

## Verification

Reload `swift-tracker` Contributors and Pulse several times on the seeded throwaway server; the order holds.

## Comments

2026-12-14 (wave 9 re-score): opened by ticket 22.

2026-12-14 (implemented): `ContributorStatsService.ForRepo`, which feeds both Contributors and Pulse, ranks by commits then username (`rankContributors`, with a shuffled-input test). The sidebar's `GetContributors` and `mergeContributorsByUser` break ties the same way. No visual change, so no mock update.
