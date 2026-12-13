# Secret alert counts and the allow actions

Created: 2026-12-12
Category: enhancement
Status: ready-for-agent
Blocked by: —

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/uiux-polish-wave-5` | `.worktrees/fix+uiux-polish-wave-5` | — | polish (wave 4 findings) | M | Interaction +0.1, Content +0.1 |

## Problem

1. The Security tab counts open alerts (1) while the alert list's Open tab counts 2 (an alert plus a blocked push),
   explained by a long note (`secret-alerts`).
2. "Allow as used in tests" and "Allow as false positive" sit as two equal buttons under a dense amber paragraph and
   lift a push protection block with no confirmation (`secret-alert-2`).

Shot names refer to the wave 4 capture (spec.md, Comments, 2026-12-12).

## Scope

- The subnav and the Open tab count the same thing, or the blocked pushes are their own group with their own count.
- The allow actions become one "Allow…" menu whose choice opens a confirm dialog naming the consequence.

## Files

- `pages/security_secret_alerts.templ`, `pages/security_secret_alert.templ`, `fragments/repo_subnav.templ`; mocks

## Acceptance criteria

- [x] Each item in Scope done
- [x] `docs/secret-scanning.md` updated: Open counts what the subnav counts, Blocked pushes is its own tab and count, and the reconciling note is gone
- [x] The confirm dialog uses one text for a blocked alert (the push goes through next time) and one for an alert already in history (closes it, nothing is removed from history), and says reopening undoes it
- [ ] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-12 (wave 4 re-score): opened by ticket 22.

2026-12-13 (triage): ready-for-agent. Decisions:

- The count mismatch is the documented design: a blocked alert is derived, listed under Open with a "Blocked push"
  badge and left out of the subnav badge, with a note to reconcile. Split the list instead: an Open tab (alerts that
  reached a ref) counting exactly what the subnav counts, and a "Blocked pushes" tab with its own count, because a
  blocked secret hasn't landed in history and is triaged differently. Delete the note. The glossary term stays
  **Blocked alert**.
- Allow becomes one "Allow…" menu (Used in tests, False positive). Choosing opens a confirm dialog titled with the
  reason, naming the consequence, with an "Allow value" button. The consequence differs for a blocked alert and one
  already in history.

2026-12-13 (triage): all of 53–61 ship as one branch and one PR, `fix/uiux-polish-wave-5`, a commit per ticket in the order 53, 54, 55, 56, 57, 58, 59, 60, 61. `Blocked by` is that commit order. 60 stays its own commit so the vendored bundle can be reverted alone.

2026-12-13 (implementation): Allow… shows on blocked alerts only. On an alert already in history, False positive and Used in tests stay in Close as and open the in-history confirm ("Close alert"), so no reason sits in two menus.
