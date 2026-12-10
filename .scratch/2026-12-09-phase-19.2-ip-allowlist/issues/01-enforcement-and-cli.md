# IP allowlist enforcement and `cz-admin`

Created: 2026-12-09
Category: enhancement
Status: ready-for-agent
Blocked by: None

PR 4. See [spec.md](../spec.md).

## Acceptance criteria

- [ ] With a rule enabled, other addresses get `403` on web, API, git, `/v2`, runners and static files; probes answer.
- [ ] SSH refuses other addresses for user and deploy keys.
- [ ] `cz-admin ip-allowlist` lists, adds and disables, and a running server follows within the cache time.
- [ ] Database errors behave as specified. Docs updated.
