# IP allowlist enforcement and `cz-admin`

Created: 2026-12-09
Category: enhancement
Status: done
Blocked by: None

PR 4. See [spec.md](../spec.md).

## Acceptance criteria

- [x] With a rule enabled, other addresses get `403` on web, API, git, `/v2`, runners and static files; probes answer.
- [x] SSH refuses other addresses for user and deploy keys.
- [x] `cz-admin ip-allowlist` lists, adds and disables, and a running server follows within the cache time.
- [x] Database errors behave as specified. Docs updated.
