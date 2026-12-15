# Mentions and label chips look different in light and dark

Created: 2026-12-15
Category: bug
Status: ready-for-agent

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/wave-10-colour-parity` | `.worktrees/fix+wave-10-colour-parity` | — | polish (wave 10 findings) | S | Dark +0.1, A11y +0.05 |

## Problem

`issue-closed`, `pull-unresolved-threads`: @mentions are black and underlined in light, blue in dark; label chips are solid in light and hollow in dark, with "good first issue" and "documentation" low in contrast in dark, and the pale cyan "enhancement" dot is nearly invisible on white in `issues-label-menu` and `pulls-label-menu` (Claude, two shards).

Shot names refer to the wave 10 capture (evidence in [`../evidence/wave-10/`](../evidence/wave-10/)).

## Scope

- One mention colour (the link colour) in both themes.
- Chips use one construction in both themes, and the label dot gets a ring so pale colours show on white.

## Files

`internal/view/components/label_chip.templ`, `markdown_body.templ`, `tailwind/input.css`.

## Acceptance criteria

- [ ] The states named above are fixed in light and dark at 1440
- [ ] The matching page in `mockups/` changes in the same PR when the layout or copy does

## Verification

Seeded throwaway server, the named states at 1440 in light and dark, checked against the shot names above.

## Comments

2026-12-15 (wave 10 re-score): opened by ticket 22.
