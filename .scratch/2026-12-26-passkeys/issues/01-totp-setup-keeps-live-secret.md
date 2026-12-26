# 01: TOTP setup can't replace a live secret

Created: 2026-12-26
Category: bug
Status: ready-for-agent
Blocked by: None

Spec: [../spec.md](../spec.md) (An existing bug, fixed here)

## What to build

- `SetupTOTP` refuses while 2FA is on and sends the user back to `/settings#security` with a message.
- The store's `UPDATE` carries the condition too, so a race with enabling can't replace the secret.

## Files

`internal/handler/totp_handler.go`, `internal/service/totp_service.go`, `internal/store/user_store_totp.go`, `settings_helpers.go`

## Acceptance criteria

- [ ] With 2FA on, the request changes nothing and the old authenticator still works
- [ ] With 2FA off, setup and starting over work as before
