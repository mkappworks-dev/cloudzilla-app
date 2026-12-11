# 06: Throttle password logins per account, not only per IP

Created: 2026-12-11
Category: enhancement
Status: wontfix

Spec: [spec.md](../spec.md) (Stream 1: lock the doors)

Type: gap · Effort: M · Evidence: verified in code

## Evidence

- `/login`, `/api/auth/login` and `/auth/ldap` are limited only by `middleware.RateLimit(30, 15m)` per IP (`router.go:33-35`)
- No failed-attempt state for passwords in `internal/`; 2FA already has a per-user throttle (`ErrReauthThrottled`, `totp_handler.go:140`)
- The limiter is in-process, so N instances allow N budgets (`docs/deployment.md:290-292`)

## User impact

Credential stuffing from many IPs has no ceiling per account, which matters most for accounts without 2FA.

## What to build

- [ ] A per-username failure counter with backoff, shared across instances (DB-backed)
- [ ] An audit event and a notice to the user when it trips
- [ ] Tests: N failures lock out with a backoff; a success resets

## Comments

Claude, 2026-12-11: built (per-identifier counter in `login_failures`, 10 free attempts an hour, then 1–60 minute
lockouts, claimed atomically, cleared by a password reset) and then reverted on the fix/security-hardening branch at the
maintainer's request: anyone who knows an account's email could keep its password sign-in locked by failing once an
hour. The per-IP limit (`middleware.RateLimit(30, 15m)`) stays, so credential stuffing spread over many IPs still has no
per-account ceiling. A later design could slow guesses without locking out the owner: a step-up such as a CAPTCHA after
N failures, or lockouts that exempt a device that has signed in before.
