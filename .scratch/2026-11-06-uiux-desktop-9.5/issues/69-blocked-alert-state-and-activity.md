# A blocked secret alert says Blocked, and its activity folds

Created: 2026-12-13
Category: bug
Status: needs-triage

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/uiux-polish-wave-6` | `.worktrees/fix+uiux-polish-wave-6` | — | polish (wave 5 findings) | S | Edge +0.1, Content +0.1 |

## Problem

Ticket 58 split blocked pushes into their own tab, but the blocked alert's own page still badges it "Open", while it is
absent from the Open (1) tab; a Blocked row looks identical to an open one. Its Activity lists four or five identical
"Push protection rejected a push" lines (`secret-alerts-blocked`, `secret-alert-allow-menu`, `secret-alert-2`; Claude).

## Scope

- The alert page and the list row badge a blocked alert "Blocked push", matching its tab.
- Consecutive identical rejections by one actor fold into one activity line with a count, as ticket 57 does for feeds.

## Acceptance criteria

- [ ] Each item in Scope done
- [ ] `docs/secret-scanning.md` updated if the badge wording changes
- [ ] Mocks updated in the same PR, checked at 1440 in light and dark

## Comments

2026-12-13 (wave 5 re-score): opened by ticket 22.
