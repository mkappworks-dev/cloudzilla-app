# IdP-initiated sign-in and NameID format

Created: 2026-12-09
Category: enhancement
Status: done
Blocked by: 01

PR 2. See [spec.md](../spec.md).

## Acceptance criteria

- [x] Unsolicited responses are refused unless `allow_idp_initiated`; `RelayState` can't leave the site.
- [x] The chosen NameID format is requested; transient is refused.
- [x] Settings page, mocks (light and dark) and docs updated.
