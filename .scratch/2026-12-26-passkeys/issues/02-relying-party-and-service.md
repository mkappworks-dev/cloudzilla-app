# 02: Relying party, tables and the passkey service

Created: 2026-12-26
Category: enhancement
Status: done
Blocked by: None

Spec: [../spec.md](../spec.md) (Relying party, Data, Ceremonies)

## What to build

- Add the library, the migration, the model, the stores and `PasskeyService`, wired into `Stores` and `Services`.
- Challenges with purpose, user, browser nonce and expiry, used up in one statement.
- A software authenticator in `internal/testutil`.

## Files

`go.mod`, `internal/db/migrations/`, `internal/model/passkey.go`, `internal/store/passkey_store.go`, `internal/service/passkey_service.go`, `internal/testutil/`

## Acceptance criteria

- [x] A table test covers every `server.base_url` row of the spec
- [x] Wrong origin, hostname, challenge, purpose, user handle or counter, and missing user verification, are each refused
- [x] One answer sent twice at the same moment succeeds once
- [x] A passkey made for another hostname is refused, and accepted again when the hostname is back
- [x] The server starts with an unusable `server.base_url`
