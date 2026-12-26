# 07: Admin actions, base URL warning and cz-admin

Created: 2026-12-26
Category: enhancement
Status: done
Blocked by: 03

Spec: [../spec.md](../spec.md) (Admin, CLI and notices, Relying party, Decision 15)

## What to build

- The passkey count and "Remove passkeys" on the admin user page; "Revoke tokens and keys" deletes passkeys too.
- The warning on `/admin/settings`.
- `cz-admin remove-passkeys`, and the extra line of `reset-2fa`.

## Files

`internal/service/admin_user_service.go`, `internal/handler/admin_user_handler.go`, `internal/view/pages/admin_users.templ`, `admin_settings.templ`, `cmd/cz-admin/`

## Acceptance criteria

- [x] Removing passkeys leaves 2FA, backup codes and sessions alone
- [x] Reset two-factor leaves passkeys alone
- [x] Both are confirmed, audited and mailed
- [x] The command works with an unusable `server.base_url`
- [x] The warning counts passkeys made for another hostname
