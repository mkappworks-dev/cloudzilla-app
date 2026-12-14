# Issue edit: one Save for the title and description

Created: 2026-12-14
Category: enhancement
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/uiux-polish-wave-7` | `.worktrees/fix+uiux-polish-wave-7` | — | polish (wave 6 findings) | S | Interaction +0.1 |

## Problem

Since ticket 67 the title's Edit opens the title and description editors together, but each keeps its own Save
and Cancel, about 480px apart. Neither reviewer could tell whether the title's Save also saves the description
(`issue-edit-open`; both reviewers).

Shot names refer to the wave 6 capture (spec.md, Comments, 2026-12-14).

## Scope

- One Save and one Cancel for both editors when they open together, saving title and body in one request (or
  two requests in sequence with one result), with a single error slot.
- The pull request page's title and description edit gets the same treatment if it shares the component.

## Acceptance criteria

- [x] Each item in Scope done
- [x] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 6 re-score): opened by ticket 22.

2026-12-14 (triage): ready-for-agent. Decisions:

- The pull request page has no title editor (description only, `edit-desc-btn`), so only the issue page changes. Note it
  in the implemented comment.
- Title Edit already opens both editors through the `issue-edit-start` event, and the body card has no Edit of its own, so
  they always open together. In edit mode `IssueTitleSection` renders just the input, tied to the body card's form with
  `form="issue-edit-form"`; its own form, Save and Cancel go. `IssueBodyCard` (Editing) owns the one `<form
  id="issue-edit-form">` with one Save and one Cancel and one error slot (`role="alert"`, `aria-live`).
- One request: a new `PATCH /{number}` form variant is not needed; add `PATCH /{number}/edit` (`h.EditIssueTitleAndBody`)
  that validates the title (blank, `ErrTitleTooLong`) and calls `Issue.EditTitle` then `Issue.EditBody`, title first so a
  bad title writes neither. Success answers the body card and the title section out of band (`hx-swap-oob` on
  `#issue-title-section`, same helper style as `issue-locked-badge`); failure uses `renderFormError` into the error slot
  so it shows inline, not as a toast. The old `/title` and `/body` PATCH routes stay for the JSON API.
- Cancel: the one Cancel dispatches `issue-edit-cancel`; the title section in edit mode listens for it
  (`hx-get` base, `hx-trigger="issue-edit-cancel from:body"`), as the body card already does.
- Tests: handler test for the combined route (both saved; a blank title saves neither and shows the error), fragment test
  for the `form=` tie and a single Save.
- Mock: `mockups/issue_detail.html`, including its edit-state builder.

2026-12-14 (triage): all of 71–78 ship as one branch and one PR, `fix/uiux-polish-wave-7`, a commit per ticket in number order. `Blocked by` is that commit order.

2026-12-14 (implemented): the issue page's title and description editors share one Save changes and one Cancel. The title input sits outside the body card but joins its form (`form="issue-edit-form"`); the form sends one `PATCH /issues/{n}/edit` (`EditIssueTitleAndBody`), which checks the title first so a bad one writes neither, and answers the body card plus the title section out of band. A failure goes inline to one error slot (`#issue-edit-error`). Cancel dispatches `issue-edit-cancel`, which both fragments already listen for. The pull request page has no title editor, so nothing there changed; the old `/title` and `/body` routes stay. Tests: an integration test for the route (both saved; a blank title writes neither) and a fragment test for the form tie. `mockups/issue_detail.html` carries the same edit state. Checked on the real issue page and the mock at 1440 in light and dark.
