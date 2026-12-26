# 03: Add, rename and remove passkeys in settings

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: 02

Spec: [../spec.md](../spec.md) (Adding one, Ceremonies, Decisions 7 and 14)

## What to build

- The Passkeys row on the Security section, with every state of the mock, and `static/passkeys.js` for the browser calls.
- Routes for options, create, rename and remove. Audit entries and mails for add and remove.

## Files

`internal/handler/passkey_handler.go`, `internal/router/router.go`, `internal/view/pages/settings.templ`, `cmd/server/frontend/static/passkeys.js`, `internal/service/security_notice.go`

## Acceptance criteria

- [ ] Adding and removing without a valid confirmation change nothing
- [ ] The 21st passkey is refused before the browser prompt
- [ ] A user can't rename or remove another user's passkey
- [ ] A personal access token and an OAuth token are refused on every route
- [ ] An older security key gets the reason it was refused
- [ ] Continue appears when the browser refuses for lack of a recent click
