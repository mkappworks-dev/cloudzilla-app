# Org, team and settings empty states that point to the next step

Created: 2026-12-14
Category: enhancement
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/settings-and-editor-polish` | `.worktrees/fix+settings-and-editor-polish` | — | polish (wave 7 findings) | M | Edge +0.2, IA +0.1 |

## Problem

1. The team page says "This team has no repositories yet" with no Add repository control, and "Invite someone to the organization first" with no link; deleting a team doesn't say what happens to its granted access (`org-team`; both).
2. Org People has only Manage; Overview's empty card has no create-repo action; Manage and Settings name one destination twice (`org-people`, `org-profile`; both).
3. Package settings stop at "0 B used" with no limit or publishing guide; personal tokens' empty state is one line (`settings-packages`, `org-settings-packages`, `settings-tokens`; both).

Shot names refer to the wave 7 capture (spec.md, Comments, 2026-12-14).

## Scope

- Add the missing actions in each empty card, with an owner check, and link guidance to its destination.
- State what team deletion does to access.
- One name for Manage and Settings; a quota line and a publishing hint in package settings; scopes and a docs link in the token empty state.

## Acceptance criteria

- [x] Each item in Scope done
- [x] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 7 re-score): opened by ticket 22.

2026-12-14 (implemented): "Settings" is the one name (the header button, the settings page breadcrumb and heading
"<org> settings", and the organizations list); "Manage teams" stays as a teams-specific link. Owners get "Invite people"
on the People tab and a New repository action on an empty overview; the team page links to the org's member invite when
everyone is already on the team and to New repository when no repository is left to add. Team deletion now says members
lose the access the team granted and keep roles they hold directly. A package-usage line with no quota reads
"used, no limit set". The token empty state names example scopes and links the API reference; the packages hint links
the registry docs and `/settings#tokens`. Mock-only states: `org_profile.html?state=empty`, `org_team.html?repos=none`.
