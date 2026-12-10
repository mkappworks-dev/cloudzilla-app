# SAML callback, replay and empty-password fixes

Created: 2026-12-09
Category: bug
Status: done
Blocked by: None

PR 1. See [spec.md](../spec.md), "Fixes".

## Acceptance criteria

- [x] A response to an unknown, expired or used request, or an unsolicited one, is refused; the browser cookie is
      enforced when cookies are secure.
- [x] A response posted with no cookie and no CSRF token signs in, and finishes a SAML confirmation.
- [x] Of concurrent posts of one response, exactly one succeeds.
- [x] An empty LDAP password never reaches the Directory, from sign-in or confirmation.
- [x] A response without a matching `Recipient` or with an expired subject confirmation is refused.
- [x] `docs/sso.md` matches.

## Comments

Claude, 2026-12-09: request tracking moved here from 02. Exempting the callback from CSRF without it would have
opened login CSRF.
