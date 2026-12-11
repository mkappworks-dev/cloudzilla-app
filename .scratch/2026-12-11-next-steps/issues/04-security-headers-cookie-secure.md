# 04: Send global security headers and derive `cookie_secure` from `base_url`

Created: 2026-12-11
Category: enhancement
Status: needs-triage

Spec: [spec.md](../spec.md) (Stream 1: lock the doors)

Type: gap · Effort: S · Evidence: verified in code

## Evidence

- Only `oauth_app_handler.go:30-31` and `device_page_handler.go:37-38` send `X-Frame-Options`/`frame-ancestors`
- No middleware in `internal/router/router.go:65-98` sets HSTS, `X-Content-Type-Options` or `Referrer-Policy`
- `auth.cookie_secure` defaults to `false` (`internal/config/config.go:418`) whatever `server.base_url` says

## User impact

Settings, delete and transfer pages can be framed for clickjacking. An HTTPS install that misses one flag sends session cookies without `Secure`.

## What to build

- [ ] One middleware sets `X-Frame-Options: DENY`, `frame-ancestors 'none'`, `nosniff` and `Referrer-Policy`; HSTS when `base_url` is https
- [ ] `cookie_secure` gains an `auto` default (true for an https `base_url`); startup rejects a `base_url` that is not an absolute http(s) URL
- [ ] Router test asserts the headers on a page, an API route and a raw file
