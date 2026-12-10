# Unfinished settings surfaces

Created: 2026-11-12
Category: enhancement
Status: done
Blocked by: —

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `feat/unfinished-settings-surfaces` | `.worktrees/feat+unfinished-settings-surfaces` | `feat(ui): unfinished settings surfaces` | polish (wave 2 re-score) | L | Features +0.5, Content +0.1 |

## Problem

Found by the wave 2 re-score (Claude and Codex).

1. Visible gaps in otherwise complete settings (Codex, Claude): organization teams and organization webhooks (the wave 2 polish PR reworded their empty states and removed the disabled buttons, nothing more); account export and additional email addresses ("Coming soon"); repository rename and organization name change; organization creation lists "Not available" and "Billing not yet supported" radios; the fork Owner defaults to an organization instead of the current user.
2. Teams are the largest: a forge with organizations is expected to group members and grant repositories to the group.

## Scope

- Needs a `/grill-with-docs` and `/to-spec` pass; split into one PR per surface.
- Teams: membership, repository grants, permission resolution (see `docs/access-control.md`). Org webhooks: reuse `docs/webhooks.md`.
- Rename is ticket 15; this ticket owns the rest. Remove any control whose feature is not shipping.

## Files

- `internal/view/pages/org_settings.templ`, `settings.templ`, `repo_settings.templ`, `new_organization.templ`, `repo_fork.templ`
- service and store layers per surface
- matching mocks

## Acceptance criteria

- [x] Spec and tickets exist for teams, org webhooks, export and extra emails
- [x] No disabled "not available" radios or buttons left in settings
- [x] Fork owner defaults to the current user
- [x] Mocks updated, light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-11-12 (wave 2 re-score): opened by ticket 22. Run `/triage` before any code.

2026-11-12 (triage): ready-for-human: teams is a feature that needs `/grill-with-docs` and `/to-spec`. The smaller gaps (export, extra emails, renames, org-creation radios, fork owner default) can split into an agent ticket during that session; repository rename is ticket 15.

2026-11-12 (spec session): spec and build tickets are in [`../../2026-11-12-unfinished-settings-surfaces/spec.md`](../../2026-11-12-unfinished-settings-surfaces/spec.md) (tickets 01–07 in its `issues/`). Decisions: the fork Owner default is not a bug (disabled own-account option instead), radios and plan fieldsets are removed, and email, export, org webhooks, teams and org rename are built. The other acceptance criteria close with those PRs; this ticket stays here as the tracker and its build tickets live in the new folder.

2026-12-11 (Claude): done. All seven build tickets in `.scratch/2026-11-12-unfinished-settings-surfaces/` are `done`. The fork owner criterion is met as its spec decided: the User is the default, and when they own the source their account stays listed as a disabled option with the reason.
