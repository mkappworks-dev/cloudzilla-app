# 08: Type the pending-2FA token and stop leaking git errors

Created: 2026-12-11
Category: enhancement
Status: done

Spec: [spec.md](../spec.md) (Stream 1: lock the doors)

Type: gap · Effort: S · Evidence: verified in code

## Evidence

- `TOTPService.GeneratePendingToken` (`internal/service/totp_service.go:227-241`) signs `{sub, exp}` with the session secret; it fails as a session only because `claimsFromMap` requires `username` (`middleware/auth.go:323-326`)
- `git_http.go:354` sends `"upload-pack failed: "+err.Error()` to the client

## User impact

Small: a refactor of session claims could turn the pending-2FA token into a full session, and clients see internal error text.

## What to build

- [x] Pending and session tokens carry a `typ` claim, checked on both sides, with a test that each is refused where the other belongs
- [x] Git errors are logged and the client gets a generic message

## Comments

Claude, 2026-12-11: sessions carry `typ: session` and pending tokens `typ: 2fa_pending`. A session without `typ`
(minted before this change) is still accepted, so the deploy signs nobody out; pending tokens always carry one, so the
middleware refuses them whatever other claims they gain. `VerifyTOTP` used to accept a session JWT as a pending token;
`TOTPService.ParsePendingToken` now refuses it. Only upload-pack's error text was leaking: receive-pack's errors come
from `gittransport`'s curated refusals, which `TestGitReceivePack_ObjectWriteFails_ResponseHidesServerPath` already
guards.
