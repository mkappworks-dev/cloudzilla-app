# A blocked secret alert says Blocked, and its activity folds

Created: 2026-12-13
Category: bug
Status: done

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

- [x] Each item in Scope done
- [x] `docs/secret-scanning.md` updated if the badge wording changes
- [x] Mocks updated in the same PR, checked at 1440 in light and dark

## Comments

2026-12-13 (wave 5 re-score): opened by ticket 22.

2026-12-13 (triage): ready-for-agent. Decisions:

- The alert page badges an open alert "Open" (`security_secret_alert.templ:33`) and adds "Blocked push" beside it
  (`:42`). A blocked, unclosed alert shows only the "Blocked push" warning badge.
- The list row's icon is destructive with `aria-label="Open"` for every unclosed alert
  (`security_secrets.templ:106`); a blocked row uses the warning colour and `aria-label="Blocked push"`.
- Fold consecutive `SecretEventBlocked` events by the same actor and ref into one line with a count, as a pure function
  over the event list, with a unit test (a run split by another event, a run of one).

2026-12-13 (triage): all of 63–70 ship as one branch and one PR, `fix/uiux-polish-wave-6`, a commit per ticket in number order. `Blocked by` is that commit order.

2026-12-14 (implemented): A blocked, unclosed alert shows only the warning "Blocked push" badge on its page and a warning icon labelled "Blocked push" in the list; consecutive blocked events by one actor and ref fold into "rejected N pushes" via `view.FoldBlockedEvents` (unit-tested). Docs and both mocks updated.
