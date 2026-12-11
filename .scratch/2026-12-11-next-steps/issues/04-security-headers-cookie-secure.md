# 04: Send global security headers and derive `cookie_secure` from `base_url`

Created: 2026-12-11
Category: enhancement
Status: done

Spec: [spec.md](../spec.md) (Stream 1: lock the doors)

Type: gap · Effort: S · Evidence: verified in code

## Evidence

- Only `oauth_app_handler.go:30-31` and `device_page_handler.go:37-38` send `X-Frame-Options`/`frame-ancestors`
- No middleware in `internal/router/router.go:65-98` sets HSTS, `X-Content-Type-Options` or `Referrer-Policy`
- `auth.cookie_secure` defaults to `false` (`internal/config/config.go:418`) whatever `server.base_url` says

## User impact

Settings, delete and transfer pages can be framed for clickjacking. An HTTPS install that misses one flag sends session cookies without `Secure`.

## What to build

- [x] One middleware sets `X-Frame-Options: DENY`, `frame-ancestors 'none'`, `nosniff` and `Referrer-Policy`; HSTS when `base_url` is https
- [x] `cookie_secure` gains an `auto` default (true for an https `base_url`); startup rejects a `base_url` that is not an absolute http(s) URL
- [x] Router test asserts the headers on a page, an API route and a raw file

## Comments

Claude, 2026-12-11: HSTS has no `includeSubDomains`, since other hosts under the domain may still serve http. Handlers
that serve uploaded content keep their own sandbox CSP, which replaces `frame-ancestors 'none'`; `X-Frame-Options: DENY`
still forbids framing them. The per-handler frame headers on the OAuth consent and device pages were dropped as
duplicates.
