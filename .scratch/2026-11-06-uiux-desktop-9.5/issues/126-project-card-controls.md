# The project card move control looks like a drag handle, and project delete is an unlabelled icon

Created: 2026-12-15
Category: bug
Status: ready-for-agent

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/wave-10-controls-and-feedback` | `.worktrees/fix+wave-10-controls-and-feedback` | — | polish (wave 10 findings) | S | Interaction +0.1, A11y +0.05 |

## Problem

`project-card-move-menu`: a six-dot glyph is both the drag handle and the trigger of the "Move to column" menu, and the menu opens over the card text, offset from its trigger (Claude, Codex). `projects`: a small trash icon beside the progress bar deletes a project with no label (Claude, Codex). Done-column cards still show a green "Open" badge.

Shot names refer to the wave 10 capture (evidence in [`../evidence/wave-10/`](../evidence/wave-10/)).

## Scope

- Use an ellipsis button, labelled "Card actions", for the menu, anchored under it; keep the grip as a separate handle.
- Move project delete into a named actions menu or label it "Delete project", with the project name in its confirmation.

## Files

`internal/view/pages/project_detail.templ`, `internal/view/pages/projects.templ`.

## Acceptance criteria

- [ ] The states named above are fixed in light and dark at 1440
- [ ] The matching page in `mockups/` changes in the same PR when the layout or copy does

## Verification

Seeded throwaway server, the named states at 1440 in light and dark, checked against the shot names above.

## Comments

2026-12-15 (wave 10 re-score): opened by ticket 22.
