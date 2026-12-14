# One select style, and invalid fields that look invalid

Created: 2026-12-14
Category: enhancement
Status: needs-triage

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/uiux-polish-wave-7` | `.worktrees/fix+uiux-polish-wave-7` | — | polish (wave 6 findings) | M | Visual +0.2, A11y +0.1 |

## Problem

Form controls still render two ways (wave 6, Claude):

1. 33 `<select>` elements are hand-styled native selects (team members and repos, collaborators, org members,
   explore, Actions filters, repo default branch, pull request compare); 6 use `components.Select` with its chevron.
   They differ in arrow, height and radius (`org-team`, `repo-settings`, `pull-new`, `actions`).
2. A focused invalid field shows the blue focus ring over its red border, so the first error after submit reads as
   focused rather than invalid; dark mode gets a heavy double ring (`login-wrong-password`, `register-invalid`,
   `issue-new-error`).
3. Board columns, the Add column outline and list dividers are very faint on the dark canvas (`project-detail`,
   `issues`; Codex).

Shot names refer to the wave 6 capture (spec.md, Comments, 2026-12-14).

## Scope

- Every select goes through `components.Select` (or shares its classes where a wrapper won't fit).
- An invalid field keeps a red ring while focused.
- Dark board column and divider tokens raised so nested surfaces read, without touching text colours.

## Acceptance criteria

- [ ] Each item in Scope done
- [ ] The axe gate stays green
- [ ] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 6 re-score): opened by ticket 22.
