# Issue edit: the title error sits at the title

Created: 2026-12-14
Category: bug
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/work-item-page-polish` | `.worktrees/fix+work-item-page-polish` | — | polish (wave 7 findings) | S | Interaction +0.1, Edge +0.1, A11y +0.1 |

## Problem

Blanking the title in the issue edit form and saving shows "A title is required" beside Save changes, about 500px below the empty title input, which has no red border or label (`issue-edit-error`; both reviewers). The new-issue form does this right (`issue-new-error`).

Shot names refer to the wave 7 capture (spec.md, Comments, 2026-12-14).

## Scope

- The title input keeps a visible label and gets the invalid ring and an inline error directly under it; focus moves to it.
- A body error stays at the Save row.
- The title input is marked required (a blank still reaches the server in the harness, so the HTML `required` popup must not pre-empt the inline message).

## Acceptance criteria

- [x] Each item in Scope done
- [x] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 7 re-score): opened by ticket 22.

2026-12-14 (implemented): The title is now a labelled `data-field` with `components.Invalid` / `FieldError`; the edit form is `data-validate` so a blank title shows the inline error client-side (no browser popup). A whitespace-only or over-long title that reaches the server re-renders the title section (retarget `#issue-title-section`, `outerHTML`) with the error under the input and `autofocus` moving focus there. Body errors stay in `#issue-edit-error`. Server messages now read "Title is required." / "Title is too long." to match the new-issue form.
