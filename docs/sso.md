# SSO (LDAP and SAML)

`SSOService` (`internal/service/sso_service.go`, with `sso_ldap.go`, `sso_saml.go` and `sso_provision.go` beside it)
signs users in through a corporate directory (LDAP) or an identity provider (SAML 2.0). A superadmin configures each
provider at `/admin/sso`; the settings live in `sso_configs` (migration 106), one row per provider, with the provider's
settings as JSONB. Sign-in links an account through `users.sso_provider` and `users.sso_id`, which are unique together.
For how the sessions, 2FA and confirmation prompts treat SSO accounts, see [access-control](./access-control.md).

## Settings

A provider turns on only when the settings sign-in needs are saved (`model.SSOSettingsReady`), and a save cannot clear
one of them while the provider is on (`ErrSSOIncomplete`). Saving leaves the provider on or off; the switch on its card
(`POST /api/v1/admin/sso/{provider}/enabled`) changes that alone. Saving and switching both ask the superadmin to
confirm with their password (and 2FA code), because whoever controls the directory or IdP can sign in as its users.

| Provider | Required                                      | Optional                                             |
| -------- | --------------------------------------------- | ---------------------------------------------------- |
| LDAP     | `host`, `bind_dn_tmpl`                        | `port` (389), `base_dn`, `use_tls`, group mapping    |
| SAML     | `entity_id`, `sso_url`, `acs_url`, `idp_cert` | `nameid_format`, `allow_idp_initiated`, `encryption` |

