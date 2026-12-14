# Forms: required marks, button order, verbs and disabled reasons

Created: 2026-12-14
Category: enhancement
Status: needs-triage

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/controls-and-dark-surfaces` | `.worktrees/fix+controls-and-dark-surfaces` | — | polish (wave 7 findings) | M | Interaction +0.1, A11y +0.1, Content +0.1 |

## Problem

1. Required fields are starred in new issue, new repo and register but not in new milestone, discussion, pull, file or wiki page (Claude 12, Codex 17).
2. Cancel comes before the primary in edit file, new file, gist and org forms but after it in wiki, issue, discussion, milestone and pull forms; the verb varies ("Commit new file", "Commit changes", "Save changes") (Claude).
3. Create organization and Rename are disabled grey with no reason (`new-organization`, `org-settings-selects`; Claude). The org form uses monospaced placeholders that read as values.
4. Radios, checkboxes and the focus ring use the OS blue while primaries and tabs are black (`edit-file`, `new-file`, `fork`; Claude).

Shot names refer to the wave 7 capture (spec.md, Comments, 2026-12-14).

## Scope

- One required convention (star plus a note, or "optional" on the rest), one button order, one verb pattern.
- A reason beside every disabled primary.
- Tokenise `accent-color` and the focus ring to the brand colour.

## Acceptance criteria

- [ ] Each item in Scope done
- [ ] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 7 re-score): opened by ticket 22.
