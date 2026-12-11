# 06: Throttle password logins per account, not only per IP

Created: 2026-12-11
Category: enhancement
Status: done

Spec: [spec.md](../spec.md) (Stream 1: lock the doors)

Type: gap · Effort: M · Evidence: verified in code

## Evidence

- `/login`, `/api/auth/login` and `/auth/ldap` are limited only by `middleware.RateLimit(30, 15m)` per IP (`router.go:33-35`)
- No failed-attempt state for passwords in `internal/`; 2FA already has a per-user throttle (`ErrReauthThrottled`, `totp_handler.go:140`)
- The limiter is in-process, so N instances allow N budgets (`docs/deployment.md:290-292`)

## User impact

Credential stuffing from many IPs has no ceiling per account, which matters most for accounts without 2FA.

## What to build

- [x] A per-username failure counter with backoff, shared across instances (DB-backed)
- [x] An audit event and a notice to the user when it trips
- [x] Tests: N failures lock out with a backoff; a success resets

## Comments

Claude, 2026-12-11: counts are keyed by the submitted identifier (`password:<email>` or `ldap:<username>`) in
`login_failures` (migration 153), not by user, so an address with no account locks out the same way and the lockout
reveals nothing. Ten failures an hour are free, then 1, 2, 4… minute lockouts capped at an hour; a success or an hour
without failures resets. The first lockout of a run writes `user.login.throttled` and mails the owner when SMTP is
set. After review: an attempt is claimed and the lockout set in one upsert before the password check, so concurrent
attempts can't overrun the budget (`TestLoginThrottle_ConcurrentAttemptsCantOverrunTheBudget`); a completed password
reset clears the lockout; LDAP lockouts audit and mail no one, since an LDAP name needn't be a local user's. Setup,
invite and register still call `Authenticate` directly: they sign in with the password just chosen. An
LDAP outage counts as failures, since `AuthenticateLDAP` doesn't tell a refused bind from a dial error.
