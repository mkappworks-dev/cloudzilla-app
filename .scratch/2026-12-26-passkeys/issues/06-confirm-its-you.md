# 06: Confirm with a passkey

Created: 2026-12-26
Category: enhancement
Status: done
Blocked by: 03

Spec: [../spec.md](../spec.md) (Confirming, Decisions 5, 10 and 11)

## What to build

- `Passkey` on `Confirmation` and `Factors`; the button in the dialog, the consent page and the device approval page.
- `passkey` in the JSON bodies for SSH keys, signing keys and webhooks.
- Turning 2FA off with a passkey.

## Files

`internal/service/reauth_service.go`, `internal/handler/reauth.go`, `internal/view/components/identity_dialog.templ`, the confirm fields, `ssh_key_handler.go`, `signing_key_handler.go`, `webhook_handler.go`

## Acceptance criteria

- [x] No caller of `confirmAction` or `confirmGrant` changes
- [x] A passkey confirms during a lockout, and a failed one leaves the count alone
- [x] Changing the password and connecting or disconnecting Google refuse a passkey alone
- [x] A sign-in or 2FA challenge can't confirm anything
- [x] An account whose only factor is a passkey can confirm
- [x] `cz auth login` can be approved with a passkey
