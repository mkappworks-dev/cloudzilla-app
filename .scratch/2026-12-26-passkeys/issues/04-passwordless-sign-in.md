# 04: Sign in with a passkey

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: 03

Spec: [../spec.md](../spec.md) (Meeting the other ways in, Decisions 2 and 6)

## What to build

- The button on `/login`, the options route and `POST /auth/passkey`, with a per-IP limit.
- Move the `allow_login` check into one helper that every web sign-in uses.
- `login` audit entries carry `method`.

## Files

`internal/handler/auth_page_handler.go`, `internal/handler/passkey_handler.go`, `internal/view/pages/login.templ`, `internal/router/router.go`

## Acceptance criteria

- [ ] A TOTP account signs in with no code
- [ ] A suspended account is refused, and told so only after the passkey verified
- [ ] `allow_login` off refuses a plain account and admits invited accounts and superadmins
- [ ] An LDAP- or SAML-linked account is refused, naming the provider, and gets no session
- [ ] `next` is kept and held to `safeNextPath`
- [ ] An answer from a browser that didn't ask for the challenge is refused
