# 05: Stop git smart-HTTP accepting the session cookie, and match git routes exactly in CSRF

Created: 2026-12-11
Category: enhancement
Status: done

Spec: [spec.md](../spec.md) (Stream 1: lock the doors)

Type: gap · Effort: S · Evidence: verified in code; not exploited

## Evidence

- `gitAuthMW` is `OptionalAuth` with the session cookie (`router.go:105,845-847`), and `resolveGitUser` trusts it first (`git_http.go:48-49`)
- `internal/middleware/csrf.go:148-154` `isGitEndpoint` exempts any path ending in `/info/refs`, `/git-upload-pack` or `/git-receive-pack`, which wildcard web routes such as `POST /{owner}/{repo}/edit/{ref}/*` can also end in
- LFS already strips `Cookie` for this reason (`router.go:849-855`)

## User impact

Defence in depth: `SameSite=Lax` blocks the cross-site case today, but a same-site origin could push, or commit to a file named `info/refs`, with no CSRF token.

## What to build

- [x] Git routes strip `Cookie` the way `lfsMW` does
- [x] `isGitEndpoint` matches the registered git route patterns, not a suffix
- [x] Router tests: cookie-only receive-pack gets 401; `POST .../edit/main/info/refs` without a token gets 403

## Comments

Claude, 2026-12-11: the git and LFS routes share one cookie-stripping wrapper in `router.go`. The router test also
checks `info/refs?service=git-receive-pack` with only a cookie, and `.../edit/main/git-receive-pack` and
`git-upload-pack` without a token.
