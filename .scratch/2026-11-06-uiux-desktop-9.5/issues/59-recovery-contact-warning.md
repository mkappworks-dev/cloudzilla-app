# Password recovery without email or a contact

Created: 2026-12-12
Category: enhancement
Status: ready-for-agent
Blocked by: —

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/uiux-polish-wave-5` | `.worktrees/fix+uiux-polish-wave-5` | — | polish (wave 4 findings) | M | Edge +0.2 |

## Problem

With outgoing email off and no recovery contact set, the forgot-password page names the instance admin's username
and tells a signed-out user to contact them, with no address, URL or action (wave 4, Codex, `forgot-password`,
`admin-settings`).

Shot names refer to the wave 4 capture (spec.md, Comments, 2026-12-12).

## Scope

- Admin settings and the admin home show a warning while email is off and the recovery contact is empty, with a link
  to set it.
- Setup asks for a recovery contact (address or URL) when email is not configured.
- The forgot-password page shows a mailto or link action when a contact exists.

## Files

- `pages/forgot_password.templ`, `pages/admin_settings.templ`, setup wizard, `docs/access-control.md`

## Acceptance criteria

- [x] Each item in Scope done
- [x] Setup shows the recovery contact field only when email isn't configured, prefilled with the admin's email, skippable
- [x] `docs/access-control.md` and `docs/configuration.md` updated
- [x] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-12 (wave 4 re-score): opened by ticket 22.

2026-12-13 (triage): ready-for-agent. Decisions:

- Most of it exists: `site_settings.recovery_contact`, its form in `admin_settings.templ`, `RecoveryContactHref`, and a
  forgot-password page that shows the contact when set and otherwise lists admin usernames. Missing: the admin
  warning, the setup prompt, the docs.
- Setup asks but doesn't require. A required field fails first run for a solo operator, while a skipped field is
  covered by the persistent warning on admin home and settings. The field is prefilled with the admin's account email.
- The forgot-password page keeps the admin-username fallback, says in one sentence that the instance can't send email,
  and shows a mailto or link action only when a contact exists.

2026-12-13 (triage): all of 53–61 ship as one branch and one PR, `fix/uiux-polish-wave-5`, a commit per ticket in the order 53, 54, 55, 56, 57, 58, 59, 60, 61. `Blocked by` is that commit order. 60 stays its own commit so the vendored bundle can be reverted alone.