`bind_dn_tmpl` holds one `%s`, for example `uid=%s,ou=people,dc=example,dc=com`. `idp_cert` is the IdP's signing
certificate, base64 with no PEM header. `acs_url` is Cloudzilla's own `/auth/saml/callback` URL as the IdP will reach
it. The SAML options are described under [NameID format](#nameid-format),
[IdP-initiated sign-in](#idp-initiated-sign-in) and [Encrypted assertions](#encrypted-assertions); a save with any other
value is refused (`ErrSSOInvalidSetting`). The LDAP options are under [Group mapping](#group-mapping) and
[Periodic sync](#periodic-sync); a refused LDAP save shows its own reason (`SSOSettingError`).

## LDAP

`POST /auth/ldap` (`username`, `password`) calls `AuthenticateLDAP`:

1. Escapes the username per RFC 4514 and interpolates it into `bind_dn_tmpl`.
2. Refuses an empty password, which some directories treat as an anonymous bind, then performs a simple bind as that DN.
   There is no search step: the template alone decides which DN signs in.
3. Uses the bind DN as the account's `sso_id`.

The directory returns no email, so a new account gets `<username>@ldap.local`.

### Group mapping

`group_map` holds one `role: group DN` per line, where the role is `superadmin` or `user`. The role comes first because
a DN may hold a colon. A save checks every line, refuses a group mapped twice, and stores the lines trimmed. Because the
groups are read from the account's own entry, a mapping needs a `bind_dn_tmpl` that makes a DN (one with an `=`); a UPN
template such as `%s@corp.example.com` is refused.

While the mapping is set, the Directory decides the instance role of every LDAP account, both ways:

- After a successful bind, sign-in reads `memberOf` from the bound DN with a base-scope search (filter
  `(objectClass=*)`, so no user input reaches a filter). It reads as the sync account when one is saved, since a
  directory may hide `memberOf` from the user's own bind, and otherwise over the user's own connection.
- A member of any `superadmin` group is promoted; anyone else is demoted. A `user` line grants nothing beyond no line at
  all: it records that the group was considered. Only direct membership counts, as `memberOf` lists it (nested groups
  are out of scope). DNs compare case-insensitively, ignoring spaces around `,` and `=`.
- A promotion or demotion is recorded in the audit log as `sso.ldap.promote` or `sso.ldap.demote` (actor `ldap`, with
  the source, the reason and the matched groups). A change made at `/admin/users` is undone at the next sign-in or sync;
  the settings page says so while a mapping is saved.
- The last active superadmin is never demoted (`ErrLastSuperadmin`, logged), and a suspended account is not promoted.
- A failed lookup (a search error, an unreachable or refusing sync account) changes nothing and does not block the
  sign-in. A search that succeeds but returns no entry counts as failed: that is how an access-control rule answers.

OpenLDAP fills `memberOf` only with the `memberof` overlay; Active Directory always does. Sign-in can't tell a hidden
`memberOf` from an empty one, so without a sync account the user's own bind must be able to read it, or every LDAP
superadmin is demoted at their next sign-in. Likewise, sync trusts the sync account's view: give it read access to every
LDAP account's entry, since one it can't see is demoted as not found. A mapping with only `user` lines demotes every
LDAP superadmin.

### Periodic sync

With `sync_bind_dn`, a sync password and `sync_interval_minutes` (0 or blank is off, otherwise 5 to 10080), roles follow
the Directory without a sign-in. Without a sync account, roles change at sign-in only. The page says what 0 means beside
the field, and every LDAP example sits under its field (`ssoExample`) rather than in a placeholder, so it stays while
you type.

- The sync password is sealed by `secretbox` (purpose `ldap-sync-password`) and stored base64 in the `sso_configs` JSONB
  as `sync_password`; saving one needs `security.secret_key`. The page never renders it: the field stays empty, its
  placeholder says whether one is saved, and a blank field keeps it. Clearing `sync_bind_dn` drops it. A save that keeps
  a saved password but changes host, port or TLS is refused until the password is typed again, so a saved password goes
  only where it was saved for. A sync interval needs a group mapping and a sync account.
- `RunLDAPSync` checks every minute and runs when the interval has passed, and once at startup. A failed run is retried
  5 minutes later. Each instance keeps its own schedule; `pg_try_advisory_xact_lock` stops two runs overlapping.
- A run binds once as the sync account, checks that it can read every mapped `superadmin` group (a group it can't see
  ends the run: OpenLDAP answers `noSuchObject` for an entry hidden from the reader as for a missing one), and reads
  `memberOf` and `userAccountControl` from every LDAP account's `sso_id` over that connection, before changing anything.
  An account the Directory reports as `noSuchObject` (32), or that Active Directory marks disabled (bit 2 of
  `userAccountControl`), is demoted, never suspended. Any other error (connection, bind, any other result code) ends the
  run with no role changed.
- A run that would demote every active LDAP superadmin is abandoned and audited as `sso.ldap.sync_abandon`: a moved or
  renamed group is likelier than intent. Demote the last one by hand, or let their next sign-in do it.

### Test connection

`POST /admin/sso/test` (`provider` and the settings form's fields) tries the settings as typed and saves nothing. It
asks for the same password and 2FA confirmation as a save, because it binds with the saved sync password and makes the
server connect where the form says. The answer is a list of checks, each passed or failed.

- LDAP: connects, binds as the sync account, and, with a test username and password typed for the test alone, signs in
  as that user and shows the role their groups would give under the typed mapping. A typed sync password is used as is;
  the saved one only when host, port and TLS equal the saved ones, and a check says when it was withheld.
- SAML: checks the entity ID, that both URLs are absolute `http`/`https` URLs, and that the certificate parses and is
  valid now. With an IdP metadata URL, it fetches the metadata (15 seconds, 1 MiB) through repository import's guarded
  HTTP client, so a private address is refused unless `import.allow_local_networks` is on, and compares the
  `IDPSSODescriptor`'s signing certificates and HTTP-Redirect `SingleSignOnService` with the form. The metadata is not
  imported into the settings.

## SAML

`GET /auth/saml` redirects to `sso_url` with a deflated `AuthnRequest` (HTTP-Redirect binding) and the `next` path as
`RelayState`, which is dropped above the binding's 80-byte limit. The IdP posts to `POST /auth/saml/callback`, which is
exempt from CSRF because that cross-site POST carries no token: the signed assertion is the credential.
`HandleSAMLCallback` accepts the response only if:

- the status is success and the assertion's signature verifies against `idp_cert` (see Signature below);
- `NotBefore` and `NotOnOrAfter` hold (an assertion with no expiry is valid for 5 minutes);
- an `AudienceRestriction` names `entity_id` (a missing one fails too);
- a bearer `SubjectConfirmationData` has a `Recipient` equal to `acs_url`, a `NotOnOrAfter` still ahead, and an
  `InResponseTo` naming a request this instance made (see Request tracking below), or none when IdP-initiated sign-in is
  allowed;
- it carries a `NameID`, which becomes the `sso_id`, and its format is not transient;
- neither the assertion ID nor the request has been used before (`saml_used_assertions`, migration 037). Both are
  claimed with a single insert, so concurrent posts of one response sign in once.

### Request tracking

The `AuthnRequest` ID carries its expiry (15 minutes) and an HMAC keyed from the JWT secret, so no pending requests are
stored. Only the `InResponseTo` inside the signed assertion counts. When `acs_url` is `https` or `auth.cookie_secure` is
on, a `SameSite=None; Secure` cookie also ties the request to the browser that started it, so an attacker can't hand
their own response to someone else's browser. Over plain HTTP a browser won't send such a cookie, and that tie is
absent.

### IdP-initiated sign-in

An unsolicited response, one whose subject confirmation has no `InResponseTo`, is refused unless `allow_idp_initiated`
is `true` (off by default). With it on, such a response signs in: there is no request to tie to a browser, so only the
assertion ID is claimed against replay. An `InResponseTo` that is present must still verify. `RelayState` is the
post-sign-in destination only as a local path (`safeNextPath`); anything else lands on `/`.

Turning it on opens login CSRF: anyone with an account at the IdP can get a response for themselves and post it from a
page of their own, signing a visitor's browser in to Cloudzilla as the attacker. The settings page warns of it.

Confirmation by SAML ("Confirm with single sign-on") always needs a response to its own request, whatever the setting
(`SAMLCallback.Reauth`).

### NameID format

`nameid_format` is `unspecified` (the default), `emailAddress` or `persistent`. Unspecified sends no `NameIDPolicy` and
leaves the choice to the IdP; the other two send `<samlp:NameIDPolicy Format="…" AllowCreate="true"/>` and list the
format in SP metadata. A `transient` NameID is refused whatever the setting, because it changes on every sign-in and
each one would create a new account. The `NameID` is the `sso_id` that links an account, so changing the format (at
either end) changes it and orphans the accounts already linked; the settings page says so.

### Encrypted assertions

`encryption` is `off` (the default), `optional` (plain and encrypted assertions both accepted) or `required` (a plain
assertion is refused). Off refuses an encrypted assertion.

Turning it on needs `security.secret_key` (`ErrSSONoSecretKey` otherwise). The first save with it on generates a
3072-bit RSA keypair and a self-signed certificate: `sp_enc_cert` holds the certificate as base64 DER and `sp_enc_key`
the PKCS #8 private key sealed by `secretbox` (purpose `saml-encryption-key`), both in the `sso_configs` JSONB, with no
migration. Later saves keep the keypair, including through off and on again, and a submitted form can't replace it. A
key sealed under a different `security.secret_key` can't be opened and is replaced on the next save, so the IdP needs
the new certificate. The settings page shows the certificate while encryption is on, and SP metadata publishes it as
`<md:KeyDescriptor use="encryption">` with its `EncryptionMethod`s, GCM first.

Decryption is XML Encryption on the standard library and etree (`sso_saml_xmlenc.go`), with no extra dependency:

| What          | Accepted                                                                     | Refused                      |
| ------------- | ---------------------------------------------------------------------------- | ---------------------------- |
| Data          | AES-128-GCM, AES-256-GCM; AES-128-CBC, AES-256-CBC only in a signed Response | 3DES, AES-192, anything else |
| Key transport | `xmlenc#rsa-oaep-mgf1p` and `xmlenc11#rsa-oaep`, with their digest and MGF   | RSA 1.5 (`xmlenc#rsa-1_5`)   |

- CBC is decrypted only after the `Response`'s own signature verifies against `idp_cert`, under the same policy as an
  assertion's (one signature, a reference to the Response's ID, no SHA-1), and only from the bytes that signature
  covered ([ADR 7](./adr/0007-saml-cbc-needs-a-signed-response.md)). There is no switch to allow unsigned CBC.
- The `EncryptedKey` may sit in `EncryptedData`'s `KeyInfo` or beside `EncryptedData`; up to 4 are tried. A key that
  fails to unwrap is replaced by a random one, so it fails the same way as bad data.
- `Assertion` and `EncryptedAssertion` count together: a response with anything but exactly one is refused, before and
  after decryption.
- The decrypted assertion takes the namespace declarations in scope where the `EncryptedAssertion` was, then goes
  through the same signature policy and checks as a plain one: an unsigned assertion is refused even when encrypted.
- Every decryption failure is `errSAMLDecrypt`; the browser sees "SAML authentication failed." as for any other refusal.

The username comes from the first of `uid`, `username`, `sAMAccountName` or the `…/claims/name` attribute, falling back
to the `NameID`. The email comes from `email`, `mail`, `emailAddress` or the `…/claims/emailaddress` attribute, falling
back to the `NameID`. `GET /auth/saml/metadata` serves the SP metadata (ACS location, `WantAssertionsSigned="true"`, the
NameID format and the encryption certificate when set). SAML group mapping is not supported.

### Signature

`verifySAMLResponse` checks the signature with [goxmldsig](https://github.com/russellhaering/goxmldsig) (exclusive C14N
and the enveloped-signature transform), so a response from a real IdP such as Keycloak verifies whatever prefixes it
uses or where it declares them. Keep goxmldsig at v1.6.1 or later: v1.6.0 and earlier have security advisories. Only a
signature on the assertion signs it in: a signed `Response` around an unsigned assertion is refused. (A Response
signature is checked as well only to decrypt CBC; see Encrypted assertions.) Before the library runs, Cloudzilla refuses
a response that:

- has anything but exactly one `Assertion` or `EncryptedAssertion`, which must be a direct child of `Response`;
- carries more than one `Signature` on the assertion, or a `Signature` with more than one `Reference`;
- has a `Reference/@URI` that is not exactly `#<assertion ID>` (the library also accepts `""`);
- uses SHA-1 for the signature or the digest (the library accepts it).

Claims are read from the element the library returns, never from the response as received. The certificate in the
signature must be `idp_cert` itself and valid at the time of the check; there is no chain building. The library stops
after 1000 XML elements, so an assertion with about 500 attributes or more is refused ("traversal limit reached"); 480
verify.

## Accounts

`findOrProvisionUser` runs for both providers:

1. An account already linked to the `(provider, sso_id)` pair signs in.
2. Otherwise an account that owns the email is **not** linked: the sign-in fails and the user must sign in another way.
   Only the IdP operator vouches for the address, so it never counts as proof of ownership.
3. Otherwise a new account is created (`ProvisionSSOUser`), with no password, if `allow_registration` is on; if it is
   off, sign-in fails with `ErrRegistrationDisabled`. The username is the asserted one lowercased, with other characters
   replaced by `_` and fitted to the owner-name rule.

Both providers refuse when `allow_login` is off (`ErrLoginDisabled`), and a suspended account gets
`ErrAccountSuspended`. A user with 2FA on is sent to `/auth/2fa` before the session starts.

An LDAP or SAML account can have [passkeys](./access-control.md#passkeys), for the 2FA prompt and for confirming
changes. It can't sign in with one: that would skip the directory, which decides whether the account may still sign in
and which role it has. The login page then names the provider to use.

## Routes

| Method   | Path                                   | Notes                                                            |
| -------- | -------------------------------------- | ---------------------------------------------------------------- |
| GET/POST | `/admin/sso`                           | Settings page and save; superadmin                               |
| POST     | `/admin/sso/test`                      | Test connection; superadmin, confirmed, saves nothing            |
| POST     | `/api/v1/admin/sso/{provider}/enabled` | `enabled=true\|false`; 422 until the required settings are saved |
| POST     | `/auth/ldap`                           | `username`, `password`; rate-limited per IP                      |
| GET      | `/auth/saml`                           | Redirect to the IdP                                              |
| POST     | `/auth/saml/callback`                  | Assertion consumer service                                       |
| GET      | `/auth/saml/return`                    | Where a SAML confirmation lands before returning to its page     |
| GET      | `/auth/saml/metadata`                  | SP metadata XML                                                  |
