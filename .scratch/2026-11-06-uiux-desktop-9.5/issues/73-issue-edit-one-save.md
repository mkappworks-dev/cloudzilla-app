# Issue edit: one Save for the title and description

Created: 2026-12-14
Category: enhancement
Status: needs-triage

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

- [ ] Each item in Scope done
- [ ] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 6 re-score): opened by ticket 22.
