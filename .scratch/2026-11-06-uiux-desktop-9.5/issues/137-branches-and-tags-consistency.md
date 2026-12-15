# Tags are deleted with an icon and branches with a word, and the tag field hint is a real tag

Created: 2026-12-15
Category: bug
Status: ready-for-agent

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/wave-10-actions-and-refs` | `.worktrees/fix+wave-10-actions-and-refs` | — | polish (wave 10 findings) | S | Visual +0.05, A11y +0.05 |

## Problem

`refs`: branches use a red text Delete button, tags a small neutral trash icon for the same operation; the "commits" columns of the two lists are offset; the Create tag placeholder is `v1.0.0`, the name of an existing tag, so it reads as a filled value (Claude, Codex).

Shot names refer to the wave 10 capture (evidence in [`../evidence/wave-10/`](../evidence/wave-10/)).

## Scope

- One delete pattern for both lists (the labelled outline-destructive one) with an `aria-label` naming the ref.
- Align the columns, and use a neutral placeholder ("tag name").

## Files

`internal/view/pages/refs.templ`, `internal/view/fragments/refs.templ`.

## Acceptance criteria

- [ ] The states named above are fixed in light and dark at 1440
- [ ] The matching page in `mockups/` changes in the same PR when the layout or copy does

## Verification

Seeded throwaway server, the named states at 1440 in light and dark, checked against the shot names above.

## Comments

2026-12-15 (wave 10 re-score): opened by ticket 22.
