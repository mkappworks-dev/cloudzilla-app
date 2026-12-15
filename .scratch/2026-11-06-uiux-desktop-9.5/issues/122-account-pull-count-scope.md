# The account Pull requests count and its default list disagree

Created: 2026-12-15
Category: bug
Status: ready-for-agent

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/wave-10-pull-requests` | `.worktrees/fix+wave-10-pull-requests` | — | polish (wave 10 findings) | S | IA +0.05, Content +0.05 |

## Problem

`my-pulls`, `my-pulls-tab-count`: the account navigation says "Pull requests 1" above a default "Created by you" list of 4 (Claude, Codex). Ticket 107 aligned the repository tab and the bell; the account page was left with the same kind of split. Rows also show a bare "11 minutes ago" without saying whether it is opened or updated.

Shot names refer to the wave 10 capture (evidence in [`../evidence/wave-10/`](../evidence/wave-10/)).

## Scope

- Make the navigation count the same set as the default tab, or name the counted set ("Assigned 1") in the navigation.
- Prefix row times with "opened" or "updated" according to the active sort.

## Files

`internal/view/pages/account_pulls.templ`, `internal/view/fragments/account_subnav.templ`, `internal/view/components/pr_list_row.templ`.

## Acceptance criteria

- [ ] The states named above are fixed in light and dark at 1440
- [ ] The matching page in `mockups/` changes in the same PR when the layout or copy does

## Verification

Seeded throwaway server, the named states at 1440 in light and dark, checked against the shot names above.

## Comments

2026-12-15 (wave 10 re-score): opened by ticket 22.
