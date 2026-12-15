# Pages with two Edit buttons, two Settings entries and repeated facts

Created: 2026-12-15
Category: bug
Status: ready-for-agent

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/wave-10-controls-and-feedback` | `.worktrees/fix+wave-10-controls-and-feedback` | — | polish (wave 10 findings) | S | IA +0.1, Visual +0.05 |

## Problem

`discussion`, `milestone` and `release` each have an Edit button in the page header and another in the body card, with nothing to tell them apart (Claude, three states). `org-profile` and `org-people` have Settings in the header and again in the tab row; "Founded Dec 2026" and "Created Dec 2026", and "Owner" three times (badge, row, your role). `release` shows "Latest" three times.

Shot names refer to the wave 10 capture (evidence in [`../evidence/wave-10/`](../evidence/wave-10/)).

## Scope

- Keep one Edit per page, in the header; the body card has none.
- Keep one organization Settings entry (the tab), drop the duplicate date and role lines.
- Show "Latest" once in the title row.

## Files

`discussion_detail.templ`, `milestone_detail.templ`, `release_detail.templ`, `org.templ`.

## Acceptance criteria

- [ ] The states named above are fixed in light and dark at 1440
- [ ] The matching page in `mockups/` changes in the same PR when the layout or copy does

## Verification

Seeded throwaway server, the named states at 1440 in light and dark, checked against the shot names above.

## Comments

2026-12-15 (wave 10 re-score): opened by ticket 22.
