# The account Pull requests count and its default list disagree

Created: 2026-12-15
Category: bug
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/wave-10-pull-requests` | `.worktrees/fix+wave-10-pull-requests` | — | polish (wave 10 findings) | S | IA +0.05, Content +0.05 |

## Problem

`my-pulls`, `my-pulls-tab-count`: the account navigation says "Pull requests 1" above a default "Created by you" list of 4 (Claude, Codex). Ticket 107 aligned the repository tab and the bell; the account page was left with the same kind of split. Rows also show a bare "11 minutes ago" without saying whether it is opened or updated.

Shot names refer to the wave 10 capture; the screenshots are not kept in the repository.

## Scope

- Make the navigation count the same set as the default tab, or name the counted set ("Assigned 1") in the navigation.
- Prefix row times with "opened" or "updated" according to the active sort.

## Files

`internal/view/pages/account_pulls.templ`, `internal/view/fragments/account_subnav.templ`, `internal/view/components/pr_list_row.templ`.

## Acceptance criteria

- [x] The states named above are fixed in light and dark at 1440
- [x] The matching page in `mockups/` changes in the same PR when the layout or copy does

## Verification

Seeded throwaway server, the named states at 1440 in light and dark, checked against the shot names above.

## Comments

2026-12-15 (wave 10 re-score): opened by ticket 22.

2026-12-15 (Claude): done. The Pull requests badge in the account navigation now counts the list the tab opens on (open pull requests created by you, `CountOpenAuthoredBy`), 4 beside a list of 4. Row times read "opened …" or, when sorted by update, "updated …". The dashboard's open-pulls stat still counts assigned pull requests. Issues keeps its assigned-count badge; the same split may exist there. `mockups/shell.js` and `my_pulls.html` follow. Checked in light and dark at 1440.
