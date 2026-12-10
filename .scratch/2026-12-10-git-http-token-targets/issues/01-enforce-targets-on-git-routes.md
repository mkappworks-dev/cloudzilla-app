# Enforce token targets on git transport and package download routes

Created: 2026-12-10
Category: bug
Status: done

## Problem

`middleware.TargetAllows` matched only `/api/repos/…` and `/api/orgs/…`. A signed Bearer request with a target-limited
token (`repo:admin`, which also needs `repo:read`/`repo:write` or `packages:read` to reach these routes) could fetch
from, push to, or download generic packages from any other repository its user can access.

Exploiting it takes both the token string and the private signing key. Basic-auth git and the registry refuse key-bound
tokens, so a stock `git` client can't reach it. LFS checked targets in its own handler. OAuth-app tokens have no targets.
Raw, archive and release downloads are closed to scoped tokens.

## Fix

`TargetAllows` covers every route `gitTransportScopes` admits; `resolveGitUser` applies it to Basic PATs; the LFS
handler's own check is gone.

## Acceptance criteria

- [x] Fetch and push outside the targets answer `403` and write nothing
- [x] Fetch and push inside the targets still work
- [x] Generic package download outside the targets answers `403`
- [x] `docs/access-control.md` says which routes targets limit
