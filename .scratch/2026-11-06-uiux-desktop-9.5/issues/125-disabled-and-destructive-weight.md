# Disabled buttons look unfinished, and some destructive actions look like neutral ones

Created: 2026-12-15
Category: bug
Status: ready-for-agent

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/wave-10-controls-and-feedback` | `.worktrees/fix+wave-10-controls-and-feedback` | — | polish (wave 10 findings) | M | Visual +0.1, Interaction +0.1 |

## Problem

The disabled style is a dashed, grey-on-grey border on Create organization (`new-organization`), Rename (`org-settings`, `repo-settings`) and Create pull request (`pull-new-*`), which reads as a placeholder (Claude, five states). `new-organization` says only "Enter an organization name" while the Terms box is also required. `organizations` gives Leave the same weight as Settings; `admin-user` gives Make superadmin the weight of Issue link; `pull-close-dialog` confirms with the black primary button.

Shot names refer to the wave 10 capture (evidence in [`../evidence/wave-10/`](../evidence/wave-10/)).

## Scope

- One disabled style (solid, muted fill, no dashes) in the button component; keep the reason text beside it, and name every missing requirement.
- Leave and Make superadmin use the outline-destructive treatment ticket 74 gave Delete; the Close pull request dialog's confirm button is destructive.

## Files

`internal/view/components/button.templ`, `new_organization.templ`, `org_settings.templ`, `repo_settings.templ`, `organizations.templ`, `admin_users.templ`, `pull_detail.templ`.

## Acceptance criteria

- [ ] The states named above are fixed in light and dark at 1440
- [ ] The matching page in `mockups/` changes in the same PR when the layout or copy does

## Verification

Seeded throwaway server, the named states at 1440 in light and dark, checked against the shot names above.

## Comments

2026-12-15 (wave 10 re-score): opened by ticket 22.
