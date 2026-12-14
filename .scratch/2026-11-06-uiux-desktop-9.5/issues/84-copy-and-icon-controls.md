# Copy confirmation on commit rows, and icon-only controls

Created: 2026-12-14
Category: bug
Status: needs-triage

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/controls-and-dark-surfaces` | `.worktrees/fix+controls-and-dark-surfaces` | — | polish (wave 7 findings) | S | A11y +0.2, Interaction +0.1 |

## Problem

1. After pressing copy on a commit row the icon shows only a hover background and no tick or "Copied" word (`repo-commits-copied-viewport`; both reviewers), while the conflict box's copy button does swap to a check (`pull-conflicts-copied-viewport`). The commit list's button may not use `CopyButton`, or its confirmation doesn't render without clipboard permission.
2. Copy, browse-at-commit, reaction-add, overflow, trash and edit icons look like faint decoration beside text; three glyphs sit tight beside the SHA (`repo-commits`, `refs`, `issue`, `pull-files`; both).

Shot names refer to the wave 7 capture (spec.md, Comments, 2026-12-14).

## Scope

- Find why the commit row confirms nothing and fix it (a visible check and the ticket 77 live "Copied"), with a render test.
- Give icon-only controls a visible hover and focus boundary and enough contrast; label the less familiar ones (browse at commit) with a tooltip and visible text on focus.

## Acceptance criteria

- [ ] Each item in Scope done
- [ ] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 7 re-score): opened by ticket 22.
