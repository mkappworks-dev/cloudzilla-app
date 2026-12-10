# LDAP group mapping at sign-in

Created: 2026-12-09
Category: enhancement
Status: done
Blocked by: 01

PR 3. See [spec.md](../spec.md).

## Acceptance criteria

- [x] Membership promotes and non-membership demotes at sign-in, audited.
- [x] The last active superadmin stays; a failed lookup changes nothing.
- [x] Verified against OpenLDAP with the `memberof` overlay. Settings page, mocks and docs updated.
