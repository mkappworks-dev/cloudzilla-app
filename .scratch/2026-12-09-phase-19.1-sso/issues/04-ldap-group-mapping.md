# LDAP group mapping at sign-in

Created: 2026-12-09
Category: enhancement
Status: ready-for-agent
Blocked by: 01

PR 3. See [spec.md](../spec.md).

## Acceptance criteria

- [ ] Membership promotes and non-membership demotes at sign-in, audited.
- [ ] The last active superadmin stays; a failed lookup changes nothing.
- [ ] Verified against OpenLDAP with the `memberof` overlay. Settings page, mocks and docs updated.
