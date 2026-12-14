# Settings pages that don't say what an action does

Created: 2026-12-14
Category: enhancement
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/settings-and-editor-polish` | `.worktrees/fix+settings-and-editor-polish` | — | polish (wave 7 findings) | S | Content +0.2 |

## Problem

1. Rename doesn't say what happens to old URLs and clone remotes (`org-settings`, `repo-settings`; Codex). The SSO form has no local required marks and the ACS URL is an example, not a copyable value (`sso-settings`; Codex).
2. Import defaults to Public before the source's visibility is known, and "fetched on a schedule" gives no interval (`repo-import`; Codex).
3. Account settings list "Email" last under Sessions, and the page subtitle names six sections for twelve nav items (`account-settings`; Claude).

Shot names refer to the wave 7 capture (spec.md, Comments, 2026-12-14).

## Scope

- A consequence line under each Rename; the instance's own callback URL as a copyable value; required marks on SSO fields.
- Import visibility defaults to private or must be chosen; show the mirror interval or link its setting.
- Reorder the settings nav and fix the subtitle.

## Acceptance criteria

- [x] Each item in Scope done
- [x] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 7 re-score): opened by ticket 22.

2026-12-14 (implemented): Org and repository Rename each get a line under the field saying old links and git remotes
keep redirecting until the old name is taken, with `git remote set-url` as the follow-up. The SAML section shows this
instance's own ACS URL (`server.base_url` + `/auth/saml/callback`) with a copy button, and uses it as the field's
placeholder in place of `https://yourdomain/...`; required provider fields carry a `*` with a line saying they are
needed to turn the provider on, not to save. Import now always starts private, including after switching owner, with a
line saying the source's visibility isn't carried over; the mirror blurb names the interval ("1 hour by default" from
the configured default) beside the existing "Sync every" picker. Account settings reorder to Profile, Email,
Appearance, Keyboard shortcuts, Notifications, Saved replies, Security, Sessions, SSH keys, Signing keys, Access tokens,
OAuth apps, Packages (nav and sections both), and the subtitle no longer lists six sections.
