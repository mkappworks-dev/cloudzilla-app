# 08: Type the pending-2FA token and stop leaking git errors

Created: 2026-12-11
Category: enhancement
Status: needs-triage

Spec: [spec.md](../spec.md) (Stream 1: lock the doors)

Type: gap · Effort: S · Evidence: verified in code

## Evidence

- `TOTPService.GeneratePendingToken` (`internal/service/totp_service.go:227-241`) signs `{sub, exp}` with the session secret; it fails as a session only because `claimsFromMap` requires `username` (`middleware/auth.go:323-326`)
- `git_http.go:354` sends `"upload-pack failed: "+err.Error()` to the client

## User impact

Small: a refactor of session claims could turn the pending-2FA token into a full session, and clients see internal error text.

## What to build

- [ ] Pending and session tokens carry a `typ` claim, checked on both sides, with a test that each is refused where the other belongs
- [ ] Git errors are logged and the client gets a generic message
