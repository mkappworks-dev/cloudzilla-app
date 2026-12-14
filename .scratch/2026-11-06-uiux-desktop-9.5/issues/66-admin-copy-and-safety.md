# Admin pages: copy that matches the instance, safer controls

Created: 2026-12-13
Category: bug
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/uiux-polish-wave-6` | `.worktrees/fix+uiux-polish-wave-6` | — | polish (wave 5 findings) | M | Content +0.1, Features +0.1, Edge +0.1 |

## Problem

1. Admin settings says the instance can't send email, yet the admin user page promises "They are emailed." and "The
   account is emailed a notice" (`admin_users.templ:288,296,303`; `admin-settings`, `admin-user`; Codex).
2. The audit log shows the admin-mode entry's detail as a raw ISO string (`expires_at 2026-12-13T17:48:34Z`, from
   `admin_mode_service.go:57`), against ticket 54's "no raw ISO strings" (`admin-audit-log`; Claude).
3. "Allow sign-in" and "Allow sign-ups" don't say what turning them off does or warn about locking yourself out, and
   "Make superadmin" has no danger styling (`admin-settings`, `admin-user`; Claude).
4. The audit log filters by free-text action and target only: no actor or date range, and actors and targets aren't
   links (`admin-audit-log`; Claude).

Shot names refer to the wave 5 capture (spec.md, Comments, 2026-12-13).

## Scope

- Email promises render only when outgoing email is configured; otherwise say nothing is sent.
- Audit detail values that are times render through `timefmt` (`DateTime`, UTC instant in the tooltip).
- Sign-in and sign-up toggles state their effect; turning sign-in off warns that only superadmins can still sign in
  (or whatever the code does: check it first). "Make superadmin" uses the danger treatment and a confirm.
- Audit log: actor filter and a date range; actor and target link to their pages.

## Acceptance criteria

- [x] Each item in Scope done, with handler tests for the email-off copy
- [x] Mocks updated in the same PR, checked at 1440 in light and dark

## Comments

2026-12-13 (wave 5 re-score): opened by ticket 22. Items 1 and 2 confirmed in the templates and service.

2026-12-13 (triage): ready-for-agent. Decisions:

- Email promises: `admin_users.templ:288,296,303` hard-code "They are emailed." Pass whether SMTP is configured to the
  page (the reset-link fragment already has `Notified`) and drop the sentence when it isn't.
- `auditDetails` (`audit_log.templ:85`) prints metadata values raw; render a value that parses as RFC 3339 through
  `timefmt.DateTime` with the UTC instant in a `<time>` tooltip. Leave `admin_mode_service.go`'s stored format alone.
- Sign-in toggle: with `allow_login` off, superadmins and invited users can still sign in (`auth_handler.go:36`). Say
  exactly that under the toggle (`fragments/admin_settings.templ`), and under sign-ups that only invited users can
  register. No lock-out is possible, so no extra confirm.
- "Make superadmin" already confirms; switch its button from `ButtonOutline` to the destructive variant.
- Audit log actor filter and date range: a text actor filter and `from`/`to` dates on the existing query; actor and
  target become links where the target still exists.

2026-12-13 (triage): all of 63–70 ship as one branch and one PR, `fix/uiux-polish-wave-6`, a commit per ticket in number order. `Blocked by` is that commit order.

2026-12-14 (implemented): the email promises follow `Email.Enabled()`, audit-log time details render through `timefmt`
with the UTC instant as a tooltip, the sign-in and sign-up toggles state what they do, "Make superadmin" is destructive,
and the audit log filters by actor prefix and `from`/`to` days with actor and user, org and repo targets linked while
they exist (joined in `AuditLogStore.List`). Pull and other target kinds stay plain text.
