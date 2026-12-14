# Red only for irreversible actions

Created: 2026-12-14
Category: enhancement
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/uiux-polish-wave-7` | `.worktrees/fix+uiux-polish-wave-7` | — | polish (wave 6 findings) | S | Visual +0.1, Interaction +0.1 |

## Problem

Destructive styling doesn't track how destructive an action is (wave 6, Claude):

1. Close issue and Close pull request use the destructive outline (ticket 67), though closing is reversible
   (`issue-detail`, `pull-changes-requested`).
2. Make superadmin is a filled red button, the heaviest control on the admin user page, heavier than Suspend and
   Delete (`components.ButtonDestructive`, `admin_users.templ:283`; `admin-user`).
3. Every discussion reply carries a filled green Mark as answer button (`ButtonSuccess`,
   `discussion_detail.templ:307`), so four identical heavy buttons compete with the replies (`discussion-detail`).

Shot names refer to the wave 6 capture (spec.md, Comments, 2026-12-14).

## Scope

- Close issue and Close pull request use the outline variant; filled red stays for delete and other irreversible
  actions.
- Make superadmin uses the outline variant; its confirm dialog already names the consequence.
- Mark as answer is a quiet outline or ghost button.

## Acceptance criteria

- [x] Each item in Scope done
- [x] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 6 re-score): opened by ticket 22.

2026-12-14 (triage): ready-for-agent. Decisions:

- Close issue: the page's trigger (`issue_detail.templ:86`) and the hx-patch fragment button
  (`fragments/issue_detail.templ:31`, hand-rolled) become `components.ButtonOutline`. The dialog's confirm
  (`issue_detail.templ:198`) and Close pull request's confirm (`pull_detail.templ:367`) are filled red today: closing is
  reversible ("You can reopen it later"), so they become the default (primary) variant. Close pull request's trigger in the
  merge box footer (`mergeability_box.templ:274`) becomes the outline classes.
- Make superadmin: `adminActionButton(components.ButtonOutline, …)` at `admin_users.templ:283`. Its confirm dialog is
  `data-confirm-danger`, which already names the consequence; keep that. Delete and Suspend stay red.
- Mark as answer (`discussion_detail.templ:307`): `components.ButtonOutline`, size SM. "Marked as answer" stays the green
  pill. Audit other `ButtonSuccess` uses for the same repeated-heavy pattern, but change only this one.
- Tests: a render test per changed button asserting the class contains no `bg-destructive-fill` (issue close, PR close)
  and that Make superadmin uses the outline classes.
- Mocks: `issue_detail.html`, `pr.html`, `admin_user.html`, `discussion_detail.html`.

2026-12-14 (triage): all of 71–78 ship as one branch and one PR, `fix/uiux-polish-wave-7`, a commit per ticket in number order. `Blocked by` is that commit order.

2026-12-14 (implemented): Close issue (page trigger and the hx-patch fragment) and Close pull request (merge box footer) are the neutral outline; their dialogs' confirm buttons are the default variant instead of filled red, since closing can be undone. Make superadmin is `ButtonOutline` (its confirm dialog is still `data-confirm-danger`); Suspend, Revoke and Delete stay red. Mark as answer is `ButtonOutline` (SM); the green "Marked as answer" pill stays. Render tests cover each button. Mocks updated: `issue_detail.html`, `pr.html`, `admin_user.html`, `discussion_detail.html` and `discussion_detail_locked.html`. Checked on the real issue, admin user and merge box pages and the mocks at 1440 in light and dark; the real Mark as answer button needs a repo the viewer can write to, so it is checked on the mock and by test.
