# Periodic LDAP group sync

Created: 2026-12-09
Category: enhancement
Status: ready-for-agent
Blocked by: 04

PR 3. See [spec.md](../spec.md).

## Acceptance criteria

- [ ] With a sync account and interval, roles follow the Directory without a sign-in.
- [ ] Not-found and AD-disabled users are demoted; errors change nothing; an all-demoting run is abandoned.
- [ ] The password is sealed and never rendered. Settings page, mocks and docs updated.
