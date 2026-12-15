# 02: Invite user from the Users page

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent
Blocked by: 01

Spec: [../spec.md](../spec.md)

## What to build

- `pages/admin_users.templ`: the header gets **Invite user** (outline) beside the count, and under it a line "N pending
  invitations" linking to `/admin/settings#invitations` (hidden at zero). The page view model carries the pending count.
- An Invite dialog (email field, Cancel, Create link) behind the existing `data-confirm-identity` flow. It posts to
  `POST /api/admin/invitations`; for a Users-page request (a form field or header the handler checks) the response is a
  fragment showing the `/invite/{token}` link with a Copy button, in place of the form. The Settings card keeps its list
  response.
- `CreateInvitation` refuses an address an account already has (case-insensitive) with an inline error, because
  `GetUsableByToken` would treat that invitation as dead. Check what it does today first; fix only if it creates one.
- `docs/access-control.md` (Invitation System) and `docs/api-reference.md`: the second entry point and the refusal.
- Mocks: already drawn in the standing mock (see COVERAGE); build to match, and fix the mock only if the build forces a change. Drawn: header buttons and the Invite dialog and result into `mockups/admin_users.html`.

## Acceptance criteria

- [ ] Creating from the Users page shows the new link and the pending count rises (handler test)
- [ ] An address with an account is refused with a message and creates no row (handler and service test)
- [ ] The Settings card still creates and lists as before (existing tests pass)
- [ ] Non-superadmins get 403; the identity confirmation is still required
- [ ] `mockups/admin_users.html` and the real page checked at 1440, light and dark

