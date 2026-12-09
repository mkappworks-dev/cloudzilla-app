# Phase 19.1: LDAP and SAML improvements

Created: 2026-12-09
Category: enhancement
Status: ready-for-agent

## Problem

SSO accounts can't get their instance role from the Directory, IdPs that encrypt assertions can't be used, NameID format
can't be chosen, IdP-initiated sign-in is undefined, and a superadmin can't try settings without saving them. Four
defects exist today:

1. The CSRF middleware refuses the IdP's cross-site POST to `/auth/saml/callback`, so SAML sign-in and SAML
   confirmation fail against a real IdP. Router tests hide it by adding a CSRF token.
2. The replay check and the replay record are separate statements, so two concurrent posts of one response both sign in.
3. `InResponseTo` is never checked, so unsolicited responses are accepted although the docs say SP-initiated only.
4. Only the handler rejects an empty LDAP password; a new caller could make an unauthenticated bind (RFC 4513 §5.1.2).

## Decisions

### Fixes (own PR, first)

- Exempt exactly `POST /auth/saml/callback` from CSRF. The signed assertion is the credential.
- Record an assertion ID with one insert that reports whether it was new.
- Reject an empty password in the service, for sign-in and for confirmation.
- Require a bearer `SubjectConfirmationData` whose `Recipient` equals `acs_url` and whose `NotOnOrAfter` holds.

### Request tracking and IdP-initiated sign-in

- The `AuthnRequest` ID is random, carries its expiry and is HMAC-signed with a key derived from the JWT secret. A
  response's `InResponseTo` must verify, be unexpired and be unused; used IDs go in `saml_used_assertions`. No migration.
- With `auth.cookie_secure` on, the request is also bound to the browser by a short `SameSite=None; Secure` cookie. On
  plain HTTP there is no binding.
- `allow_idp_initiated` (default off): without it a response with no `InResponseTo` is refused. With it, `RelayState` is
  honoured only as a safe local path. The settings page names the login-CSRF risk.
- Confirmation by SAML ("Confirm with single sign-on") always needs a matching request.

### NameID format

- `nameid_format`: unspecified (default, sends no `NameIDPolicy`), emailAddress, persistent. A response whose NameID
  format is transient is refused. The page warns that changing the format can orphan linked accounts.

### Encrypted assertions

- `encryption`: `off` (default), `optional`, `required`. Turning it on needs `security.secret_key`; the Instance then
  generates an RSA keypair, stores the private key sealed in the `sso_configs` JSONB and publishes the certificate in SP
  metadata as `KeyDescriptor use="encryption"`, GCM listed first.
- Hand-rolled XML-Enc on stdlib and etree; no new dependency. Data: AES-128/256-GCM always, AES-128/256-CBC only when the
  `Response` signature verified first (ADR 7). Key transport: RSA-OAEP, both `rsa-oaep-mgf1p` and `xmlenc11#rsa-oaep`
  with their digest and MGF. RSA 1.5 and 3DES refused.
- Exactly one assertion, counting `Assertion` and `EncryptedAssertion` together. The decrypted assertion goes through the
  same signature policy as a plain one. One generic error to the client for every decryption failure.

### LDAP group mapping

- `group_map`: group DN to `superadmin` or `user`. Groups are read from `memberOf` on the user's own entry (base-scope
  search); only direct memberships count.
- While it is non-empty the Directory decides the role of LDAP accounts, promoting and demoting, at each sign-in. A
  manual change at `/admin/users` is undone; the page says so.
- The last active superadmin is never demoted. A lookup error changes nothing and does not block sign-in. Every change is
  audited.

### Periodic sync

- `sync_interval_minutes` (0 off, minimum 5), `sync_bind_dn` and a password sealed with `security.secret_key`. Without a
  sync account, roles change at sign-in only.
- A user the Directory reports as not found, or AD-disabled (`userAccountControl` bit 2), is demoted, never suspended.
  Connection, bind and server errors change nothing. A run that would demote every LDAP superadmin is abandoned.

### Test connection

- `POST /admin/sso/test` tests the submitted values without saving. It takes the password/2FA confirmation. A stored
  password is used only when host, port and TLS equal the saved ones.
- LDAP: bind with the sync account, or with test credentials typed for the test. SAML: validate certificate and URLs,
  and, if a metadata URL is typed, fetch it and compare its certificate. The fetch uses the guarded HTTP client that
  repository import uses.

## Testing

Test behaviour through the router and `SSOService`, with the existing fake LDAP server and SAML response fixtures. The
callback test posts with no cookie and no token. Encryption and group lookup are also checked by hand against Keycloak
and OpenLDAP in Docker.

## Out of scope

SP-signed requests, single logout, SAML group mapping, nested groups, group search by `member`, PROXY protocol, and
importing IdP metadata into the settings.

## Sources

- XML Encryption 1.1 §6.1: https://www.w3.org/TR/xmlenc-core1/
- SAML errata 05 E93: http://docs.oasis-open.org/security/saml/v2.0/errata05/os/saml-v2.0-errata05-os.html
- SAML Profiles §4.1: https://docs.oasis-open.org/security/saml/v2.0/saml-profiles-2.0-os.pdf
- RFC 4511, RFC 4513
