# A contributor row with no line changes shows an empty cell

Created: 2026-12-15
Category: bug
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/wave-9-form-and-table-polish` | `.worktrees/fix+wave-9-form-and-table-polish` | — | polish (wave 9 review follow-ups) | XS | — |

## Problem

Since #392 the contributors table hides a zero side of +/− (`internal/view/pages/contributors.templ:~63-69`). A
contributor whose commits changed no lines, such as a mode-only commit, gets an empty cell. Ticket 88 had the same
edge.

## Scope

Render an em dash for 0 additions and 0 deletions, with the `aria-label` "No line changes". Update
`mockups/contributors.html` with one such row.

## Acceptance criteria

- [x] The 0/0 row shows "—" with an accessible name
- [x] A view test renders a 0/0 contributor
- [x] The mock is updated and checked in light and dark

## Verification

`go test ./internal/view/pages/`, plus a seeded throwaway server after a `chmod +x`-only commit is pushed.

## Comments

2026-12-15 (wave 9 post-merge review): opened from the read-only review of the merged wave 9 PRs.

2026-12-15 (implementation): a 0/0 row renders `—` with `aria-label="No line changes"`; `contributors_test.go` covers it
and the mock has a `modeonly` row. Checked on a seeded server after a `chmod +x`-only commit, light and dark.
