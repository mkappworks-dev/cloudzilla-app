# 05: Use a passkey at the 2FA prompt and on a reset link

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: 03

Spec: [../spec.md](../spec.md) (Meeting the other ways in, Decisions 10 to 12)

## What to build

- **Use a passkey** on `/auth/2fa` and on the reset form, when the account has a usable one.
- Neither touches the attempt count, and both work during a lockout.
- The password change and reset mails list passkeys.

## Files

`internal/handler/totp_handler.go`, `totp_page_handler.go`, `password_reset_handler.go`, `internal/service/password_reset_service.go`, `internal/view/pages/totp_verify.templ`, `password_reset.templ`

## Acceptance criteria

- [ ] A passkey of another account is refused at both
- [ ] A pending Google link completes after a passkey
- [ ] LDAP and SAML accounts with 2FA on can use one
- [ ] A reset with a passkey still checks the link in the same transaction
- [ ] Mismatched new passwords don't use up the reset link
