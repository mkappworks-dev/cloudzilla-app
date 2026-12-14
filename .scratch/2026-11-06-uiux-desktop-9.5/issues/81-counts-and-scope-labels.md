# Counts that disagree across screens, and unlabeled scopes

Created: 2026-12-14
Category: bug
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/counts-labels-and-legends` | `.worktrees/fix+counts-labels-and-legends` | — | polish (wave 7 findings) | M | IA +0.2, Content +0.2 |

## Problem

1. Home says "Pull requests: 0 open" while My pull requests shows Open 3; Repositories reads 4 owned on Home, 6 in the dashboard nav and 4 on the profile tab; My issues "Mentioned 3" vs Attention "Mentions 1" (`home`, `my-pulls`, `my-issues`, `attention`; Claude).
2. Two tab bars both say "Repositories" (dashboard vs public profile) with different counts and nothing says which scope the reader is in (`my-repositories`, `profile`; both). The Owner chip in blue reads as a link (`my-repositories`; Codex).
3. The dashboard's Stars tab has no count; Home's "Starred 9" is the repo's stargazers, not the user's stars (`stars`, `home`; Claude).
4. Search shows counts on Organizations and Users only; Repositories, Issues, Pull requests and Code show none, so zero and not-counted look alike, and the explore search says "No results" for the same query (`search`, `explore-selects`; Claude).
5. Projects shows 25% progress for 8 items, which is the Done column's 2 cards, but both are badged Open (`projects`, `project-detail-board`; Claude).
6. Attention's "Most overdue" has no due date behind it (`attention`; Codex).

Shot names refer to the wave 7 capture (spec.md, Comments, 2026-12-14).

## Scope

- Define each count once (owned, member, all), label it, and use the same number on every surface; add the Stars count and `0` on empty search tabs.
- Name the dashboard and the profile differently (heading or section label), and give the Owner chip a neutral badge.
- Project progress counts closed items or says "2 of 8 in Done".
- Rename "Most overdue" to what it orders by, or show the date.

## Acceptance criteria

- [x] Each item in Scope done
- [x] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 7 re-score): opened by ticket 22.

2026-12-14 (implemented): decisions, since the ticket left them open.

- Home: Pull requests now reads "N assigned" like Issues (it counts open PRs assigned to you; My pull requests opens on
  "Created by you"). Repositories stays "owned" and its detail adds "N shared with you", which is the gap to the
  dashboard nav count. The dashboard heading is "Your repositories" (owned and shared); the profile tab is
  "<name>'s repositories" and counts owned repositories only.
- Owner chip: foreground weight for Owner, muted for Collaborator and Contributor; no blue or purple.
- Stars nav tab shows the user's star count. Search tabs show `0` when the query ran; Code and All stay uncounted.
- Projects: "2 of 8 in Done" under a "Done column" label instead of a bare percentage.
- Attention: "Most overdue" is "Longest waiting" (it orders by how long an item has waited, no due date), and the page
  says what counts as attention. Mentioned (all open items mentioning you) and Attention Mentions (still waiting on you)
  stay different counts, now explained rather than merged.
