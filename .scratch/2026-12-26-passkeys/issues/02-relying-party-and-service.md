# 02: Relying party, tables and the passkey service

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: None

Spec: [../spec.md](../spec.md) (Relying party, Data, Ceremonies)

## What to build

- Add the library, the migration, the model, the stores and `PasskeyService`, wired into `Stores` and `Services`.
- Challenges with purpose, user, browser nonce and expiry, used up in one statement.
- A software authenticator in `internal/testutil`.

## Files

`go.mod`, `internal/db/migrations/`, `internal/model/passkey.go`, `internal/store/passkey_store.go`, `internal/service/passkey_service.go`, `internal/testutil/`

## Acceptance criteria

- [ ] A table test covers every `server.base_url` row of the spec
- [ ] Wrong origin, hostname, challenge, purpose, user handle or counter, and missing user verification, are each refused
- [ ] One answer sent twice at the same moment succeeds once
- [ ] A passkey made for another hostname is refused, and accepted again when the hostname is back
- [ ] The server starts with an unusable `server.base_url`
