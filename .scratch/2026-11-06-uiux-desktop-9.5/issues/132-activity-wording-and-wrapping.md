# Activity rows say "opened #N" for issues and pull requests, and long names wrap mid-word

Created: 2026-12-15
Category: bug
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/wave-10-dashboard-insights-search` | `.worktrees/fix+wave-10-dashboard-insights-search` | — | polish (wave 10 findings) | S | Content +0.1, Visual +0.05 |

## Problem

`activity`, `activity-pager`, `home`: issue and pull request rows both read "opened #N", told apart by a right-aligned icon; the dashboard's activity column breaks repository names mid-word ("clever-/orbit") (Claude three times, Codex). `attention` repeats "Mention:" and "Assigned:" beside an icon that says the same.

Shot names refer to the wave 10 capture; the screenshots are not kept in the repository.

## Scope

- Say "opened issue #N" and "opened pull request #N", icon next to the actor.
- Truncate or break repository names at a slash or hyphen, not mid-word; no prefix where the icon already says it.

## Files

`internal/view/components/activity_row.templ`, `attention_row.templ`, `home.templ`.

## Acceptance criteria

- [x] The states named above are fixed in light and dark at 1440
- [x] The matching page in `mockups/` changes in the same PR when the layout or copy does

## Verification

Seeded throwaway server, the named states at 1440 in light and dark, checked against the shot names above.

## Comments

2026-12-15 (wave 10 re-score): opened by ticket 22.

2026-12-15 (implementation): Rows now read "opened issue #N" / "opened pull request #N" (and merged/closed likewise), with the
icon beside the actor name instead of trailing. A repository name now wraps only after a slash or hyphen
(`<wbr>`), and the home rail shows the icon too; the attention row drops its "Mention:"/"Assigned:"/"Review:" prefix, since the icon and the
"mentioned/assigned/review requested" line already say it. Checked at 1440 in light and dark on a seeded throwaway
server; `mockups/activity.html`, `home.html`, `attention.html` and `profile.html` match.
