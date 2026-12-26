# 11: The pages

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: 01, 07, 09, 10

Spec: [../spec.md](../spec.md) (Pages)

## What to build

The two cards on `/admin/sso`, the conflict list with bulk Link, the changes on `/admin/users/{username}`, and the SSO badge on People and teams.

## Files

`internal/view/pages/sso_settings.templ`, `admin_users.templ`, the organization pages, `internal/view/viewmodels_*.go`, `mockups/`

## Acceptance criteria

- [ ] The pages match the approved mock
- [ ] A token is shown once and never rendered again
- [ ] Conflict values from the IdP are escaped
- [ ] Saving the SAML form keeps the group settings
- [ ] Light and dark at 1440, 820 and 390
