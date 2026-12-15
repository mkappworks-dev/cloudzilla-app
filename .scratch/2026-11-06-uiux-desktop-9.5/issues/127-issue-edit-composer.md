# Editing an issue leaves a live comment composer next to the edit

Created: 2026-12-15
Category: bug
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/wave-10-content-and-forms` | `.worktrees/fix+wave-10-content-and-forms` | — | polish (wave 10 findings) | S | Interaction +0.1 |

## Problem

`issue-edit-open`, `issue-edit-error`: while the title and body are in edit mode, the new-comment editor, Close issue and Comment stay live, so two Write/Preview editors with different toolbars are on the page and it isn't clear which Save belongs to which (Claude, Codex). In the error state the title field loses its heading and the layout jumps.

Shot names refer to the wave 10 capture; the screenshots are not kept in the repository.

## Scope

- While editing, collapse the comment composer to a one-line "Finish editing to comment" bar and disable Close issue.
- Keep the title's label and the error in place, so the layout doesn't jump.
- Same toolbar in both editors.

## Files

`internal/view/pages/issue_detail.templ`, `internal/view/fragments/issue_detail.templ`.

## Acceptance criteria

- [x] The states named above are fixed in light and dark at 1440
- [x] The matching page in `mockups/` changes in the same PR when the layout or copy does

## Verification

Seeded throwaway server, the named states at 1440 in light and dark, checked against the shot names above.

## Comments

2026-12-15 (wave 10 re-score): opened by ticket 22.

2026-12-15 (implementation): while the title and description are in edit mode the comment composer collapses to a "Finish editing to comment." bar with Close issue (or Reopen issue) disabled, keyed on the edit form being in the page so Save and Cancel need no event; the description editor uses the shared Markdown editor, so both editors have the same toolbar; the title block reserves its error line so the error does not move the layout. Checked on a seeded throwaway server at 1440 in light and dark: edit open, error, save, cancel.
