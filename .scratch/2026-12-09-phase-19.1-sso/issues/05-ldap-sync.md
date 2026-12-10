# Periodic LDAP group sync

Created: 2026-12-09
Category: enhancement
Status: done
Blocked by: 04

PR 3. See [spec.md](../spec.md).

## Acceptance criteria

- [x] With a sync account and interval, roles follow the Directory without a sign-in.
- [x] Not-found and AD-disabled users are demoted; errors change nothing; an all-demoting run is abandoned.
- [x] The password is sealed and never rendered. Settings page, mocks and docs updated.
