# 07: Admin actions, base URL warning and cz-admin

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: 03

Spec: [../spec.md](../spec.md) (Admin, CLI and notices, Relying party, Decision 15)

## What to build

- The passkey count and "Remove passkeys" on the admin user page; "Revoke tokens and keys" deletes passkeys too.
- The warning on `/admin/settings`.
- `cz-admin remove-passkeys`, and the extra line of `reset-2fa`.

## Files

`internal/service/admin_user_service.go`, `internal/handler/admin_user_handler.go`, `internal/view/pages/admin_users.templ`, `admin_settings.templ`, `cmd/cz-admin/`

## Acceptance criteria

- [ ] Removing passkeys leaves 2FA, backup codes and sessions alone
- [ ] Reset two-factor leaves passkeys alone
- [ ] Both are confirmed, audited and mailed
- [ ] The command works with an unusable `server.base_url`
- [ ] The warning counts passkeys made for another hostname
