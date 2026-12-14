# Branches page: default branch, creation and delete

Created: 2026-12-14
Category: enhancement
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/settings-and-editor-polish` | `.worktrees/fix+settings-and-editor-polish` | — | polish (wave 7 findings) | S | IA +0.1, Interaction +0.1 |

## Problem

The default branch sits among ordinary rows; creation is a form below the list with a free-text "From ref"; delete is a small grey trash icon with no named target (`refs`; both).

Shot names refer to the wave 7 capture (spec.md, Comments, 2026-12-14).

## Scope

- Mark or pin the default branch; a toolbar action for New branch with known refs as sources; a clearly destructive Delete that names the branch in its confirmation.

## Acceptance criteria

- [x] Each item in Scope done
- [x] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 7 re-score): opened by ticket 22.

2026-12-14 (implemented): The default branch is pinned to the top with a tinted row and its badge. New branch is a button
in the Branches card header that opens a dialog with "Create from" as a select of the repository's branches and tags
(the default branch preselected), replacing the free-text field and the form under the list; tags keep their form. A
branch row's Delete is a labelled destructive button (red text with the trash icon, not an outline) and its
confirmation is titled "Delete branch <name>?" and says what happens to fork pull requests and unreachable commits; tag
rows stay quiet icons, so `TestRowDeleteButtons_AreQuietIcons` no longer covers branches.
