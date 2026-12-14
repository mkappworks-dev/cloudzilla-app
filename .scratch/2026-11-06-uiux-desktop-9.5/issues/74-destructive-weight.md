# Red only for irreversible actions

Created: 2026-12-14
Category: enhancement
Status: needs-triage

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

- [ ] Each item in Scope done
- [ ] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 6 re-score): opened by ticket 22.
