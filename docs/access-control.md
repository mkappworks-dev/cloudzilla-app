# Access Control — Authentication, Authorization, Roles & Permissions

Git LFS routes follow the same Repository roles and token scopes as Git transport; see
[git-lfs](./git-lfs.md#authentication-and-access).

## Authentication Methods

| Method                | Mechanism                                                                                                              | Where                                    |
| --------------------- | ---------------------------------------------------------------------------------------------------------------------- | ---------------------------------------- |
| Form login            | Email + password → JWT cookie (`cz_token`)                                                                             | `POST /login`                            |
| API login             | Email + password → JWT in cookie + JSON body; `401 totp_required` if TOTP is on                                        | `POST /api/v1/auth/login`                |
| Google OAuth          | OAuth 2.0 code flow → JWT cookie                                                                                       | `GET /auth/google` → callback            |
| LDAP                  | Bind + search → JWT cookie                                                                                             | `POST /auth/ldap`                        |
| SAML SSO              | SP-initiated (IdP-initiated when allowed), ACS callback → JWT cookie                                                   | `GET /auth/saml` → callback              |
| Passkey               | WebAuthn signature checked against a stored public key → JWT cookie; no TOTP step                                      | `POST /auth/passkey`                     |
| Personal Access Token | `Authorization: Bearer <token>` header; HTTP Basic password for git                                                    | Scoped API endpoints (below)             |
| OAuth App Token       | `Authorization: Bearer <token>` header                                                                                 | Scoped API endpoints (below)             |
| SSH Public Key        | Key fingerprint lookup in `ssh_keys`/`deploy_keys`                                                                     | Git SSH transport                        |
| Device login          | `cz auth login`: code typed at `/login/device`, approved with the confirmation factors, token minted at the first poll | `/login/device`, `/api/v1/auth/device/*` |
| TOTP 2FA              | 6-digit code, or a passkey, after any web sign-in but one by passkey                                                   | `POST /auth/2fa/verify`                  |

Emails match case-insensitively everywhere: login, Google OAuth linking to an existing account by email, invites, and
the existing-account check that makes LDAP and SAML refuse to auto-link. The `users_email_lower_key` index enforces it.

A superadmin sets LDAP and SAML up at `/admin/sso`. Saving a provider's settings leaves it on or off; the switch on its
card (`POST /api/v1/admin/sso/{provider}/enabled`) turns it on or off on its own. It won't turn on until the settings
sign-in needs are saved (`model.SSOSettingsReady`: LDAP needs a host and bind DN template; SAML an entity ID, IdP SSO
URL, ACS URL and certificate), and a save can't clear one of them while the provider is on (`ErrSSOIncomplete`). LDAP
group mapping, periodic role sync and the test-connection check are in [sso](./sso.md#group-mapping), as are
[SCIM](./sso.md#scim), which lets the identity provider create and suspend accounts, and
[mapping its groups to teams](./sso.md#mapping-groups-to-organizations-and-teams).

Usernames and organization names follow one rule and share one case-insensitive namespace; see [Usernames](#usernames).

Repository names (`service.ValidateName`) use letters, digits, `.`, `-` and `_` and start with a letter or digit. New
repositories can't end in `.wiki`; see [api-reference](./api-reference.md) for repositories named that way before the
reservation.

### Return path after sign-in

A signed-out HTML request is redirected to `/login?next=<request URI>`. Every sign-in route redirects to `next` on
success, once `safeNextPath` accepts it: it must be a rooted same-site path, and it may not start with `//`, hold a
backslash before any `?`, or contain control characters. Anything else goes to `/`.

| Flow     | How `next` survives                                               |
| -------- | ----------------------------------------------------------------- |
| Password | Hidden `next` input on the login form                             |
| TOTP     | `/auth/2fa?next=…`, then a hidden input on the code form          |
| Passkey  | Hidden `next` input on the passkey form                           |
| LDAP     | Hidden `next` input on the LDAP form                              |
| Google   | `oauth_next` cookie, set by `/auth/google?next=…`                 |
| SAML     | `RelayState`, dropped when it exceeds the binding's 80-byte limit |

### Two-factor authentication

TOTP is opt-in per user, from the Security tab of `/settings`. The password, LDAP, Google and SAML routes all end in
`signIn` (`auth_page_handler.go`). For a user with TOTP on, it sets a five-minute `cz_totp_pending` cookie and redirects
to `/auth/2fa` instead of issuing `cz_token`; `VerifyTOTP` starts the session once a code or backup code checks out.
Both tokens are JWTs signed with `auth.jwt_secret`, told apart by their `typ` claim: `session` for `cz_token`,
`2fa_pending` for `cz_totp_pending`. The auth middleware refuses any `typ` but `session` (a session minted before the
claim existed has none and still counts), and `TOTPService.ParsePendingToken` accepts only `2fa_pending`. Every web
session starts in `startSession`, which records the `login` audit event.

With TOTP on, `/auth/2fa` also takes a [passkey](#passkeys) instead of the code. Having a passkey doesn't turn the
prompt on.

`VerifyTOTP` checks the code with `ReauthService.CheckSecondFactor`, which draws on the per-user failure limit of
[confirmations](#confirming-sensitive-actions). After five wrong codes or backup codes in 15 minutes, the page refuses
even the right code for the rest of the window, so a stolen password can't guess its way past 2FA.

Turning TOTP on needs the password as well as a code from the new authenticator: a code enrolled from a stolen session
would lock the owner out at their next sign-in. Turning it off needs the password and a current code. A passkey does
instead of the password, and of the code when turning it off. Both mail the account a notice.

**Lost authenticator.** A superadmin turns 2FA off for another account with `reset-2fa` under
[Managing accounts](#managing-accounts). A sole superadmin, who can't use that on their own account, recovers from the
server instead:

1. `cz-admin reset-2fa <username>` turns 2FA off ([CLI reference](./configuration.md#cz-admin-reset-2fa)). It writes
   `admin.user.2fa_reset` with no actor ID and the actor name `cz-admin`, and mails the security notice. Passkeys stay;
   the command says so and names [`cz-admin remove-passkeys`](./configuration.md#cz-admin-remove-passkeys).
2. If the password is lost too, `cz-admin password-reset-link <username>` prints a link (see
   [Resetting a forgotten password](#resetting-a-forgotten-password)). Neither command bumps `session_version`, so the
   link survives the reset in either order.
3. Sign in, turn 2FA back on from Settings, and, if the old device might be in someone else's hands, use **Sign out
   other sessions** (see [Ending sessions](#ending-sessions)).

Google and SAML users get the prompt too, even when the IdP enforces its own MFA. Cloudzilla can't tell whether it did:
it neither requests nor checks a SAML `AuthnContext`, and Google's userinfo doesn't say. Because TOTP is opt-in, only
users who enrolled are asked, so a user whose IdP already handles MFA can leave it off. Gitea and GitLab make the same
default, with a per-provider bypass that Cloudzilla doesn't have yet.

`POST /api/v1/auth/login` has no second step. After the password and `AllowLogin` checks, it refuses a user with TOTP on
with `401 {"error":"totp_required"}`: no `cz_token`, no token in the body, and no `login` event. API clients of such
users authenticate with a personal access token instead. The endpoint accepts no TOTP code on purpose: a code field
would add a second place to guess codes while giving nothing a PAT doesn't. A passkey isn't accepted there either.

### Passkeys

A passkey is a WebAuthn credential on a user's phone, computer or security key. `PasskeyService` runs the ceremonies
with `go-webauthn`; `passkeys.js` calls the browser. A user keeps up to 20 (`model.MaxPasskeysPerUser`), added, renamed
and removed under Settings → Security → Passkeys. Adding and removing one needs a
[confirmation](#confirming-sensitive-actions), mails the account a notice and writes `user.passkey.add` or
`user.passkey.remove`; renaming does none of that.

**What one is good for.** Every ceremony requires user verification (a PIN, fingerprint or face) and a passkey the
device can find by itself, so one passkey is two factors: having the device and unlocking it.

| Use                    | What it replaces                                                      | Where it isn't accepted                                                           |
| ---------------------- | --------------------------------------------------------------------- | --------------------------------------------------------------------------------- |
| Signing in             | The email, the password and the TOTP code                             | LDAP and SAML accounts, which would skip the directory's own check and role sync  |
| The `/auth/2fa` prompt | The TOTP or backup code                                               | —                                                                                 |
| A password reset link  | The TOTP or backup code                                               | Accounts without 2FA, whose link needs no code                                    |
| Confirming a change    | The password and the code, or whatever else the account confirms with | Changing the password, connecting or disconnecting Google (`ConfirmWithPassword`) |

A passkey sign-in still goes through suspension and `allow_login`, and writes `login` with `method: passkey`; at the 2FA
prompt the entry has `second_factor: passkey`. The refusals that depend on the account come only after the signature
checks out, so they tell a stranger nothing.

A Google account can sign in with its passkey after Google has disabled it, as its tokens and SSH keys keep working too.
When someone leaves, [suspend](#suspended-accounts) the account.

No account depends on a passkey ([ADR 0018](./adr/0018-no-account-depends-on-a-passkey.md)): adding one turns nothing
on, and every other way to sign in keeps working. Changing or resetting the password keeps passkeys, as it keeps tokens
and SSH keys, and the notice says so.

**The address.** A passkey belongs to one hostname, taken from
[`server.base_url`](./configuration.md#passkeys-and-the-base-url) and stored with it (`passkeys.rp_id`, migration 211).
Passkeys need an https address with a full hostname, or `localhost`; with any other, they are off: the server logs one
warning at startup and `/admin/settings` shows it, the login button is gone, and Settings lists the passkeys a user has
but adds none. After a change of hostname, older passkeys stay listed as unusable, count as no factor anywhere, and work
again if the old address comes back; `/admin/settings` counts them. On a page opened at another address than
`server.base_url`, the browser would refuse, so the button gives way to a link to the right one.

**Challenges.** `passkey_challenges` holds each one by its SHA-256 for 5 minutes. An answer uses it up, so it counts
once, and only for the purpose and user it was made for. A sign-in challenge has no user, so it is tied to the browser:
the options response sets a `cz_passkey` nonce cookie (HttpOnly, SameSite=Strict) that must come back with the answer,
which stops someone from posting their own answer in a visitor's browser. The registration challenge carries the
confirmation: only a confirmed request gets one. It is used up in the transaction that stores the passkey, under a lock
on the user that removing passkeys takes too, so a passkey being added while an admin removes them all isn't left
behind.

**Copied passkeys.** A device that counts its signatures must send a higher number each time. If the number doesn't
rise, the passkey may have been copied: the attempt is refused and `user.passkey.clone_suspected` goes to the audit log.
Synced passkeys always send 0, which is accepted.

**Limits.** A signature can't be guessed, so a refused passkey isn't counted among the five wrong attempts, and a
passkey still works while those are used up. The routes that need no session (`/auth/passkey` and
`/api/v1/auth/passkey/*`) share 60 requests per 15 minutes per client IP, two for each sign-in.

**A lost device.** The user signs in another way and removes the passkey. A superadmin removes all of an account's
passkeys with `remove-passkeys` under [Managing accounts](#managing-accounts), and an operator with
[`cz-admin remove-passkeys`](./configuration.md#cz-admin-remove-passkeys). Resetting 2FA leaves passkeys alone, and
removing passkeys leaves 2FA and sessions alone.

### Confirming sensitive actions

A session is a bearer credential, so anything that adds a way in that outlives it needs the account's own factors as
well, whether the way in is for the session's holder or for someone they name. `ReauthService.Confirm` checks a
`password` form field when the account has a password, and a `code` field (the TOTP code) when 2FA is on. An account
with neither confirms with `email_code`, a code emailed to it. A [passkey](#passkeys), in the `passkey` field, confirms
by itself in place of all of these. It applies to:

- changing the email address on `/settings/profile` (other profile fields save without it);
- changing the password, and turning 2FA on or off (see [Two-factor authentication](#two-factor-authentication) and
  [Changing the password](#changing-the-password)); changing the password takes no passkey;
- creating a personal access token (`POST /api/v1/user/tokens`);
- adding an SSH key (`POST /api/v1/user/keys`, form or JSON);
- adding or removing a passkey;
- approving an OAuth app on the consent page (`POST /oauth/authorize` with `action=approve`; denying needs nothing);
- approving a device login on `/login/device/confirm` (`POST /login/device/approve` with `action=approve`; denying needs
  nothing);
- connecting or disconnecting Google, which also refuse a passkey and accounts without a password
  (`ConfirmWithPassword`);
- adding a repository collaborator, deploy key or webhook, or an organization webhook (form fields, or `password`,
  `code` and `passkey` in the webhook JSON body);
- transferring a repository or an organization (requesting it; the user who accepts a repository needs nothing more,
  since they gain it rather than give it away);
- making someone an organization owner, by adding them as one or promoting a member. Adding a plain member and demoting
  an owner need nothing, since members get no repository until they're added to it. The owner check runs first, so a
  non-owner's request doesn't spend an attempt;
- making a private repository public (making one private needs nothing);
- renaming a repository, an organization or an account, and releasing a held former username;
- deleting a repository, an organization or the account, and [deleting](./deleting.md) an issue, a pull request or a
  discussion;
- downloading an account export (`POST /settings/export/{id}/download`);
- superadmin changes: site settings, invitations, manual email verification, the LDAP and SAML configuration, including
  turning a provider on or off and testing its settings, every [account action](#managing-accounts),
  [creating an account](#creating-an-account) and [adding an organization owner](#adding-an-organization-owner).

Editing a webhook's events needs nothing: it can't point the webhook somewhere new.

Archiving a repository, deleting it and changing its visibility in either direction also take `confirm_name`, which must
equal the repository's name (`422` otherwise, or the dialog's error slot over HTMX). It is checked after the caller is
known to be allowed to act and before the password, so a typo doesn't spend one of the five attempts. A `repo:admin`
token skips the password but not the name.

Forms ask for these factors in the **Confirm it's you** dialog, not in fields beside the action.
`components.ConfirmIdentityDialog` is rendered once per page, when `Confirm.Any()`. A form marked
`data-confirm-identity="<button label>"` is intercepted at submit; the dialog asks for what the account has, then the
form is submitted again with `password`, `code`, `email_code` or `passkey` merged in, so handlers see the same fields as
before. An account with a usable passkey gets **Use a passkey** first and its other factors below; a form that takes no
passkey is marked `data-confirm-password`, which hides the button. An htmx refusal (`HX-Retarget` to the form's error
slot) is moved into the dialog; a native form that is refused redirects back with its usual error banner. Forms that
confirm only some of the time set the attribute only then: `x-bind:data-confirm-identity` on the profile form when the
email changed, and on the invite form when the role is `owner`. Three places keep inline fields: the password change,
where the current and new password belong together, and the OAuth consent and device approval pages, where the whole
page is the confirmation step. Enrolling 2FA asks for the password in the dialog, while the authenticator's 6-digit code
stays inline because it proves the new device and isn't a confirmation factor.

**Accounts without a password or 2FA** (created by Google, LDAP or SAML sign-up) confirm with what they sign in with:

- An **LDAP** account types its directory password, checked by binding as the DN it signs in with.
- A **Google** or **SAML** account chooses **Confirm with Google** (or single sign-on):
  `POST /settings/reauth/{provider}` sends it to sign in there again, with `max_age=0` for Google and `ForceAuthn` for
  SAML. The state is single-use, lasts 5 minutes and is bound to the account (`oauth_states` purpose `reauth`, migration
  096); for Google it must also come back to the browser that holds the `oauth_reauth_state` cookie. The callback checks
  that the provider signed in this same account (the Google ID, or the SAML user), never signs anyone in, and leaves a
  one-time code in an HttpOnly `cz_reauth` cookie. The next confirmed action in that browser uses it up; it lasts 10
  minutes. The SAML response arrives as a cross-site POST without the session, so the code goes to whichever browser the
  IdP authenticated as the account.
- When the instance can send email, any of these accounts except LDAP can also choose **Email me a code**
  (`POST /settings/confirm-code`). Codes go out at most once a minute and five times an hour, and the email warns the
  owner that someone asked.

Any of them can add a passkey and confirm with that from then on.

Codes, emailed or from a sign-in, are six digits, stored only as a bcrypt hash (`users.reauth_code_*`), work once, and
count wrong guesses against the same failure limit. A stolen session can't read the mailbox or sign in as the owner at
the provider. An account left with none of these, because the instance turned off its sign-in provider and has no email,
is refused (`reauth_unavailable`) rather than let through. Accounts without a password are also kept out of Google
linking by email (see [Google OAuth Sign-in](#google-oauth-sign-in)).

**Personal access tokens** are held to the scopes they were created with ([scopes](#token-scopes)). Only a token created
with **`repo:admin`** reaches, and skips the confirmation for, for administering repositories and organizations:
collaborators, deploy keys, webhooks, org owners, transfers and deletion (`confirmGrant`). OAuth apps can't be granted
`repo:admin`, and it admits only those routes, never the account's own settings, so such a token can't add a password,
key or token. Other tokens can't reach these routes at all, and a session JWT sent as a bearer token confirms like a
browser.

A `repo:admin` token is **bound to a signing key**, given when it's created: an SSH public key, either Ed25519, ECDSA or
RSA of 2048 bits or more, or a hardware key (`sk-ssh-ed25519`, `sk-ecdsa-sha2-nistp256`) that never leaves its security
key. Every request with the token must be signed with the private key, so whoever copies the token string, from a log, a
CI variable or a commit, can't use it. As in OpenSSH, a hardware key's signature must show it was touched, unless the
key was given with the `no-touch-required` option (for unattended use). Creating a `repo:admin` token takes the
password, an expiry within 90 days, and at least one **target**: a repository you manage (`owner/repo`) or an
organization you own (`org`). Each use mails the owner the request it made. Any token can be bound to a key the same
way; a bound token can't be used for git, which can't sign. See [signed requests](./api-reference.md#signed-requests)
for the format.

A token's targets (`access_tokens.targets`, migration 098) limit every request it makes that names a repository or
organization (`middleware.TargetAllows`): `/api/v1/repos/{owner}/{repo}/…` must match a repository target or an
organization target named `owner`, and `/api/v1/orgs/{org}/…` must match an organization target. The repository routes
outside `/api` that tokens can reach (Git over HTTP, Git LFS and generic package downloads) must match the same way as
`/api/v1/repos`. Anything else gets `403 {"error":"this token isn't allowed for that repository or organization"}`. An
organization covers its settings and every repository it owns, including ones added later. Targets are checked to exist
and to be the creator's to administer when the token is made; a repository that doesn't exist and one that isn't yours
are refused alike.

A token with targets creates repositories only in an organization that is itself a target; a repository target such as
`acme/site` doesn't allow creating in `acme`. `POST /api/v1/repos` and `POST /api/v1/repos/from-template` always create
in the caller's account, so `TargetAllows` refuses them. A fork names its destination in the request body, so its
handler refuses any destination that isn't an organization target, the caller's own account included. A transfer's
`new_owner` is held to the same rule, so such a token can't move a repository to a user.

A target is stored as a name with the id of what it named (`access_tokens.target_ids`, migration 146).
`AccessTokenService.Validate` looks the name up on each use, and a target whose name now belongs to nothing or to a
different id covers nothing. So a renamed, transferred or deleted target stops matching, and a repository or
organization that later takes the name isn't covered. A deleted repository keeps its path until a live one takes it, so
its token can still restore it. Migration 146 gave existing tokens the holder of each name at upgrade time, unless it
was created after the token. An older repository that had already been renamed or transferred onto a targeted path is
covered; re-create the token to be sure of what it names.

`authMW` and `optAuthMW` check a bound token's signature (`AccessTokenService.VerifySignedRequest`) before anything else
uses it, and fail closed when the validator can't check one. The signature covers the method, path and query, a Unix
timestamp within 5 minutes of the server's clock, a nonce, and the body's SHA-256. Each nonce is kept for 10 minutes
(`access_token_nonces`, migration 097), so a captured request can't be sent again. An auth middleware that finds claims
already set by an outer one passes the request on rather than checking it twice; routes under `optAuthMW` that add
`authMW` would otherwise find their nonce spent.

What's left is the machine that holds the private key. Whoever controls it can sign, but only within the token's
targets; a hardware key keeps the key from being copied off it, and its touch requirement keeps it from being used
unattended. Keep a software key out of the repository, separate from the token, and revoke the token if that machine is
compromised.

A wrong password or code gets `403`, or the form's own error: a `profile_error=reauth_failed` redirect on settings, or
the error slot of a modal dialog (`HX-Retarget`), where a toast would sit behind the backdrop. Five failures within 15
minutes, counted per user across all of these actions and the `/auth/2fa` code page, block further attempts for the rest
of the window with `429` (`reauth_throttled`). This stops a stolen session from guessing the password. The counts live
on the user row (`reauth_failures`, `reauth_window_start`, migration 094), so every instance shares them. Each attempt
is claimed with one conditional `UPDATE` before the password is checked, so concurrent guesses can't get past the limit,
and a success gives its attempt back. The window runs from its first failure and doesn't slide. While the window is
spent, the identity dialog (`components.ConfirmIdentityDialog`) disables Confirm and says what is locked, why, and until
when (`components.ReauthLocked`: "in 12 minutes" beside the date and time, from `ReauthService.LockedUntil`): a refused
dialog request gets that notice in its error slot, and a page rendered during the lockout draws the dialog locked:
titled "Too many attempts", with Sign out and Reset password in place of the fields and Confirm. **Use a passkey** stays
and works. The dialog re-enables itself at that time.

### Device login

`cz auth login` gets its token through the device-code flow (RFC 8628). The JSON endpoints are in
[the API reference](./api-reference.md#device-login); this section is the browser half and its safety rules.

**Flow**

1. The CLI asks `POST /api/v1/auth/device/code` for a code and prints it. The URL it shows is `<base URL>/login/device`;
   no response or link carries the code.
2. The user opens `/login/device` and types the code from their own terminal. A signed-out visitor is redirected to
   `/login?next=/login/device` and returns to the empty entry page. A `user_code` query parameter is ignored.
3. `POST /login/device` (session and CSRF; field `user_code`) looks the code up. A match answers `303` to
   `/login/device/confirm` and sets the `cz_device_code` cookie. An unknown, expired or already answered code gets `400`
   with one generic message, so the page doesn't say which. Entry is limited to 50 requests an hour per user (`429`
   beyond), counted in process, so each instance of a multi-instance deployment counts alone.
4. `GET /login/device/confirm` (session) needs the cookie, otherwise it answers `303` back to `/login/device`. It shows
   the code, the device name labelled unverified, the requester IP and how long ago it asked, the requested scopes as
   pre-ticked boxes, and the confirmation fields for the account's factors.
5. `POST /login/device/approve` (session and CSRF) takes `action=approve|deny`, `scope` repeated, and the confirmation
   (`password`, `code`, `email_code` or `passkey`, or the `cz_reauth` cookie). The decision is one conditional `UPDATE`
   on a grant that is still pending and unexpired.
6. The CLI's next poll to `POST /api/v1/auth/device/token` mints the personal access token, once. The raw token never
   sits in the database.

The pages are session-only: `/login/device*` is not in the [scope allow-list](#token-scopes), so a PAT or OAuth token
gets `403`. They are not in `middleware/setup.go`, since no user can approve before setup completes. Every page sends
`X-Frame-Options: DENY`, `Content-Security-Policy: frame-ancestors 'none'` and `Cache-Control: no-store`. The device
name is untrusted input: the service strips control characters and caps it at 40 characters, and Templ escapes it on the
page and `html.EscapeString` escapes it in the email.

**The `cz_device_code` cookie** holds the user code between the entry and the confirm step, so a Google or SAML sign-in
that interrupts the flow can return to the confirm page. It is HttpOnly, `SameSite=Lax`, `Secure` when
`auth.cookie_secure` is on, `Path=/login/device`, and lives 15 minutes (the grant's lifetime). The code is never in a
URL or a form field. The value is server-signed: `base64url(userID|userCode|expiry)` plus an HMAC-SHA256 over it, keyed
from the JWT secret with a fixed domain-separation prefix, valid 15 minutes and bound to the signed-in user. A missing,
forged, expired or foreign cookie behaves exactly like no cookie (cleared, `303` to `/login/device`), so the confirm and
approve routes are no oracle for guessing codes, and a second user in the same browser can't use the first one's cookie.
Only a cookie signed for this user whose grant is gone (answered, expired or denied elsewhere) is told so: `410` with
the entry page and "That request expired or was already answered". The same `410` answers a decision that loses a race
inside the lookup window. Every request looks the grant up again and requires it pending and unexpired, and the decision
itself is atomic, so a replayed or stale cookie decides nothing. It is cleared on every outcome: a rejected code, a
missing grant, approval, denial, and sign-out.

**Approving and scopes**

- Approving needs the same confirmation as `POST /oauth/authorize`
  ([Confirming sensitive actions](#confirming-sensitive-actions)) and shares its limit: `403` for a wrong confirmation,
  `429` after five failures in 15 minutes. Denying needs none.
- Scopes can be narrowed, never widened. Submitted scopes outside the request are dropped, so a forged `repo:admin` is
  ignored; `repo:admin` is refused at code request too. At least one must remain, otherwise `400`. That check runs
  before the confirmation, so it doesn't spend an attempt.
- A failed confirmation re-renders the page with only the submitted scopes ticked.
- A grant answered between the lookup and the decision gets `410`. A grant already answered before the POST clears the
  cookie and redirects `303` to `/login/device`. `GET /login/device/approve` (where a provider sign-in lands after a
  failed approval) redirects `303` to `/login/device/confirm`.

**Audit and notice.** `user.device.approve` and `user.device.deny` are recorded with the approving user as actor and
`device`, `ip` and `scopes` as details. `POST /api/v1/auth/device/token` records `user.token.create` at the first
successful poll, with `source` `device login` and the token name. Approval also mails the account a security notice with
the device name, IP and scopes. The token appears in Settings → Access tokens, with its last-used date, and can be
revoked there.

**Threat model**

| Threat                                                                          | Mitigation                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| ------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Phishing: an attacker starts a flow and sends the victim the code               | The confirm page shows the device name, IP and scopes; the password (and code) is asked again; the owner is mailed; the token is revocable and its last-used date visible. **A residual risk remains, as with any device-code flow:** a user who types a code an attacker gave them, and then confirms with their own password, authorizes the attacker's device. Nothing on our side can tell the two terminals apart; the mitigations only make it noticeable and reversible. |
| Guessing a user code                                                            | Needs sign-in, and only `POST /login/device` (50 per hour per user) hands out a usable cookie: the cookie is signed and bound to the user, so the confirm and approve routes can't be used to probe codes, and the shared-browser case is covered by the user binding. About 34 bits against a few live codes.                                                                                                                                                                  |
| Polling brute force or a leaked `device_code`                                   | 256-bit value, hash-only storage, interval enforcement, token returned once. A leaked code is useless until a user approves, and an approved grant is consumed by the first poll.                                                                                                                                                                                                                                                                                               |
| Replay or double redemption                                                     | Conditional `UPDATE`s; dead states are terminal.                                                                                                                                                                                                                                                                                                                                                                                                                                |
| Scope escalation to `repo:admin`                                                | Rejected at code request and dropped at approval.                                                                                                                                                                                                                                                                                                                                                                                                                               |
| A link that carries the code (phishing, history, logs)                          | None exists; the user types the code after reading it from their own terminal.                                                                                                                                                                                                                                                                                                                                                                                                  |
| Spoofed device name                                                             | Shown as unverified, capped, stripped of control characters, escaped on the page and in the email.                                                                                                                                                                                                                                                                                                                                                                              |
| A cross-site `POST` to `/api/v1/auth/device/code` uses up one IP's grant budget | The endpoint is CSRF-exempt, so a page can make a visitor's browser spend that IP's 5 live grants or 20 requests an hour, for up to an hour. Low value; accepted.                                                                                                                                                                                                                                                                                                               |
| The code cookie planted from a sibling subdomain                                | The cookie is HMAC-signed and bound to a user id, so a planted value can't be forged, and one the attacker signed in with their own account carries their own id and is refused for anyone else. At most it replays the attacker's own code. Approving still needs the confirmation, and the page shows the code, the device and both IPs.                                                                                                                                      |
| The IP caps use different keys                                                  | The live-grant cap counts the exact IP, while the request limiter groups IPv6 addresses by /64.                                                                                                                                                                                                                                                                                                                                                                                 |

### Changing the password

Account settings → Security → **Change password** (`POST /settings/password`: `password`, `code` with 2FA,
`new_password`, `new_password_confirm`). `UserService.ChangePassword` checks the length (8 characters to 72 bytes)
before the confirmation, so a typo doesn't spend an attempt, then confirms with `ConfirmWithPassword`. One `UPDATE`
swaps the hash and bumps `session_version`, matching the hash that was confirmed: of two changes racing on the same old
password, only one goes through. Every session ends ([Ending sessions](#ending-sessions)) and the current browser gets a
fresh cookie, so someone else who knew the old password is signed out. The handler writes `user.password.change` to the
audit log, and the account is mailed a notice.

Accounts without a password (created by Google, LDAP or SAML sign-up) can't set one here: nothing could confirm it, and
a stolen session could otherwise add a password sign-in.

### Resetting a forgotten password

`PasswordResetService` sets a new password from a single-use link. The routes sit under `/auth/`, a reserved owner name,
so they can't shadow a user or org.

**Asking for a link.** With SMTP on, `/login` shows **Forgot password?**, which leads to `GET /auth/password/forgot`.
`POST` checks the address with `validEmail` and always renders the same "check your inbox" page. A background job
(`concurrency.Go`) then looks the address up: an unknown address or a suspended account gets nothing, an account with a
password gets a link (verified address or not), and an account without one gets a note naming how it signs in (Google,
or single sign-on), never a link. Neither the response nor its timing shows whether an account exists. An account is
mailed at most once per 5 minutes, enforced in the store's upsert so it holds across instances. The note counts too, and
so does a failed delivery. While a link an admin issued is still usable, the form sends nothing, so it can't cancel that
link. Without SMTP, `/login` still shows **Forgot password?**, and both forgot routes say the instance can't send email.
When the superadmin has set a recovery contact (`site_settings.recovery_contact`, from `/setup` or the **Account
recovery contact** card on `/admin/settings`), they show it with an **Email the administrator** or **Open the help
page** button; otherwise they name up to five active superadmins as links to their profiles
(`PasswordResetService.AdminContacts`) and say the instance has published no contact, so to ask whoever invited them or
reach an administrator outside Cloudzilla, or point at `cz-admin password-reset-link` when none can be read. While email
is off and no contact is set, `/admin/settings` and `/admin/users` show a warning linking to the contact card.

**Links.** `<server.base_url>/auth/password/reset/<token>`, where the token is 32 `crypto/rand` bytes,
base64url-encoded. `password_reset_tokens` (migration 105) keeps one row per account, so only the newest link works. The
row holds the token's SHA-256, the address it was sent to, the account's `session_version` at issue, who issued it
(`email`, `admin` or `cli`), `expires_at`, `used_at`, and `emailed_at` for the cooldown, which a manual link leaves
alone. An emailed link lasts 1 hour. One from `IssueLink` (the CLI or the admin action) lasts 24 hours, skips the
cooldown and replaces any outstanding link. A link works only while it is unused and unexpired, and the account isn't
suspended and still has a password, the same email and the same `session_version`. So a password change, **Sign out
other sessions**, an email change or another reset revokes it. Suspending bumps `session_version` too, so a link from
before a suspension stays dead after unsuspending. `middleware.Logger` logs the route pattern, not the token.

**Resetting.** `GET /auth/password/reset/{token}` only checks the link, because mail scanners fetch links, and shows a
form naming the account. `POST` checks, in order: that the confirmation matches and the length is 8 characters to 72
bytes; for a 2FA account, a [passkey](#passkeys), or a TOTP or backup code (`ReauthService.CheckSecondFactor`, so wrong
codes count against the per-user limit); then one transaction, with the user row locked first, re-checks the link,
spends it, sets the hash, bumps `session_version`, and, for an emailed link only, sets `email_verified_at` if it was
unset. Only the mailbox's owner could open an emailed link, but a link handed over by an admin proves nothing about the
address. A failed check leaves the link usable, though a valid backup code is spent as soon as it is checked. Both
respond with `Referrer-Policy: no-referrer` and `Cache-Control: no-store`. An expired link answers 410 and any other
unusable one 400. Success redirects to `/login?reset=done`, signs nobody in, writes `user.password.reset` (`issued_by`)
to the audit log, and mails the account a notice. Sign-in still asks 2FA accounts for a code. Passkeys, personal access
tokens, SSH keys and OAuth app grants keep working, and the notice says so and links to them.

**Issued by an admin.** A superadmin can issue a link from `/admin/users/{username}` (see
[Managing accounts](#managing-accounts)), with or without SMTP. The link is shown to the admin once and never emailed,
since the action is for users whose mail doesn't reach them. With SMTP on, the account is emailed a notice that an
administrator issued one, without the link. Refusals and the audit entry are under
[Managing accounts](#managing-accounts); a 2FA account still needs its code to use the link.

**From the CLI.** `cz-admin password-reset-link <username>` prints a 24-hour link to pass on by hand
([CLI reference](./configuration.md#cz-admin-password-reset-link)). It refuses accounts without a password and suspended
accounts, and writes `user.password.reset_link` to the audit log with no actor ID and the actor name `cz-admin`.

Both `POST` routes are limited to 10 requests per client IP per 15 minutes, each with its own budget.

### Ending sessions

Session JWTs are stateless, so each carries the user's `session_version` (claim `sv`, migration 093) from when it was
issued. With `middleware.WithSessionStates`, which the router passes to `authMW` and `optAuthMW`, every
JWT-authenticated request reads the user's current version and `is_superadmin`: one primary-key lookup
(`UserStore.SessionState`). The request is refused (`authMW`) or treated as signed out (`optAuthMW`) when the version
has moved on, the user no longer exists or is [suspended](#suspended-accounts). Otherwise the claims' `IsSuperadmin` is
replaced with the stored one, so a promotion or demotion applies on the user's next request without signing them out.
Tokens from before the claim existed read as version 0.

Account settings → Sessions → **Sign out other sessions** (`POST /settings/sessions/revoke`) bumps the version, sets a
fresh cookie for the current browser, and writes `user.sessions.revoke` to the audit log. Changing or resetting the
password bumps it too. Passkeys, personal access tokens, SSH keys and OAuth app grants are not sessions; they are
revoked in their own sections.

### JWT Claims

All authenticated requests carry JWT claims in context:

```go
type Claims struct {
    UserID       int64
    Username     string
    IsSuperadmin bool
    Scoped       bool     // true for PATs and OAuth-app tokens
    Scopes       []string // granted scopes when Scoped

    SessionVersion int      // session JWTs only
    PAT            bool     // a personal access token, named TokenName
    TokenName      string
    Targets        []string // repositories and organizations a PAT is limited to
}
```

Extracted via `middleware.ClaimsFromContext(r.Context())`. `claims.HasScope(s)` is always true for JWT sessions, which
are unscoped and keep the user's full access. Token claims (PATs and OAuth-app tokens) never carry `IsSuperadmin`; a
PAT's also set `PAT`, its `TokenName` and its `Targets`.

### Middleware Chain

```
Request → Metrics → RequestID → ClientIP → Recoverer → Logger → IPAllowlist → CORS
        → APIRateLimit → MaxFormBodySize → CSRF → RequireSetup → HighlightBudget
                                         ↓
                           Route-specific middleware:
                           - authMW (required auth)
                           - optAuthMW (optional auth)
                           - superadminMW (superadmin only)
                           - apiBodyLimit (1 MB limit)
```

- **authMW**: Reads JWT from `Authorization: Bearer` header OR `cz_token` httpOnly cookie. Also accepts PATs and OAuth
  tokens. Returns 401 if missing/invalid. A token without a scope for the route gets 403 (see
  [Token Scopes](#token-scopes)).
- **optAuthMW**: Same as authMW but allows unauthenticated requests through. Claims may be nil. A PAT or OAuth token is
  still refused with 403 on routes its scopes don't cover — it is never silently downgraded to anonymous.
- **superadminMW**: Requires `claims.IsSuperadmin == true`. Returns 403 otherwise.
- **IPAllowlist**: Refuses addresses outside the [IP allowlist](#ip-allowlist) with a one-line `403`, before rate
  limiting and the setup redirect.
- **MaxFormBodySize**: Caps urlencoded and multipart bodies, the ones net/http's form parsing reads, at 26 MB
  (`handler.MaxNewFileBodyBytes`, sized for the New file upload). It has to be global: CSRF parses the form before
  routing and auth, and any `Authorization: Bearer` header makes CSRF skip that parse, leaving it to handlers that no
  auth middleware guards, such as `POST /login`. Git transport and JSON bodies pass through whole.
- **CSRF**: Double-submit cookie pattern. Skips git transport, Bearer-auth, `/v2/*` (the registry's own token),
  `/api/runner/*`, `POST /oauth/token` (client-secret auth), `POST /api/v1/auth/device/code` and `/token`,
  `POST /auth/saml/callback` (the signed assertion is the credential), and safe methods (GET/HEAD/OPTIONS). Without an
  `X-CSRF-Token` header it parses the form for a `csrf_token` field, and answers a body over MaxFormBodySize's cap with
  `413 request body is larger than 26 MB`. The middleware puts the token in the request context before the handler runs
  (`middleware.CSRFToken`, the cookie's value, or the one it is setting on a first visit), and every `method="post"`
  form starts with `@components.CSRFField()`, which renders it as a hidden `csrf_token` input, so forms post with
  JavaScript off. `TestEveryPostFormHasCSRFField` fails on a `.templ` form without it, and `CommentEditor` adds it when
  its attributes say `method: post`. The layout's `injectCSRF` still fills forms built in the browser and skips any that
  already have the field. No page that renders a form is cached `public`. The avatar menu needs Alpine to open, so the
  header also renders a `<noscript>` Sign out form beside it. A control that works only with scripts carries the
  `js-only` class, which a `<noscript>` style in the layout hides, so its `<noscript>` stand-in takes its place: the
  issue composer's Close (with a reason select) and Reopen post to `/issues/:number/state`.

### Token Scopes

A PAT or OAuth-app token acts as its user, but only on routes its scopes admit. Enforcement is a path allow-list in
`internal/middleware/scope.go`, applied by both `authMW` and `optAuthMW`: a route it doesn't list — including any new
route — is closed to tokens. Scopes only narrow access; the handler's own `CanRead`/`CanWrite`/`CanManage` checks
against the user still apply.

Open routes:

- `/api/v1/repos` (list, create), `POST /api/v1/repos/from-template`, `/api/v1/repos/{owner}/{repo}` (read only —
  `PATCH` changes settings).
- Content sub-resources of `/api/v1/repos/{owner}/{repo}`: `issues`, `pulls`, `labels`, `milestones`, `releases`,
  `statuses`, `commits`, `contents`, `compare`, `branches` (not `branches/protections`), `invite-lists`, `tags`,
  `comments`, `stargazers`, `star`, `watch`, `fork`, `projects`, `wiki`, `discussions`, `actions`. A few of these `GET`s
  return HTML fragments (e.g. the watch button, issue title/body sections) carrying the same data as the JSON.
- `GET /api/v1/orgs/{org}`, `GET /api/v1/orgs/{org}/members`, `GET /api/v1/orgs/{org}/teams/**`,
  `POST /api/v1/orgs/{org}/repos`.
- `GET /api/v1/admin/audit-log`, for `audit:read` only.
- `GET /api/v1/user` (exactly this path: `{id, username}` of the token's owner, for any scope including `packages:*`, so
  `cz auth login` can verify a registry token; every `/api/v1/user/*` route stays closed),
  `GET /api/v1/users/{username}`, `GET /api/v1/users/{username}/repos`.
- Git smart-HTTP: `info/refs`, `git-upload-pack`, `git-receive-pack`; Git LFS `info/lfs/objects/batch` and
  `lfs/objects/{oid}`.
- `GET` and `HEAD /{owner}/{repo}/releases/download/{tag}/{name}`, a release's file. The other release pages stay
  closed.

| Scope            | Admits on the open routes                                                                                                                                                                                                          |
| ---------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `repo:read`      | `GET`/`HEAD`, including CI runs, logs and artifacts under `.../actions/**`, and release files; git clone/fetch                                                                                                                     |
| `repo:write`     | Everything, including creating repos, merging, applying suggestions, git push, and cancelling, re-running and dispatching CI runs under `.../actions/**`                                                                           |
| `issues:write`   | Reads, plus writes under `.../issues/**`                                                                                                                                                                                           |
| `pulls:write`    | Reads, plus writes under `.../pulls/**` and `.../stacks` — except merging, enabling auto-merge, applying a suggestion, and updating or restacking the branch                                                                       |
| `packages:read`  | Personal access tokens and device logins only: `GET`/`HEAD` under `/api/v1/repos/{owner}/{repo}/packages`, and the generic download `/{owner}/{repo}/packages/generic/{name}/{version}/{filename}`. Nothing else                   |
| `packages:write` | Personal access tokens and device logins only: `packages:read`, plus writes under `/api/v1/repos/{owner}/{repo}/packages`. Nothing else                                                                                            |
| `repo:admin`     | Personal access tokens only: `collaborators`, `keys`, `hooks`, `mirror`, `transfer` and `delete` under a repository, and `hooks`, `teams` writes, member changes, `transfer` and `delete` under `/api/v1/orgs/{org}`. Nothing else |
| `audit:read`     | A superadmin's personal access tokens only: `GET /api/v1/admin/audit-log` ([audit log API](#audit-log-api)). Nothing else                                                                                                          |

No scope admits a repository's `push-mirrors` endpoints, `repo:admin` included: push mirrors are managed from a
signed-in browser session only ([repo-mirrors](./repo-mirrors.md#push-mirrors)).

The packages scopes stand alone: a `repo:*` scope never admits a `packages` route, `packages:write` admits reads as
`repo:write` does (`docker push` asks for `pull,push` together), and neither package scope admits anything outside
`packages`. They are not in `model.Scopes`, which is also the OAuth consent list, so an OAuth app that requests one gets
`invalid_scope`; `model.PackageScopes` holds them, and `IsDeviceScope` and `IsTokenScope` accept them. Only
`IsTokenScope` accepts `audit:read`, so neither an OAuth app nor a device login can hold it.

The same allow-list holds personal access tokens created with scopes, on `authMW` and `optAuthMW`; git's Basic-auth
path, which neither sees, checks the scopes itself (`middleware.ScopeAllows` in `resolveGitUser`): fetching needs a read
scope and pushing `repo:write`.

Merging and enabling auto-merge are requests to `PATCH .../pulls/{number}`, so `UpdatePull` checks
`claims.HasScope(repo:write)` itself; applying a suggestion and updating a pull request's branch are refused by path.
`UpdateComment`/`DeleteComment` require the comment to belong to the issue or pull request in the URL, so neither
`issues:write` nor `pulls:write` reaches the other's comments.

Everything else is closed whatever the scopes, notably: HTML pages and `/fragments/*` (which is what keeps a user's
email, shown on their own profile, away from apps); `/settings/*` form posts (including connecting or disconnecting
Google and `/settings/email/resend-verification`), `/verify-email` and `/auth/google/callback`; `/api/v1/user/*` (SSH
keys, PATs, TOTP, saved replies, accepting repository transfers), `/api/v1/oauth/*`, `/api/v1/admin/*` but the audit
log, `/api/v1/notifications/*`, `/api/v1/gists`, `/api/v1/markdown/preview`; repo administration (`hooks`,
`collaborators`, `keys`, `topics`, `transfer`, `archive`, `unarchive`, `restore`, `delete`, `template`, branch
protections, tag protections, push rules, settings); and org administration.

A refused request gets `403` with `{"error":"insufficient_scope"}` and
`WWW-Authenticate: Bearer error="insufficient_scope", scope="<narrowest scope that would admit it>"` (the `scope`
attribute is omitted on closed routes). Unknown scopes are rejected at `/oauth/authorize` with `400`.

#### Workflow token

A running CI Job can hold a Workflow token (`czw_`), stored hashed on the Job and valid only while the Job is `running`.
It is separate from the runner's own `czj_` token, which Steps never see. It is sent as `Authorization: Bearer`, or as
the HTTP Basic password for git, Git LFS and generic packages. `Auth` and `OptionalAuth` answer every request that
carries one, so a bad or finished token gets `401` and is never treated as anonymous.

- **Identity.** It acts as [the actions bot](#the-actions-bot), not as the person who started the Run.
- **Access** comes from a grant in the request context (`internal/jobgrant`), which `RepoService.CanRead` and `CanWrite`
  consult: read and write apply to the Job's own repository only, and `CanWrite` only on a route its permissions admit
  for writing. `CanManage` and `IsOwner` never consult it, so branch protection applies without the admin bypass.
- **Routes** are a closed table of their own in `internal/middleware/workflow_token.go`: a route nobody listed answers
  `403`. `TestWorkflowToken_EveryAPIRouteIsListedOrRefused` walks the router and fails on a mismatch. HTML pages, `/v2`,
  `/api/runner/*`, settings, hooks, keys, collaborators, branch protections, tag protections, push rules, discussions,
  wiki and projects are closed.
- **Other repositories**: reads of listed routes work where anyone may read, a private one is `404`, and every write is
  `403`.
- **Fork pull requests**: every permission is capped at `read`, and each request checks that the pull request's author
  can still read the repository.
- **Refused in handlers and services**: approving or requesting changes (a comment review is allowed), turning on
  auto-merge, and any push, merge, suggestion or conflict resolution that changes `.cloudzilla/workflows/`,
  `.cloudzilla/actions/` or an `action.yml` or `action.yaml` in any directory. An existing branch or tag is compared
  with its old tip, and a new one with the Job's own commit.
- It creates a tag or a release's tag under the same rule. Like everyone else, it dispatches
  [a branch or a tag only](#repository-roles).
- **Rate limits** count per Job.

| Permission      | `read`                                                                                        | `write` adds                                                                     |
| --------------- | --------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------- |
| `contents`      | git fetch, LFS download, commits, contents, compare, branches, tags, releases and their files | git push, LFS upload, branches and tags, releases and assets                     |
| `issues`        | issues, their comments, labels, milestones                                                    | the same, for writing                                                            |
| `pull-requests` | pull requests, their comments and reviews, stacks                                             | opening, editing, commenting, requesting reviewers                               |
| `statuses`      | commit statuses                                                                               | posting one                                                                      |
| `actions`       | Runs, logs and artifact lists                                                                 | dispatch, cancel, re-run other than a fork's Run                                 |
| `packages`      | downloading generic files                                                                     | uploading files, deleting files and versions (a whole package needs `CanManage`) |

Merging, updating or restacking a branch, resolving conflicts, applying suggestions, and deleting or restoring the head
branch need `contents: write` and `pull-requests: write` together.

#### Personal access tokens

PATs get the same open routes and scopes as OAuth-app tokens; being first-party doesn't widen them. Account, admin and
repo or org administration stay session-only, so a PAT can't mint PATs, add SSH keys or signing keys, or turn off TOTP.
Adding a signing key also needs the password step-up (see [signed-commits](./signed-commits.md#signing-keys)).

- `POST /api/v1/user/tokens` needs at least one scope, all of them known; otherwise `400`.
- git sends a PAT as the HTTP Basic password, which `authMW` and `optAuthMW` never see, so `resolveGitUser`
  (`internal/handler/git_http.go`) checks it against the same policy. A refusal is a plain-text `403` naming the missing
  scope, not `401`: on a `401`, git's credential helper erases the stored token.
- Migration `090` gave every token without a known scope all four scopes, so tokens created without scopes kept git and
  content-API access but lost the routes above. Tokens that named scopes are held to them.

---

## Permission Levels

| Level        | Roles                       | Description                               |
| ------------ | --------------------------- | ----------------------------------------- |
| Instance     | `superadmin`, `user`        | Controls instance-wide access             |
| Organization | `owner`, `member`           | Controls org membership and repo creation |
| Repository   | `reader`, `writer`, `admin` | Controls per-repo access                  |

### Instance Roles

| Role         | Permissions                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| ------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `superadmin` | Manages instance settings, SSO, invitations, accounts and the audit log. On repositories and organizations they are a normal user until they enter [admin mode](#admin-mode). The first is assigned at `/setup`; others are made at `/admin/users`, or by an LDAP [group mapping](./sso.md#group-mapping), which then decides the role of every LDAP account. There is always at least one active superadmin (see [Managing accounts](#managing-accounts)). |
| `user`       | Normal account. Access governed by org/repo permissions and instance settings.                                                                                                                                                                                                                                                                                                                                                                              |

### Organization Roles

| Role     | Read public repos | Read private repos | Create repos | Manage members | Transfer org | Delete org |
| -------- | :---------------: | :----------------: | :----------: | :------------: | :----------: | :--------: |
| `owner`  |        Yes        |        Yes         |     Yes      |      Yes       |     Yes      |    Yes     |
| `member` |        Yes        |   No (need role)   |      No      |       No       |      No      |     No     |

Org members do not get implicit access to private repos. They need a collaborator role (`reader`/`writer`/`admin`) on
each repo, or a grant to a [team](./organizations.md#teams) they belong to. Creating an org repo grants nothing either;
see [Organization Repo Ownership](#organization-repo-ownership).

### Repository Roles

| Role                     | Read (public) | Read (private) | Push / Write | Manage (collabs, settings) | Grant / revoke `admin` | Transfer | Delete |
| ------------------------ | :-----------: | :------------: | :----------: | :------------------------: | :--------------------: | :------: | :----: |
| Anyone (unauthenticated) |      Yes      |       No       |      No      |             No             |           No           |    No    |   No   |
| Authenticated (no role)  |      Yes      |       No       |      No      |             No             |           No           |    No    |   No   |
| `reader`                 |      Yes      |      Yes       |      No      |             No             |           No           |    No    |   No   |
| `writer`                 |      Yes      |      Yes       |     Yes      |             No             |           No           |    No    |   No   |
| `admin`                  |      Yes      |      Yes       |     Yes      |            Yes             |           No           |    No    |   No   |
| Repo owner               |      Yes      |      Yes       |     Yes      |            Yes             |          Yes           |   Yes    |  Yes   |
| Org owner (org repos)    |      Yes      |      Yes       |     Yes      |            Yes             |          Yes           |   Yes    |  Yes   |

A user's role is their **effective role**: the highest of the direct collaborator role and the grants of every team they
belong to. Both sources fill the Reader, Writer and Admin rows above, and a team `admin` stays below the owner rows: it
cannot grant or revoke `admin`, transfer, archive or delete. Teams exist only in orgs, and an org owner alone grants
them (see [Organizations](./organizations.md#repository-grants)).

**Write** also opens a repository's Security tab (secret scan alerts, the rules in effect, close, reopen, allow);
changing the rules needs manage, and the instance's a superadmin, both in a browser session, never with a token; readers
and anonymous visitors get the missing-repository `404`. See [secret-scanning](./secret-scanning.md#who-sees-what).

**Private branches** ([private-branches](./private-branches.md)): readers and writers see one only when they are
invited; everyone with manage sees them all. Writers create them, and a list's creator manages it while they can write.

**Contributing without write access** ([contributions](./contributions.md)): each repository sets who among its readers
can open pull requests and issues, start discussions, and comment. A **ban** caps the account's effective role at
`reader` there and refuses those four as well.

**CI** ([ci](./ci.md)): reading Runs, logs and artifacts needs read (a private repository answers a non-reader with the
missing-repository `404`); dispatching, cancelling, re-running and approving a fork Run need write. Everyone, a Workflow
token included, dispatches a branch or a tag only: a commit or `refs/pull/<n>/head` may hold a fork's code, which a
dispatched Run would hand the repository's secrets without an approval.

**Actions and called Workflows** ([ci](./ci.md#where-they-come-from)): a private repository's can be used only from
private repositories of the same owner, after someone with manage access turned on **Share actions and workflows**
(audit log). Whoever can read a calling repository then sees the scripts in its logs. A Run page names a source that the
viewer cannot read as the Workflow file does, without a link.

**Deployments** ([environments](./ci.md#environments)): approving or rejecting one needs to be a reviewer of the
environment with read access, whatever the role; an administrator who isn't one may deploy without review only where the
environment allows it. `POST /{owner}/{repo}/actions/runs/{number}/review` takes a session only, so personal access
tokens, OAuth tokens and the Workflow token get `403`, and `cz run view` and `watch` link to the page instead.

**Manage** includes: adding, changing and removing `reader` and `writer` collaborators, branch protection,
[tag protection and push rules](./repo-rules.md), deploy keys, topics, wiki deletion, webhook CRUD, repo settings page
access, [contribution levels, approved contributors and bans](./contributions.md), CI secrets, environments, repository
runners and the CI/CD toggle.

**Grant / revoke `admin`** (owner-only, `IsOwner`): giving someone the `admin` role, changing an admin's role, and
removing an admin. An admin collaborator who tries gets `403`; otherwise they could make a second account of theirs
admin, which would keep managing the repo after their own removal or demotion. A collaborator's role must be `reader`,
`writer` or `admin`, else `400`; the `permissions.role` column's CHECK admits the same three.
`RepoService.AddCollaborator` and `RemoveCollaborator` enforce both.

**Transfer/Delete** (owner-only) includes: repo transfer, archive, unarchive, template toggle, soft-delete/restore. A
transfer's `new_owner` names a user or an org, resolved user first like `/{owner}`; moving a repo into an org also
requires owning that org, or admin mode. Archive, unarchive, delete and restore write `repo.archive`, `repo.unarchive`,
`repo.delete` and `repo.restore`, with the owner's name in the metadata.

A transfer into an org the requester owns, or into the requester's own account, happens at once. A transfer to any other
user only offers the repo (`repo_transfers`, migration 099): it moves when that user accepts on `/repos/transfers` or
`POST /api/v1/user/transfers/{id}/accept`, so nobody can put a repo, its README or its collaborators into someone else's
namespace (or claim a name there, such as the `<user>/<user>` profile README) without their consent. The offer lasts 7
days, and lapses once the requester no longer owns the repo (`RepoService.stillOffers`, checked on every read). An offer
made in [admin mode](#admin-mode) records that (`repo_transfers.by_admin`, migration 212), since the requester never
owned the repo: it lapses once they are no longer an active superadmin. A suspended account can't be offered a repo;
only a superadmin is told that is why. The recipient sees the collaborators who keep their roles before accepting, and
accepts the `owner/name` they were shown: a repo renamed or moved in between is refused (`ErrTransferChanged`).
Accepting deletes the offer and updates the repo row in one transaction (`RepoTransferStore.Accept`), so a transfer
cancelled or declined meanwhile moves nothing; any other owner change (`RepoStore.UpdateOwner`) ends the offer too. The
old `owner/name` becomes an alias in the same transaction (see [repo-rename](./repo-rename.md)). Renaming needs
`CanManage`, not `IsOwner`.

### Organization Repo Ownership

For org repos, `org_id` points to the org and `owner_id` is `NULL`. `created_by` names whoever created the repo but
grants nothing, so a creator who leaves the org or is demoted to member keeps only their explicit repo role, if any.
Access is determined by `org_members` and those roles:

| Org Role | Create repos | Manage repos | Transfer repos | Delete repos | Appoint admins |
| -------- | :----------: | :----------: | :------------: | :----------: | :------------: |
| `owner`  |     Yes      |     Yes      |      Yes       |     Yes      |      Yes       |
| `member` |      No      |      No      |       No       |      No      |       No       |

Org owners can also appoint `admin` collaborators, who manage settings and `reader`/`writer` collaborators but can't
appoint, demote or remove admins.

---

## Authorization Checks in Code

Four methods on `RepoService` enforce repository permissions:

```go
// CanRead — public repos always pass; private require auth + any effective role
func (s *RepoService) CanRead(ctx, repo, userID *int64) bool

// CanWrite — owner, org owner, or an effective writer/admin
func (s *RepoService) CanWrite(ctx, repo, userID int64) bool

// CanManage — owner, org owner, or an effective admin
func (s *RepoService) CanManage(ctx, repo, userID int64) bool

// IsOwner — a personal repo's owner, or an owner of an org repo's org (transfer, delete, archive, the admin role)
func (s *RepoService) IsOwner(ctx, repo, userID int64) bool
```

`IsOwner` looks only at `org_members` for an org repo and only at `owner_id` for a personal one, and the other three
build on it. For a role they ask `RepoStore.EffectiveRole`, which takes the highest of the `permissions` row and the
user's `team_repos` grants, and at most `reader` for a [banned](./contributions.md#bans) account. Store queries that
filter many repos by what the viewer can read (account issue and PR lists and counts, the activity feed, the attention
inbox, repo, issue, PR and code search, the notification inbox with its badge, the notification email digest) use
`readableBy` and `ownedBy` (`internal/store/repo_store.go`), the SQL forms of `CanRead` and `IsOwner`; `readableBy` has
an `EXISTS` over `team_repos` and `team_members` (`teamGrants`). Issue search also applies `issueVisibleTo`
(`internal/store/issue_store.go`), the private-issue rule that issue pages, pinned issues, milestone issue lists and
counts, a pull request's linked issues, and the repo's Issues tab count use: a private issue shows only to its author
and to the users `CanWrite` lets in (the repo's owners and effective `writer` or `admin`, direct or by team). Search
skips soft-deleted repos.

The activity feed, its counts and the public profile share `eventShown` (`internal/store/event_store.go`): an event
about a private issue or pull request shows only to the people `issueVisibleTo` or `pullVisibleTo` admits, and never on
a profile, whoever looks at it. Events of a repo the viewer can't read, their own included, and of a soft-deleted one
are hidden until that changes. Titles are the current ones of the issue or pull request. `events` stores no comment
text: `events.comment_id` names the comment and the text is read from it, so an edit shows at once and a deleted
comment's event is gone. `events.issue_id` and `events.comment_id` cascade when the issue or comment row is deleted. Any
new query that lists or counts events needs `eventShown`, and one that returns the payload needs `eventCols`.

These four answer for a whole repository. Which of its branches, commits, pull requests and Runs a reader sees is a
second question, asked with a `RefView` after `CanRead`: see [private branches](./private-branches.md#refview).

### Two-Layer Enforcement Pattern

Every state-mutating endpoint enforces authorization at two levels:

1. **Router middleware** (`authMW`) — proves identity (authentication)
2. **Handler or service** (`CanWrite`/`CanManage`) — proves permission (authorization)

```go
// Example: handler-level authorization
func (h *Handler) UpdateIssue(w http.ResponseWriter, r *http.Request) {
    claims, ok := middleware.ClaimsFromContext(r.Context())  // Layer 1: authn
    if !ok { writeError(w, 401, "unauthorized"); return }

    repo, ok := h.readableRepoJSON(w, r, owner, repoName)  // 404 unless readable
    if !ok { return }
    if !h.Services.Repo.CanWrite(r.Context(), repo, claims.UserID) {  // Layer 2: authz
        writeError(w, 403, "forbidden"); return
    }
    // ... proceed with mutation
}
```

Some handlers delegate authorization to the service layer (e.g., ProjectService checks `CanWrite` internally with the
passed `userID`).

### Private Repos Look Missing

A 403 for a private repo, next to a 404 for a missing one, confirms that the private repo exists. So a caller who can't
read a repo gets exactly the response a missing repo gets, and only readers ever see a 403:

- Signed-in HTML repo pages load the repo with `h.readableRepo`, and pages an anonymous viewer can open with
  `h.readableRepoPage`. Both render the missing repo's 404 page, and run before a feature toggle's 404, which would
  otherwise differ. `TestRepoPageRoutes_PrivateRepo_LooksLikeMissingRepo` walks every route under `/{owner}/{repo}/`,
  git smart HTTP included, as an anonymous viewer and as a signed-in stranger, against a private repo holding one of
  each issue, pull request, milestone, release, discussion and project the routes name.
- Every `/api/v1/repos/{owner}/{repo}/…` and `/fragments/{owner}/{repo}/…` route starts with `h.readableRepoJSON`, which
  answers `404 {"error":"repo not found"}` in both cases. It runs before sub-resource lookups, body validation, and any
  `CanWrite`/`CanManage`/`IsOwner` check, including checks made in a service.
  `TestRepoAPI_PrivateRepoNonReader_LooksLikeMissingRepo` walks the router and holds every such route to this.
- Project board routes also require the project to belong to the URL's repo (`h.projectIDInRepo`). The project services
  authorize against the project's own repo, so their 403 would otherwise confirm that another repo's project ID exists.
- Line comment update, delete and apply-suggestion only act on a comment on the URL's pull request
  (`h.lineCommentOnURLPull`). Line comment IDs are global, so otherwise write access to one repo would reach another's
  comments, and `/apply` would commit its suggestion content.
- A repo's former name (`repo_aliases`) redirects only a caller who can read the repo; for anyone else it is a missing
  repo, byte for byte. The `RepoAlias` middleware holds back the handler's `404` and asks the alias table only after it,
  and git transport applies the same rule (see [repo-rename](./repo-rename.md)).
- `POST /api/v1/repos/from-template` answers a private repo's ID with the same 404 as a missing ID, before checking that
  it is a template.
- `GET /search/code?repo=owner/name` matches nothing when the viewer can't read that repo, exactly as when it doesn't
  exist (`h.searchableRepo`). Falling back to a search of every repo the viewer can read would tell the two apart.
  `TestCodeSearch_PrivateRepoFilter_LooksLikeMissingRepo` holds an anonymous viewer and a signed-in stranger to this.
- `POST /api/v1/repos/{owner}/{repo}/restore` targets a soft-deleted repo, which `readableRepoJSON` can't see. A caller
  who may not restore it gets the same 404 as when no deleted repo exists.
- Git smart HTTP (`info/refs`, `git-upload-pack`, `git-receive-pack`) loads the repo with `h.gitReadableRepo`, after
  validating the path, the `service` parameter and a Basic PAT's scope. An anonymous caller gets a `401` challenge for a
  private repo and a missing one alike, because git asks for credentials only on a `401`; a signed-in non-reader gets
  `404 repository not found`. Over SSH, a non-reader gets `repository not found`. See
  [git-transport](./git-transport.md#responses).

---

## First-Run Wizard (`/setup`)

When no users exist, **all routes redirect to `/setup`**. The first person to submit the form becomes superadmin. After
any user exists, `/setup` permanently redirects to `/`.

When the instance can't send email (no `smtp.host`), the form also asks for an optional **recovery contact**, prefilled
as you type the admin's email until you edit it. A value is checked like the admin form's (an email address or an
http(s) URL, `RecoveryContactHref`) before the account is created, and is saved to `site_settings` after it. Leaving it
empty is fine: the admin pages warn until one is set. With email on, the field isn't shown.

`RequireSetup` middleware runs globally. Always passes `/setup`, `/static/`, `/invite/`, `/htmx.min.js`, and
`/alpine.min.js` through unconditionally.

`SiteSettingService.IsSetupComplete()` caches the result atomically via `sync/atomic.Bool` — once true it never
re-queries the DB.

## Instance Settings (`site_settings` table)

| Key                  | Default | When `false`                                                                                  |
| -------------------- | ------- | --------------------------------------------------------------------------------------------- |
| `allow_registration` | `true`  | Blocks new account creation (form & OAuth). Invite tokens bypass this.                        |
| `allow_login`        | `true`  | Blocks non-superadmin, non-invited logins, by passkey too. "Sign in" link hidden from navbar. |
| `code_navigation`    | `true`  | Turns [code navigation](./code-navigation.md#turning-it-off) off in every repository.         |

Terms of service text (`terms_content`) is saved with `POST /api/v1/admin/terms` and served at `/terms`.

## Invitation System

Superadmin generates token link → shares manually. No SMTP required.

1. Superadmin POSTs `email` to `/api/v1/admin/invitations` → 32-byte hex token, 7-day expiry. An address an account
   already has (any case) is refused and no row is written, since `GetUsableByToken` would treat that invitation as dead
   from the start. Optional `org` and `org_role` (`member` when empty, else `owner`) name an organization the account
   joins (`invitations.org_id`, `org_role`, migration 175); an unknown org is refused with `422`, another role with
   `400`. The superadmin's confirmation covers an owner role too, as it does for
   [adding an organization owner](#adding-an-organization-owner).
2. Admin panel displays `/invite/{token}` link for copying (the button reads **Create invitation link**: Cloudzilla
   never emails an invitation)
3. Recipient visits link → form with `email` pre-filled (read-only), and the organization and role it joins, if any
4. On submit: one transaction claims the invite (`accepted_at`), creates the user with `is_invited = TRUE` and adds the
   org membership, JWT cookie set → redirect `/`. An org deleted before then sets `org_id` to NULL
   (`ON DELETE SET NULL`), so the link still makes the account, without a membership

There are two entry points. The Invitations card on `/admin/settings#invitations` lists every invitation and gets the
list back. **Create invite link** on `/admin/users` opens a dialog that posts `from=users` and gets back the full
`<base_url>/invite/{token}` link with a Copy button in place of its form (the dialog also has the Organization picker,
listing every organization, and a Role field shown only once an organization is chosen; the card has the address alone,
and lists each invitation's org and role), plus the page's "N pending invitations" line (invitations whose link still
works, linking to the Settings card; hidden at zero). Both sit behind the
[identity confirmation](#confirming-sensitive-actions). A refused address comes back as the dialog's form with an inline
error, or as a 409 (`writeError`, shown as a toast) to the Settings card.

`is_invited` users always bypass `allow_registration` and `allow_login` checks.

An invite is usable only while unaccepted, unexpired, and no account has its email (case-insensitive). Every other
token, unknown ones included, gets the same generic "no longer valid" page without the invitation, because accepted
invitations stay in the table and their email now belongs to a registered account. That page, and the dead self-service
sign-up link's, show the same recovery contact box as the forgot-password page (`contactBox` in `password_reset.templ`),
because a signed-out visitor has no other way to ask for a new link. It names the published contact, else the
administrators, else just says to ask whoever invited them, and ends with what to tell them. Any token reaches these
pages, so `authContact` lists administrators only while email is off, when `/auth/password/forgot` already names them to
everyone.

A dead reset, verification or sign-up link shares one layout (`deadLink` in `password_reset.templ`): the reason, the
next step, and that step as the primary button. With email configured the step is a new link; without it, the reset and
verification pages show the contact box under "Ask an administrator" instead, and the sign-up page points at the direct
sign-up form, which is what `/register` serves when email is off.

A wrong email or password on `/login` is one form-level alert, "Email or password is incorrect.", and marks no field,
since it can't say which was wrong.

## Self-Service Signup

With `smtp.host` set, `/register` asks only for an email and always answers "Check your inbox", mailing in the
background:

- New address: a single-use link to `/register/complete/{token}` (24 hours) where the owner picks a username and
  password. The account starts with its email verified, since only the address's owner could open the link.
- Address with an account: a "you already have an account — sign in" email.

The response never reveals whether an address has an account. Links are stored as SHA-256 hashes in `signup_tokens` (one
per address; a new request replaces it), and an address gets at most one email per 5 minutes. `POST /register` and
`POST /register/complete/{token}` are also limited to 10 per client IP per 15 minutes, each route with its own budget.
If sending fails, the address stays throttled for 5 minutes, so a retry within that window sends nothing. Closing
`allow_registration` stops outstanding links.

Without SMTP, `/register` is the classic username/email/password form, which still reveals whether an email is
registered.

## Google OAuth Sign-in

`UserService.AuthenticateOAuth` resolves a Google login in this order:

1. An account already linked to the Google ID (`oauth_provider`, `oauth_id`) signs in.
2. Otherwise Google must report the email as verified (`verified_email` from the userinfo endpoint). If it doesn't, the
   callback re-renders the login page with a 403 and nothing is linked or created (`ErrOAuthEmailUnverified`).
3. If an account has that email (compared case-insensitively), Google is linked to it only when both sides have proven
   the address. The link needs all of these:
   - The account's email is verified (`users.email_verified_at`; see [Email Verification](#email-verification)). An
     unverified local address may belong to whoever registered, was invited with, or edited their profile to it first,
     so the callback re-renders the login page with a 409 and links nothing (`ErrOAuthAccountExists`). The owner signs
     in with their password and then either verifies the address or
     [connects Google](#connecting-google-to-an-existing-account) explicitly.
   - The account isn't linked to a Google ID already. A second Google account for the same address gets a 409
     (`ErrOAuthAlreadyLinked`) and the existing link stays.
   - `allow_login` admits the account, as for a linked sign-in (superadmin, invited, or login enabled); otherwise
     `ErrLoginDisabled` and nothing is linked.
   - The account has a password. Its email change is then [confirmed](#confirming-sensitive-actions), so a stolen
     session can't swap in an address it controls, verify it, and pull in its own Google account. Accounts created
     through LDAP or SAML have no password and get `ErrOAuthAccountExists`.

   The link is written only after every factor has passed. A link made before the TOTP prompt would outlast a failed or
   abandoned code, and could claim the account's one Google slot for whoever holds that Google account. Without TOTP,
   `signInLinking` links before starting the session. With TOTP, the pending link rides in the signed `cz_totp_pending`
   token, and `VerifyTOTP` links once the code checks out. `OAuthLinkService.LinkByVerifiedEmail` →
   `UserStore.LinkOAuthByVerifiedEmail` re-checks the email, its verification and the empty link in the `UPDATE` itself,
   so an email change or another link that lands in between wins. The sign-in then fails, because the Google identity
   was a first factor only by matching the address. Each link is audited as `user.oauth.connect` (with
   `"via": "verified_email"`) and emailed to the account, like an explicit connect.

4. Otherwise a new account is created, subject to `allow_registration`, linked to the Google ID, and starts with its
   email verified, since Google verified it.

The callback refuses with 400 before any token exchange unless the `state` parameter equals a non-empty `oauth_state`
(sign-in), `oauth_link_state` or `oauth_reauth_state` cookie. An empty cookie matching an empty `state` does not count,
or a victim's browser could be signed in with an attacker's `code`.

LDAP and SAML still never link on email, verified or not: only the IdP operator vouches for the address they assert.

## Email Verification

`users.email_verified_at` (migration 091) is `NULL` until the address is proven. Accounts that existed before it start
unverified. Google sign-ups and accounts created from a [signup link](#self-service-signup) start verified. Proving an
address takes a single-use link sent to it, so it needs SMTP (`smtp.host`, see
[configuration](./configuration.md#email-smtp)). Without SMTP, `EmailVerificationService.Available()` is false: no link
is ever issued, Settings → Email shows a note instead of the resend button, and only a superadmin can mark an address
verified.

**Links.** `<server.base_url>/verify-email?token=<token>`, where the token is 32 `crypto/rand` bytes, base64url-encoded.
`email_verification_tokens` (migration 092) keeps only its SHA-256, with the user, the address it was sent to,
`expires_at` (24 hours) and `used_at`. A link is issued when an invite is accepted (the admin supplied that address), on
an email change, and when the user presses "Resend verification email" in Settings → Email
(`POST /settings/email/resend-verification`). The classic registration form runs only without SMTP, so it issues none.
The token is issued in the request, and the email goes out in the background so a slow SMTP server doesn't hold up the
request. A delivery error is only logged and the token stays, since the server may have accepted the message before
failing the session. The email and the confirm page name the account (username and address). An address's owner can then
refuse to vouch for an account someone else registered with it, which would otherwise let that account take over their
later Google sign-in. Settings → Email says whether a live link for the current address is out. An expired or invalid
link's page offers **Send a new link** (a plain `POST` to the settings route) to a signed-in user while SMTP is on, and
says to ask an administrator second; without SMTP it says the instance can't send email, so an administrator has to mark
the address verified. Signed out, it says to sign in first.

**Rate limit.** One link a minute per user and per address (case-insensitive), counted across resends, invite acceptance
and email changes. It is checked under a lock on the user row and an advisory lock on the address, so concurrent
requests can't both pass. Spent and revoked rows stay until the user's next link replaces them. A deleted user's rows
keep counting for the address (`user_id` is set to `NULL`). So neither changing the address repeatedly, nor recreating
the account, nor moving the address to another account buys another email to it. A new link revokes older ones. When an
email change lands within the minute, no link goes out; Settings shows none is pending, and the user resends after the
minute.

**Verifying.** `GET /verify-email` only checks the token and shows a confirm button, because mail scanners fetch links;
`POST /verify-email` (CSRF-protected, no session needed) spends it. Both respond with `Referrer-Policy: no-referrer` and
`Cache-Control: no-store`. A link verifies the account it was issued to, whoever submits it, and only while that
account's email is still the address it was sent to. Only a pending link shows the account; otherwise the page reports
verified, expired (410) or invalid (400). Invalid covers unknown, malformed, used and revoked links, and links for an
address the account no longer has. Success spends all of the user's outstanding links and writes `user.email.verify`
(method `link`) to the audit log.

**Email changes.** Changing the address needs the password and TOTP code
([Confirming sensitive actions](#confirming-sensitive-actions)). `UserService.UpdateProfile` clears `email_verified_at`
and revokes outstanding links in the same transaction as the change. It then emails the old address that the change
happened, naming the new one, and issues a link to the new address, subject to the rate limit. The handler writes
`user.email.change` (from, to) to the audit log. Saving the profile with the same address needs no confirmation and
keeps it verified.

**Manual verification.** A superadmin enters a username and that user's current email under `/admin/settings` → Email
verification (`POST /api/v1/admin/users/verify-email`). Both must match the account, the email case-insensitively (404
otherwise), so an address changed since the admin checked it is not vouched for. It writes `user.email.verify` (method
`admin`, with the email) to the audit log, with the admin as actor.

**Additional emails.** Settings → Email lists extra addresses besides the account's (`user_emails`, migration 125). They
credit commits and nothing else: sign-in, notifications and password reset use `users.email`. `userByAuthorEmail`
(`internal/service/commit_email.go`) resolves an author as noreply address, then primary address, then a _verified_
additional address; an unverified one credits nobody, and removing one stops crediting at once. Adding
(`POST /settings/emails`) and removing (`POST /settings/emails/{id}/remove`) confirm like an email change
([Confirming sensitive actions](#confirming-sensitive-actions)) and write `user.email.add` / `user.email.remove` to the
audit log. Adding needs SMTP (`EmailVerificationService.AddAddress` returns `ErrEmailVerificationUnavailable` without
it, and the page hides "Add email"); the primary address has no remove control and an extra cannot be promoted.

An address belongs to one account: `user_emails` has a unique index on `lower(email)`, and triggers on `users` and
`user_emails` (an advisory lock per address, like the owner-name triggers) refuse a primary that equals an extra and an
extra that equals a primary, so sign-up and `UpdateProfile` get `ErrEmailTaken` too. An unverified claim older than the
link's 24 hours is dropped when anyone claims the address, so nobody holds an address they never proved. An account has
at most 10 extras and may add one a minute (counted from the rows it still has).

The link is a separate token (`user_email_tokens`, SHA-256 only, 24 hours, single use) but goes to the same
`/verify-email` page: `Check` and `POST /verify-email` try the primary tokens first, then these. Verifying writes
`user.email.verify` with `additional: true`.

A connected Google account is a sign-in that outlives the current session, so connecting one from settings needs the
password and TOTP code, not just a session. A link made by verified email (step 3) needs no confirmation at sign-in,
because both Google and the account proved the address. Every way to put a different address on the account is
confirmed, and the link is emailed to the account and listed under Connected accounts, where it can be disconnected.
Signing in with it still asks for the TOTP code (see [Two-factor authentication](#two-factor-authentication)).

## Connecting Google to an Existing Account

Account settings → Security → Connected accounts links a Google account to a signed-in account on request, instead of by
matching emails. `OAuthLinkService` holds the rules; `ConnectGoogle`, `DisconnectGoogle` and the link mode of
`GoogleOAuthCallback` call it.

**Connect** (`POST /settings/connected-accounts/google`, form `password` and `code`):

1. Refused unless `oauth.google_client_id` and `oauth.google_client_secret` are set, and unless the password (plus the
   TOTP code, when TOTP is on; backup codes aren't accepted) is correct. A session alone is not enough, so a stolen
   session cannot plant a Google sign-in that outlives it. Accounts without a password (created by Google, LDAP or SAML
   sign-up) cannot re-authenticate, so they cannot connect.
2. `BeginLink` stores a random 32-byte state for 5 minutes in `oauth_states` (migration 088), bound to the user and the
   purpose `link`. Only its SHA-256 is stored, and a newer connect replaces the user's pending one. The raw state goes
   into the `oauth_link_state` cookie (HttpOnly, `Path=/auth/google/callback`) and into Google's authorization URL,
   which asks Google to let the user pick an account (`prompt=select_account`). The redirect is a 303, so the browser
   does not re-post the password to Google.

**Callback, link mode**: `GoogleOAuthCallback` runs link mode only when the `oauth_link_state` cookie matches the
`state` parameter; otherwise it runs the login flow above, unchanged. The route runs `optAuthMW` so link mode can read
the session. Link mode clears the cookie, then:

1. `ConsumeLinkState` deletes the state before anything else can refuse, so every attempt spends it, and returns the
   `LinkGrant` that `Link` requires: a replay, an expired state, a state started by another account, or one that reaches
   a signed-out browser is refused and cannot be retried.
2. The signed-in user must be the one who started the flow.
3. Google must report `verified_email`, and its userinfo must carry an `id`.
4. If that Google ID is linked to this account, nothing changes. If it is linked to another account, or this account is
   already linked to a different Google ID, the link is refused. The update only runs `WHERE oauth_provider = ''`, and
   `users_oauth_idx` refuses a Google ID another account took meanwhile.
5. Link mode never creates an account or issues a session cookie. Errors return to
   `/settings?profile_error=google_…#connected-accounts`; success shows a one-time notice through the
   `cz_settings_notice` cookie.

**Disconnect** (`POST /settings/connected-accounts/google/disconnect`, form `password` and `code`) needs the same
re-authentication and clears `oauth_provider`/`oauth_id`. An account without a password is refused
(`ErrReauthNoPassword`), and the store's update also requires a password, so the account's only sign-in is never
removed.

Both changes write an audit entry (`user.oauth.connect` with the Google ID and email, `user.oauth.disconnect` with the
Google ID) and, when SMTP is configured, email the account a notice. The notice ignores notification preferences, since
muting it would hide a takeover. Both routes need CSRF like any cookie-authenticated form post, and are closed to
OAuth-app tokens.

## Usernames

Usernames and organization names are repository path segments, so a new one must match
`^[A-Za-z0-9][A-Za-z0-9_-]{0,38}$` and not be a reserved route segment, compared case-insensitively:
`activity admin api apps attachments attention auth authorizations avatars cloudzilla-actions explore file-row fragments from-template ghost gists healthz invitations invite issues latest login logout new notifications oauth organizations orgs pulls read-all readyz register repos search settings setup stars static terms topic unread-count v2 verify-email`
(`v2` is the container registry's prefix; startup logs a warning naming an existing account called `v2`, which is
unreachable at its old URL. `service.ValidateOwnerName`, checked only on create; a router test fails if a top-level
route segment is missing from the list). Setup, registration, signup, invites and `POST /api/v1/orgs` reject anything
else. Google OAuth derives the username from the display name (falling back to the email's local part, then `user`) by
dropping other characters; LDAP/SAML replace other characters with `_`, falling back to `sso_user`.

Users and organizations share one namespace (`/{owner}` and `<repos_root>/<owner>/`), compared case-insensitively, so
`Acme` can't be registered while org `acme` exists. Every user and organization insert checks this in the same statement
(`ownerNameTakenCond` in `internal/store/user_store_create.go`) and refuses a taken name with `ErrUsernameTaken`, or
`ErrOrgNameTaken` for `OrgService.Create`; Google OAuth moves on to the next numbered candidate (`2`, `3`, …) instead.
Triggers from migration 080 also lock each exact name, so two concurrent creates of one name cannot both take it.

A username can be changed ([Username rename](./username-rename.md)). The old name is held for 90 days
(`accounts.username_hold`), so every insert and rename above refuses it to anyone else, and it redirects until taken.

An organization can be renamed too ([Rename](./organizations.md#rename)); the new name follows the same rule and
namespace. The old name stays in `org_aliases` and redirects to the renamed org, but it is not held: any user or
organization insert or rename onto it succeeds, and the same trigger deletes the alias (and the repo aliases under that
name) in that statement.

## Account Deletion

`POST /settings/delete-account` calls `UserService.DeleteUser`. In one transaction, `UserStore.DeleteWithOwnedRepos`
deletes the user's personal repositories (soft-deleted ones included) and everything in them, drops the user's pending
review requests, hands what the user wrote in repos they don't own, org repos included, to the
[ghost user](#the-ghost-user), and deletes the user row, which cascades to gists, keys, tokens, stars, watches,
reactions and activity. Org repos have no `owner_id`, so they stay with their org: their `created_by` becomes `NULL`,
and a `deleted_by` naming the user passes to the ghost. The user's export objects (`exports/<user id>/…`) are deleted
after the transaction commits, like the avatar; see [Account export](./storage.md#account-export).

`DeleteUser` first refuses (`ErrSoleOrgOwner`, shown as `sole_org_owner`) while the user is the only owner of an
organization, and (`ErrLastSuperadmin`, shown as `last_superadmin`) while they are the only active superadmin, before
touching any directory; the transaction re-checks the latter under the lock described in
[Managing accounts](#managing-accounts). The transaction checks again with every org the user belongs to locked, the
lock that promoting, demoting or removing a member also takes. Around that transaction, `RepoService.DeleteWithOwner`
handles the repo directories:

1. `DeleteWithOwner` renames each personal repo's `<name>.git` and `<name>.wiki.git` to `.deleted.<unix_ts>`.
2. If the transaction fails (for example `ErrOwnedReposChanged`, when a repo was created or restored after step 1), it
   renames them back.
3. Once the row is gone, it removes those directories and the copies of every personal repo the user had soft-deleted,
   which `PurgeExpired` can no longer find. A wiki that a soft delete from before wikis moved with their repo left at
   `<name>.wiki.git` goes too, unless another row still names it.

The freed username can then be registered or taken as an org name; names the account had before stay
[held](./username-rename.md#the-hold). Repo creation refuses any name whose directory still exists, so nothing the old
account left on disk is ever served under the new owner.

### The actions bot

A Workflow token acts as the built-in user `cloudzilla-actions` ([Workflow token](#workflow-token)). Migration 186
creates it, with `actions_bot_user_id()`, on the pattern of the ghost below: no password, identity or verified email,
notification email off, a reserved name (or the next free `cloudzilla-actions<n>`), and a trigger that refuses to delete
the row. Lookups by name, email or search prefix and the account count skip it (`notBuiltIn`), and
`NotificationStore.Create` refuses it a notification. It holds no role anywhere: without a grant in the request context
it reads what anyone may read.

### The ghost user

A deleted account's issues, pull requests, comments, reviews, discussions and other contributions to repos it didn't own
stay, credited to `ghost`. Migration 089 creates that user and an SQL function, `ghost_user_id()`, returning its ID; if
an account named `ghost` already exists, the ghost takes the first free `ghost<n>` instead.

`ghostReassignments` in `internal/store/user_store_delete.go` lists the columns the delete moves to the ghost: every
reference to `users(id)` with no `ON DELETE` action, which would otherwise block it. Usernames copied into those rows
(`author_name`, `actor_name`) are rewritten too, so whoever registers the freed name isn't credited. A migration that
adds such a reference must give it an `ON DELETE` action or add it to the list;
`TestGhostReassignments_CoverEveryUserFKWithoutDeleteAction` fails until it does.

- **Sign-in:** the ghost has no password, OAuth or SSO identity, token or key, and email lookups skip it. Notification
  email is off.
- **Lookups:** lookups by username, email or search prefix skip it (`notBuiltIn`), so nobody can add it to an org,
  transfer a repo or org to it, add it as a collaborator, assign it, mention it or request its review. `/ghost` and
  `GET /api/v1/users/ghost` return 404. Lookups by ID still load it for the content it holds.
- **Setup:** `IsSetupComplete` counts accounts without it (`UserStore.CountAccounts`), so a fresh install still starts
  at `/setup`.
- **Name:** `ghost` is a reserved owner name, and the row itself holds its name against case variants. A trigger refuses
  to delete the row.
- **Reviews:** submitted reviews pass to the ghost and stay on the pull request, but count toward neither merge gate.
  `CountApprovals`, used by branch protection and by the count the pull request page shows, skips them, and a ghost's
  `changes_requested` doesn't block merging, since nobody could withdraw it. The one-review-per-reviewer index excludes
  the ghost, so it can hold several reviews on one pull.
- **Imported records:** what an [import](./repo-import.md#outside-authors) brings belongs to the ghost too, with
  `imported_author_id` naming the Outside author. An account can claim a name it is offered, which gives it an author's
  rights on those records, private issues included. Deleting the account returns them to the Outside author, not to a
  plain ghost. An imported review counts toward neither merge gate, claimed or not.
- **Invitations:** pending instance invitations the user sent stay valid, sent by `ghost`. Delete them from the admin
  page to revoke them.

## Managing accounts

`/admin/users` lists every account but the ghost, 50 a page, newest first. `q` matches any part of a username or email,
ignoring case (`%`, `_` and `\` are literal; the leading wildcard means a scan of `users`, accepted for its size);
`role` (`superadmin`, `user`), `status` (`active`, `suspended`) and `twofactor` (`on`, `off`) filter it, and an unknown
value matches everything. Sorting and paging keep every filter. `sort` (`created`, `username`, `email`) and `dir`
(`asc`, `desc`) order it; an unknown value falls back to newest first. `/admin/audit-log` takes the same two parameters
over `time`, `actor`, `action` and `target` (below `sm`, where the columns fold into one, `components.SortStrip` puts
all four links in its heading), and filters by `actor` (a case-insensitive name prefix), `action`, `target_type` and
`from` / `to` (`YYYY-MM-DD`, both UTC days inclusive; an unparsable date is ignored). Action and target type are selects
of the values in `model.AuditActions` and `model.AuditTargetTypes`, each with a readable label
(`TestAuditChoices_CoverEveryConstant` fails when a new `AuditAction*` or `AuditTarget*` constant has none); a value
outside the list, from an old bookmark, stays selected. A filtered empty result names the filters in force and offers
**Clear filters**. It shows each entry's metadata in a Details column, where a value that is an RFC 3339 time renders as
a UTC date and time. The row times carry `data-local-time="fixed"`, which `static/local-time.js` skips, so the filters,
the rows and the labels all name UTC whatever zone the browser is in. The actor links to its profile, and a `user`,
`org` or `repo` target to its page, only while the row still exists (`AuditLogStore.List` joins them, so there is no
per-row lookup). `/admin/users/{username}` shows one account (email and verification, role, status, 2FA, sign-in
methods, created date, last web sign-in from the latest `login` audit entry, organizations it solely owns) and its
actions; the action rows say the account is emailed only when SMTP is configured. An unknown username or the ghost is
a 404.

Each action is a `POST /api/v1/admin/users/{username}/…`, needs the acting admin's
[confirmation](#confirming-sensitive-actions), refuses the admin's own account (`ErrAdminSelf`; use Settings), and
writes an audit entry with the admin as actor and the account as target. `password-reset-link` answers with the link and
`delete` redirects to the list, `rename` to the account's new address; the rest reload the page. The page also lists the
account's former usernames, and `/admin/users` those of deleted accounts; **Release** there posts to
`/api/v1/admin/held-names/{name}/release` and writes `admin.user.name_release`:

| Action                        | Effect                                                                                                                                                                                                                                                                                                                                                                                                                    | Also refused when                                                                                                                              | Audit action                                                             |
| ----------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------ |
| `suspend` (optional `reason`) | Sets `suspended_at` and bumps `session_version` in one `UPDATE`, so unsuspending doesn't revive old sessions. The dialog asks for the username and names organizations the user solely owns                                                                                                                                                                                                                               | It would leave no active superadmin                                                                                                            | `admin.user.suspend` (reason)                                            |
| `rename` (`new_username`)     | Changes the username, past the limit of three held names; mails a security notice ([Username rename](./username-rename.md))                                                                                                                                                                                                                                                                                               | See [Who may rename](./username-rename.md#who-may-rename)                                                                                      | `admin.user.rename` (from, to)                                           |
| `unsuspend`                   | Clears `suspended_at`. Tokens, keys and app grants work again; sessions don't                                                                                                                                                                                                                                                                                                                                             | —                                                                                                                                              | `admin.user.unsuspend`                                                   |
| `promote`                     | `is_superadmin = TRUE`                                                                                                                                                                                                                                                                                                                                                                                                    | The account is suspended (`ErrUserSuspended`)                                                                                                  | `admin.user.promote`                                                     |
| `demote`                      | `is_superadmin = FALSE`                                                                                                                                                                                                                                                                                                                                                                                                   | It would leave no active superadmin                                                                                                            | `admin.user.demote`                                                      |
| `reset-2fa`                   | Clears the TOTP secret, flag and backup codes; mails a security notice. Sessions stay signed in and passkeys stay. `cz-admin reset-2fa` does the same for any account, including the operator's own (see [Two-factor authentication](#two-factor-authentication))                                                                                                                                                         | —                                                                                                                                              | `admin.user.2fa_reset`                                                   |
| `remove-passkeys`             | Deletes every [passkey](#passkeys) of the account, those made for an old address too; mails a security notice. 2FA and sessions stay. `cz-admin remove-passkeys` does the same for any account                                                                                                                                                                                                                            | —                                                                                                                                              | `admin.user.passkeys_remove` (count)                                     |
| `revoke-credentials`          | Deletes the account's passkeys, PATs, SSH keys, signing keys and OAuth app authorizations and bumps `session_version`; mails a security notice. Deploy keys and OAuth apps it owns stay                                                                                                                                                                                                                                   | —                                                                                                                                              | `admin.user.credentials_revoke` (counts)                                 |
| `password-reset-link`         | `PasswordResetService.IssueLink` with `issued_by = admin`: a 24-hour [reset link](#resetting-a-forgotten-password) that replaces any outstanding one. The response is the link, shown once (htmx swaps it into the page; otherwise JSON `{link, expires_at}`), with `Cache-Control: no-store`. Mails a security notice without the link. The audit entry is written before the response, and a failed write shows no link | The account is suspended (`ErrUserSuspended`) or has no password (`ErrPasswordResetNoPassword`), both 409                                      | `user.password.reset_link` (`issued_by`), the same action the CLI writes |
| `unlink`                      | Removes the SAML and SCIM link and ends sessions; the account keeps everything else, and its owner can sign in again with a reset link or a passkey ([sso](./sso.md#needs-attention))                                                                                                                                                                                                                                     |
| `delete` (`confirm_username`) | `UserService.DeleteUser`, as for [self-service deletion](#account-deletion)                                                                                                                                                                                                                                                                                                                                               | The account solely owns an organization (an admin can [add another owner](#adding-an-organization-owner)); it would leave no active superadmin | `admin.user.delete` (email)                                              |

An **active superadmin** is `is_superadmin AND suspended_at IS NULL`, excluding the ghost. Refusing the admin's own
account keeps one admin alone from removing the last one; for concurrent actions, suspend, demote and account deletion
each lock every active superadmin row (`SELECT … FOR NO KEY UPDATE`, ordered by id, before any other row lock) and
re-count in the same transaction (`keepActiveSuperadmin`), so of two admins removing each other, the second fails with
`ErrLastSuperadmin`.

### Creating an account

**Create account** on `/admin/users` opens a dialog (username with registration's hint, `components.UsernameRules`;
email; optional name) that posts to `POST /api/v1/admin/users`, behind the admin's
[confirmation](#confirming-sensitive-actions). `UserService.CreateByAdmin` validates the username (`ValidateOwnerName`)
and the address, and refuses a taken one (any case) with `ErrUsernameTaken` or `ErrEmailTaken`, which the dialog shows
inline on the field. The account:

- gets a bcrypt hash of 32 random bytes nobody sees, not an empty hash: an empty one marks a single sign-on account,
  which `IssueLink` refuses and the forgot-password mail treats as having no password. No password signs it in until the
  link sets one;
- is `is_invited = TRUE`, so `allow_login = false` doesn't lock out an account an admin just made, as for an accepted
  [invitation](#invitation-system);
- starts with its email unverified, and is mailed the verification link when SMTP is configured (an admin can still
  [mark it verified](#email-verification)).

The handler then issues `PasswordResetService.IssueLink(…, PasswordResetByAdmin)` and writes `admin.user.create` (target
the new account, metadata `email`) with `RecordNow` before answering: a link that isn't in the audit log is never shown.
The dialog shows the [reset link](#resetting-a-forgotten-password) once, with Copy and a note that it works once and
lasts 24 hours; only its hash is stored, and closing the dialog drops it from the page. Without HTMX the route answers
`201` with `username`, `link` and `expires_at`, or a `writeError` 400/409.

### Adding an organization owner

Org permission checks look only at `org_members`, so a superadmin has no standing access to an organization outside
[admin mode](#admin-mode). When an org's only owner is suspended, nobody can manage it, and an admin can't delete that
owner (`ErrSoleOrgOwner`). The admin user page lists such orgs under "Sole owner of", each with a field for a new
owner's username (`POST /api/v1/admin/orgs/{org}/owners`: `username`, optional `from`, the user page to return to);
[`/admin/organizations`](#repositories-and-organizations) finds them with `owners=none` and offers the same action. It
needs the admin's [confirmation](#confirming-sensitive-actions) and writes `admin.org.owner_add` (target the org,
`username` in the metadata).

`OrgService.AdminAddOwner` promotes a member or adds a non-member as owner; for an existing owner it changes nothing.
The ghost is a 404 and a suspended account `ErrUserSuspended` (409), since a suspended owner couldn't manage anything.
The superadmin doesn't become a member unless they name themselves. It can't remove or demote an owner: the new owner
does that, or the admin deletes the account once the org has another owner.

### Repositories and organizations

`/admin/repositories` lists every repository and `/admin/organizations` every organization, 50 a page, with search,
filters and sorting in the query string like `/admin/users`. An unknown filter value matches everything, and a page past
the end shows the last one.

| Page                   | Filters                                                                                                                               | Sort keys                                     | Actions                                          |
| ---------------------- | ------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------- | ------------------------------------------------ |
| `/admin/repositories`  | `q` (part of `owner/name`), `state` (`active`, `archived`, `deleted`; none lists all but deleted), `visibility` (`public`, `private`) | `updated`, `created`, `name`, `size`          | Transfer, archive, unarchive, delete and restore |
| `/admin/organizations` | `q` (part of the name or display name), `owners=none` (no owner who can sign in)                                                      | `created`, `name`, `members`, `repos`, `size` | Add owner and delete                             |

- **No admin mode needed to look.** The lists show a private repository's owner, name, visibility, state, size and
  dates, and nothing from inside it, its description included (`model.AdminRepoRow` has no field for it). Outside
  [admin mode](#admin-mode) a private repository of someone else isn't linked and has no actions, and the page links to
  `/admin/mode` and back. Restoring a repository and adding an owner work without it.
- **The actions are the owner's own routes**, with their confirmations, refusals and audit entries. The forms send
  `return_to`, which `adminReturn` honours only for these two pages, so the admin lands back on the same filtered list.
- **Restore** sends `repo_id`, because an organization can have several deleted repositories with one name. Without it
  the newest is restored. The list shows who deleted it, when, and the day it is purged.
- **Size** is `repositories.size_bytes`, Git and wiki, as [quotas](./configuration.md#quotas) measure it; "Not measured"
  until the first measurement. LFS is shown beside it, isn't a sort key, and isn't in an organization's total.
- **Deleting an organization** is offered only when it has no live repositories. The dialog says how many deleted ones
  can't be restored afterwards.

### Audit log API

`GET /api/v1/admin/audit-log` ([parameters and response](./api-reference.md#audit-log)) is for collectors such as a
SIEM. It returns everything the log holds, IP addresses and emails included, and is open to a superadmin's session and
to a personal access token with **`audit:read`**.

- **Creating the token** takes a superadmin (`ErrAuditTokenSuperadmin`) and an expiry within a year
  (`ErrAuditTokenNoExpiry`). A [signing key](#confirming-sensitive-actions) is optional.
- **Using it.** Token claims never carry `IsSuperadmin`, so the route sits outside the `/api/v1/admin` group and
  `mayReadAuditLog` looks the owner up on every request. A demoted or suspended superadmin's token stops working at
  once.
- **Actors without an ID.** What the identity provider did has the actor name `scim` or `saml` and a `null` actor ID,
  which tells it from an account of that name.
- **Private branches.** Every superadmin and every collector reads the log, so an entry about a
  [private branch](./private-branches.md) says `(private branch)` where the name would be, and names the kind of a
  bypassed rule without the commit or path that broke it. So does an entry about a branch that doesn't exist yet, in a
  repository that has had private branches.
- **Reading forward.** An entry gets its ID before it commits, so one can appear below an ID a collector has read past.
  With `after`, the answer stops short of anything recorded in the last 5 seconds.

## IP allowlist

A superadmin can restrict the Instance to known networks at `/admin/access-policies`. Each rule is a CIDR range or a
single address, IPv4 or IPv6, and can be enabled or disabled. **With no enabled rule there is no restriction**; with one
or more, only addresses inside an enabled rule get in. `ip_allowlists` (migration 145) holds the rules, each stored as
its masked prefix (`service.ParseAllowlistRule`): `203.0.113.7/24` is kept as `203.0.113.0/24`, a bare address becomes a
`/32` or `/128`, an IPv4-mapped IPv6 range becomes the IPv4 range, and a `/0` is refused, since it would let everyone in
while looking like a restriction. A range can be listed once.

**What it covers.** Every HTTP request: pages, the JSON API, Git over HTTP and LFS, the `/v2` registry, the runner API
and static assets. `middleware.IPAllowlist` runs right after `ClientIP` and the request log, ahead of rate limiting and
the setup redirect, so a refused address spends no rate budget and never sees `/setup`. Only `/healthz` and `/readyz`,
which are answered before any middleware, are exempt; metrics have their own listener. Loopback isn't exempt either. A
refusal is `403` with the body `Your network address is not allowed to reach this server.`, logged as a warning with the
address and path, and not written to the audit log: it happens before sign-in, and anyone can cause one.

**Client address.** The same one the rate limiter and audit log use: the peer, or the first untrusted hop of
`X-Forwarded-For` when the peer is in `server.trusted_proxies` (see
[deployment](./deployment.md#behind-a-reverse-proxy)). IPv4-mapped addresses are unmapped first. Behind a proxy that
isn't listed, every client has the proxy's address, so a rule for the clients' network refuses all of them.

**SSH.** The SSH server checks the connection's address when a client offers a key, before it looks the key up, for user
keys and deploy keys alike; a refused address fails authentication like an unknown key. There is no PROXY protocol
support, so behind a TCP proxy SSH sees the proxy's address. Allow the proxy, or don't put SSH behind one.

**Caching.** Each server process caches the enabled rules for 10 seconds (`service.IPAllowlistCacheTTL`), so a change
made by `cz-admin` or another replica takes effect within that; a change made on a process's own admin page takes effect
there at once. A database error while reloading keeps the last rules. A process that has never loaded them answers `503`
(and SSH refuses) until it can, retrying at most once a second.

**No superadmin bypass** ([ADR 0010](./adr/0010-ip-allowlist-has-no-superadmin-bypass.md)). A signed-in superadmin from
outside the list is refused like anyone else. Instead, any change from the page (add, enable, disable, delete) that
would leave the requesting address blocked is refused with `409` and the reason. The change and the check run in one
transaction holding a table lock, so two changes that are each safe alone can't together lock the admin out. Disabling
or deleting the last enabled rule is always allowed: it turns the list off.

**The page.** `/admin/access-policies` (superadmin only) lists the rules, shows the address the server sees for you and
whether a rule covers it, and adds, enables, disables and deletes rules. Every change takes the
[confirmation](#confirming-sensitive-actions) and writes `admin.ip_allowlist.add`, `.enable`, `.disable` or `.delete`
with the rule as target (`ip_allowlist_rule`, named by its CIDR) and its `label` in the metadata.

**Locked out.** On the server, [`cz-admin ip-allowlist`](./configuration.md#cz-admin-ip-allowlist) `disable --all` turns
the list off; `list`, `add` and `disable <id>` do the rest. The command skips the self-lockout check, since it has no
requesting address, and audits with no actor ID and the actor name `cz-admin`.

## Admin mode

A superadmin is a normal user for repositories and organizations. To open or change another user's settings they **enter
admin mode** at `GET /admin/mode` (the user menu's "Enter admin mode", or the link on the 403 of a repository or
organization settings page). [ADR 1](./adr/0001-superadmin-admin-mode.md) records why.

- **Entering** (`POST /admin/mode`, `next` optional) takes the [confirmation](#confirming-sensitive-actions), with its
  failure limit. It sets an HttpOnly `<auth.cookie_name>_admin` cookie holding a random token; `admin_modes`
  (migration 117) keeps its SHA-256, the user, the `session_version` at entry, `expires_at` and `ended_at`. Only that
  browser has admin rights.
- **Length.** `auth.admin_mode_ttl`, one hour by default ([configuration](./configuration.md)). The admin-mode page says
  so: it ends after that time, or sooner on Leave admin mode, sign-out or a password change.
- **Ending.** `POST /admin/mode/leave`, logout, a `session_version` bump (**Sign out other sessions**, a password change
  or reset, suspension), losing the superadmin role, or the expiry. The banner, the admin-mode page and the **Admin
  mode** tab at the end of the admin tab strip show when it ends; outside admin mode the tab says it is off.
- **Cookie sessions only.** `middleware.WithAdminMode` is on `authMW` and `optAuthMW`; it skips PATs, OAuth-app tokens
  and a session JWT sent as a bearer header, and the git smart-HTTP routes use an auth middleware without it. SSH never
  sees it. See [git-transport](./git-transport.md#repository-permission-rules).
- **What it widens.** `RepoService.IsOwner`, `CanRead`, `CanWrite` and `CanManage`, and `OrgService.IsOwner` and
  `IsMember`, pass for the admin-mode user, after the ordinary check fails. The request context carries that user's id
  (`internal/adminmode`) and a check for any other `userID`, such as a notification recipient, is unchanged. Owner-only
  actions (transfer, delete, the `admin` role) are included. SQL list filters (`readableBy`, `ownedBy`) are not.
- **Audit.** `admin.mode.enter`; `admin.mode.leave` with `reason` `left`, `expired` or `revoked`; and
  `admin.mode.action` for each POST, PUT, PATCH or DELETE that passed only through the override (`method`, `path`,
  `target_type`, `target`, `status`). Viewing a private repository writes nothing.

## Suspended accounts

`users.suspended_at` (migration 103) is set while an account is suspended. Who did it, and why, are in the audit log. A
suspended account loses every way in:

| Way in                                                 | Where it's refused                                                                                                                                                                                         |
| ------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Web session (cookie or bearer JWT)                     | `UserStore.SessionState` excludes suspended users, so `sessionLive` drops the session on its next request                                                                                                  |
| Password, Google, LDAP, SAML, passkey and TOTP sign-in | `UserService.generateJWT` and `SSOService.generateJWT`, where every session is minted, return `ErrAccountSuspended`                                                                                        |
| Personal access token, API                             | `AccessTokenService.Validate`; `servePAT` answers `403 {"error":"account_suspended"}` on `authMW` and `optAuthMW` alike, never anonymous                                                                   |
| Personal access token, git HTTP                        | `resolveGitUser` answers `403`, not `401`, so git keeps the stored credential                                                                                                                              |
| OAuth app token                                        | `OAuthAppService.ResolveOAuthToken`; `serveOAuth` answers as for a PAT                                                                                                                                     |
| SSH user key                                           | `SSHKeyService.AuthenticatePublicKey`; the handshake fails                                                                                                                                                 |
| SSH deploy key                                         | `sessionHandler` refuses a deploy key on a personal repo whose owner is suspended. `deploy_keys` records no creator, so keys on org repos keep working                                                     |
| Password reset                                         | `PasswordResetService.Request` mails nothing, `IssueLink` returns `ErrUserSuspended`, and `passwordResetUsable` makes any outstanding link invalid, so nobody can set a password to use after unsuspension |

The suspension message, "This account is suspended. Contact your administrator.", appears only once the password (or
provider) has checked out, so it doesn't tell a stranger the account exists. `POST /api/v1/auth/login` answers
`403 {"error":"account_suspended"}`.

An identity provider can suspend too, over [SCIM](./sso.md#provisioned-accounts). `users.suspended_by_scim` marks those,
and the identity provider lifts only its own: a suspension or unsuspension by an admin clears the mark.

Nothing changes for other users: the profile, repositories, issues and comments stay, and collaborators keep their
access to the account's repositories. Superadmins see a "Suspended" badge on the profile. `wantsEmail` skips suspended
accounts, so they get no notification mail, immediate or digest; security notices still go out. OAuth apps the account
owns keep serving the users who authorized them.

---

## Full Endpoint Authorization Matrix

### Instance / Admin Endpoints

| Method   | Path                                                                                                                                       | Auth                  | AuthZ                                                                | Handler                                                                                                                                              |
| -------- | ------------------------------------------------------------------------------------------------------------------------------------------ | --------------------- | -------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------- |
| GET      | `/admin/settings`                                                                                                                          | authMW + superadminMW | Superadmin only                                                      | PageAdminSettings                                                                                                                                    |
| GET      | `/admin/users`                                                                                                                             | authMW + superadminMW | Superadmin only                                                      | PageAdminUsers                                                                                                                                       |
| GET      | `/admin/users/{username}`                                                                                                                  | authMW + superadminMW | Superadmin only                                                      | PageAdminUser                                                                                                                                        |
| GET      | `/admin/audit-log`                                                                                                                         | authMW + superadminMW | Superadmin only                                                      | PageAuditLog                                                                                                                                         |
| GET      | `/admin/repositories`, `/admin/organizations`                                                                                              | authMW + superadminMW | Superadmin only                                                      | PageAdminRepos / PageAdminOrgs                                                                                                                       |
| GET      | `/api/v1/admin/audit-log`                                                                                                                  | authMW                | Superadmin session, or a superadmin's `audit:read` token (handler)   | ListAuditLogAPI                                                                                                                                      |
| GET/POST | `/admin/sso`                                                                                                                               | authMW + superadminMW | Superadmin only                                                      | PageSSOSettings / SaveSSOConfig                                                                                                                      |
| POST     | `/admin/sso/test`                                                                                                                          | authMW + superadminMW | Superadmin only, with confirmation                                   | TestSSOConfig                                                                                                                                        |
| GET      | `/admin/secret-scanning`                                                                                                                   | authMW + superadminMW | Superadmin only                                                      | PageAdminSecretScanning                                                                                                                              |
| POST     | `/admin/secret-scanning/modes`, `/paths`, `/rules`, `/rules/try`, `/rules/delete`                                                          | authMW + superadminMW | Superadmin, browser session                                          | SaveAdminSecretModes, SaveAdminSecretPaths, SaveAdminSecretRule, TryAdminSecretRule, DeleteAdminSecretRule                                           |
| GET      | `/admin/access-policies`                                                                                                                   | authMW + superadminMW | Superadmin only                                                      | PageAdminAccessPolicies                                                                                                                              |
| POST     | `/api/v1/admin/ip-allowlist`, `/api/v1/admin/ip-allowlist/{id}/enable`, `/disable`, `/delete`                                              | authMW + superadminMW | Superadmin only, with confirmation                                   | AddIPAllowlistRule, EnableIPAllowlistRule, DisableIPAllowlistRule, DeleteIPAllowlistRule                                                             |
| GET      | `/admin/mode`                                                                                                                              | authMW + superadminMW | Superadmin only                                                      | PageAdminMode                                                                                                                                        |
| POST     | `/admin/mode`                                                                                                                              | authMW                | Superadmin, browser session, with confirmation                       | EnterAdminMode                                                                                                                                       |
| POST     | `/admin/mode/leave`                                                                                                                        | authMW                | Any session                                                          | LeaveAdminMode                                                                                                                                       |
| POST     | `/api/v1/admin/settings`                                                                                                                   | authMW + superadminMW | Superadmin only                                                      | UpdateSiteSetting                                                                                                                                    |
| POST     | `/api/v1/admin/terms`                                                                                                                      | authMW + superadminMW | Superadmin only                                                      | UpdateTerms                                                                                                                                          |
| POST     | `/api/v1/admin/signing-key/rotate`                                                                                                         | authMW + superadminMW | Superadmin only                                                      | RotateInstanceSigningKey                                                                                                                             |
| POST     | `/api/v1/admin/invitations`                                                                                                                | authMW + superadminMW | Superadmin only                                                      | CreateInvitation                                                                                                                                     |
| DELETE   | `/api/v1/admin/invitations/{id}`                                                                                                           | authMW + superadminMW | Superadmin only                                                      | DeleteInvitation                                                                                                                                     |
| POST     | `/api/v1/admin/users`                                                                                                                      | authMW + superadminMW | Superadmin only, with confirmation                                   | AdminCreateUser                                                                                                                                      |
| POST     | `/api/v1/admin/users/verify-email`                                                                                                         | authMW + superadminMW | Superadmin only                                                      | AdminVerifyEmail                                                                                                                                     |
| POST     | `/api/v1/admin/users/{username}/suspend`, `/unsuspend`, `/promote`, `/demote`, `/reset-2fa`, `/revoke-credentials`, `/password-reset-link` | authMW + superadminMW | Superadmin only, not on their own account                            | AdminSuspendUser, AdminUnsuspendUser, AdminPromoteUser, AdminDemoteUser, AdminResetUserTOTP, AdminRevokeUserCredentials, AdminIssuePasswordResetLink |
| POST     | `/api/v1/admin/users/{username}/remove-passkeys`                                                                                           | authMW + superadminMW | Superadmin only, not on their own account                            | AdminRemoveUserPasskeys                                                                                                                              |
| POST     | `/api/v1/admin/users/{username}/delete`                                                                                                    | authMW + superadminMW | Superadmin only, not on their own account                            | AdminDeleteUser                                                                                                                                      |
| POST     | `/api/v1/admin/users/{username}/rename`                                                                                                    | authMW + superadminMW | Superadmin only, not on their own account                            | AdminRenameUser                                                                                                                                      |
| POST     | `/api/v1/admin/held-names/{name}/release`                                                                                                  | authMW + superadminMW | Superadmin only                                                      | AdminReleaseUsername                                                                                                                                 |
| POST     | `/api/v1/admin/orgs/{org}/owners`                                                                                                          | authMW + superadminMW | Superadmin only, with confirmation                                   | AdminAddOrgOwner                                                                                                                                     |
| POST     | `/api/v1/admin/sso/{provider}/enabled`                                                                                                     | authMW + superadminMW | Superadmin only                                                      | SetSSOEnabled                                                                                                                                        |
| POST     | `/api/v1/admin/scim/*`                                                                                                                     | authMW + superadminMW | Superadmin only, confirmed: SCIM switch, settings, tokens, conflicts |
| POST     | `/api/v1/admin/sso/groups/*`                                                                                                               | authMW + superadminMW | Superadmin only, confirmed: group source and mappings                |
| *        | `/api/scim/v2/*`                                                                                                                           | SCIMAuth              | A [SCIM token](./sso.md#token) and nothing else                      |
| GET      | `/admin/mirrors`                                                                                                                           | authMW + superadminMW | Superadmin only                                                      | PageAdminMirrors                                                                                                                                     |

### Authentication Endpoints (No Auth Required)

| Method   | Path                                       | Handler                                                                              |
| -------- | ------------------------------------------ | ------------------------------------------------------------------------------------ |
| GET/POST | `/setup`                                   | PageSetup / PageSetupSubmit                                                          |
| GET/POST | `/invite/{token}`                          | PageInvite / PageInviteSubmit                                                        |
| GET/POST | `/register`, `/register/complete/{token}`  | PageRegister / PageRegisterSubmit, PageRegisterComplete / PageRegisterCompleteSubmit |
| GET/POST | `/login`                                   | PageLogin / PageLoginSubmit                                                          |
| POST     | `/api/v1/auth/login`                       | Login                                                                                |
| POST     | `/api/v1/auth/logout`                      | Logout                                                                               |
| GET      | `/auth/google`                             | GoogleOAuthBegin                                                                     |
| GET      | `/auth/google/callback`                    | GoogleOAuthCallback                                                                  |
| POST     | `/auth/ldap`                               | LDAPLogin                                                                            |
| GET      | `/auth/saml`                               | InitiateSAML                                                                         |
| POST     | `/auth/saml/callback`                      | SAMLCallback                                                                         |
| GET      | `/auth/saml/metadata`, `/auth/saml/return` | SAMLMetadata / SAMLReturn                                                            |
| GET      | `/auth/2fa`                                | PageTOTPVerify                                                                       |
| POST     | `/auth/2fa/verify`                         | VerifyTOTP                                                                           |
| POST     | `/auth/passkey`                            | PasskeySignIn                                                                        |
| POST     | `/api/v1/auth/passkey/options`             | PasskeySignInOptions                                                                 |
| POST     | `/api/v1/auth/passkey/2fa-options`         | PasskeySecondFactorOptions (the `cz_totp_pending` cookie authorizes)                 |
| POST     | `/api/v1/auth/passkey/reset-options`       | PasskeyResetOptions (the reset token authorizes)                                     |
| GET/POST | `/verify-email`                            | PageVerifyEmail / VerifyEmailSubmit (optAuthMW; the token authorizes)                |
| GET/POST | `/auth/password/forgot`                    | PageForgotPassword / ForgotPasswordSubmit                                            |
| GET      | `/terms`                                   | PageTerms (public)                                                                   |
| GET/POST | `/auth/password/reset/{token}`             | PageResetPassword / ResetPasswordSubmit (the token authorizes)                       |
| POST     | `/api/v1/auth/device/code`                 | DeviceCode (no auth; 20 requests an hour and 5 live grants per IP)                   |
| POST     | `/api/v1/auth/device/token`                | DeviceToken (no auth; the device code authorizes)                                    |

`/auth/google/callback` runs `optAuthMW`: its [link mode](#connecting-google-to-an-existing-account) needs the session.

### User-Scoped Endpoints (Own Data Only)

Where a row asks for the password and TOTP code, a [passkey](#passkeys) does too, except on `/settings/password` and
`/settings/connected-accounts/*`.

| Method                | Path                                                            | Auth      | AuthZ                                                                                                | Handler                                  |
| --------------------- | --------------------------------------------------------------- | --------- | ---------------------------------------------------------------------------------------------------- | ---------------------------------------- |
| GET                   | `/settings`                                                     | authMW    | Own user                                                                                             | PageSettings                             |
| GET                   | `/login/device`                                                 | optAuthMW | Signed-out users are redirected to `/login?next=/login/device`; `user_code` in the query is ignored  | PageDeviceEntry                          |
| POST                  | `/login/device`                                                 | authMW    | Own user; 50 requests an hour per user, `429` beyond                                                 | DeviceLookup                             |
| GET                   | `/login/device/confirm`                                         | authMW    | Own user; needs the `cz_device_code` cookie                                                          | PageDeviceConfirm                        |
| POST                  | `/login/device/approve`                                         | authMW    | Own user; approving needs password / TOTP code / email code (`403`, `429`), denying needs nothing    | DeviceApprove                            |
| POST                  | `/settings/profile`                                             | authMW    | Own user; password + TOTP code to change the email                                                   | UpdateProfile                            |
| POST                  | `/settings/profile-readme`                                      | authMW    | Own user                                                                                             | UpdateProfileReadme                      |
| POST                  | `/settings/notifications`                                       | authMW    | Own user                                                                                             | UpdateNotificationSettings               |
| POST                  | `/settings/email`                                               | authMW    | Own user                                                                                             | UpdateEmailSettings                      |
| POST                  | `/settings/email/resend-verification`                           | authMW    | Own user; one link a minute                                                                          | ResendVerificationEmail                  |
| POST                  | `/settings/export`                                              | authMW    | Own user; one a day, one in flight                                                                   | RequestExport                            |
| POST                  | `/settings/export/{id}/download`                                | authMW    | Own export; password + TOTP code (or the account's other factors)                                    | DownloadExport                           |
| POST                  | `/settings/delete-account`                                      | authMW    | Own user                                                                                             | DeleteAccount                            |
| POST                  | `/settings/sessions/revoke`                                     | authMW    | Own user                                                                                             | RevokeSessions                           |
| POST                  | `/settings/password`                                            | authMW    | Own user; current password + TOTP code; refused without a password                                   | ChangePassword                           |
| POST                  | `/settings/confirm-code`                                        | authMW    | Own user; one code a minute, five an hour                                                            | SendConfirmCode                          |
| POST                  | `/settings/reauth/{provider}`                                   | authMW    | Own user                                                                                             | StartProviderSignIn                      |
| POST                  | `/settings/emails`, `/settings/emails/{id}/remove`              | authMW    | Own user; password + TOTP code (or the account's other factors)                                      | AddUserEmail / RemoveUserEmail           |
| POST                  | `/settings/connected-accounts/google`                           | authMW    | Own user; password + TOTP code re-auth                                                               | ConnectGoogle                            |
| POST                  | `/settings/connected-accounts/google/disconnect`                | authMW    | Own user; password + TOTP code re-auth; refused without a password                                   | DisconnectGoogle                         |
| POST                  | `/settings/security/setup`                                      | authMW    | Own user                                                                                             | SetupTOTP                                |
| POST                  | `/api/v1/user/totp/enable`                                      | authMW    | Own user (claims.UserID); password                                                                   | EnableTOTP                               |
| POST                  | `/api/v1/user/rename`, `/api/v1/user/held-names/{name}/release` | authMW    | Own user (claims.UserID); password + TOTP code                                                       | RenameUser / ReleaseUsername             |
| POST                  | `/api/v1/user/held-names/{name}/stop-redirect`                  | authMW    | Own user (claims.UserID)                                                                             | StopUsernameRedirect                     |
| POST                  | `/api/v1/user/totp/disable`                                     | authMW    | Own user (claims.UserID); password + TOTP code                                                       | DisableTOTP                              |
| POST                  | `/api/v1/user/passkeys/options`                                 | authMW    | Own user (claims.UserID); with confirmation                                                          | PasskeyAddOptions                        |
| POST                  | `/api/v1/user/passkeys`                                         | authMW    | Own user (claims.UserID); needs the challenge of a confirmed options request                         | AddPasskey                               |
| POST                  | `/api/v1/user/passkeys/confirm-options`                         | authMW    | Own user (claims.UserID)                                                                             | PasskeyConfirmOptions                    |
| PATCH                 | `/api/v1/user/passkeys/{id}`                                    | authMW    | Own user (claims.UserID)                                                                             | RenamePasskey                            |
| POST                  | `/api/v1/user/passkeys/{id}/remove`                             | authMW    | Own user (claims.UserID); with confirmation                                                          | RemovePasskey                            |
| GET/POST/DELETE       | `/api/v1/user/keys`                                             | authMW    | Own user (claims.UserID); POST needs password + TOTP code                                            | SSH key CRUD                             |
| POST/DELETE           | `/api/v1/user/tokens`                                           | authMW    | Own user (claims.UserID); POST needs password + TOTP code                                            | Token create/revoke                      |
| GET/POST/PATCH/DELETE | `/api/v1/user/replies`                                          | authMW    | Own user (claims.UserID)                                                                             | Saved reply CRUD                         |
| POST/DELETE           | `/api/v1/users/{id}/pinned-repos/{repoID}`                      | authMW    | Own user (`{id}` = claims.UserID, else 403); POST needs repo read access (404)                       | PinRepo / UnpinRepo                      |
| POST/DELETE           | `/api/v1/users/{username}/follow`                               | authMW    | Follower is claims.UserID; 404 for an unknown user, 422 for yourself                                 | FollowUser / UnfollowUser                |
| GET                   | `/repos/transfers`                                              | authMW    | Own user: transfers offered to claims.UserID                                                         | PageRepoTransfers                        |
| GET                   | `/api/v1/user/transfers`                                        | authMW    | Own user: transfers offered to claims.UserID                                                         | ListRepoTransfers                        |
| POST                  | `/api/v1/user/transfers/{id}/accept`, `.../decline`             | authMW    | Transfer's recipient (service; 404 otherwise); accept also needs the requester to still own the repo | AcceptRepoTransfer / DeclineRepoTransfer |
| POST/DELETE           | `/api/v1/oauth/apps`                                            | authMW    | Own user (claims.UserID)                                                                             | OAuth app CRUD                           |
| DELETE                | `/api/v1/oauth/authorizations/{id}`                             | authMW    | Own user (claims.UserID)                                                                             | RevokeOAuthAuthorization                 |
| POST/PATCH/DELETE     | `/api/v1/gists`                                                 | authMW    | Own gist (service checks)                                                                            | Gist CRUD                                |
| POST                  | `/settings/keyboard`                                            | authMW    | Own user                                                                                             | UpdateKeyboardSettings                   |

### Organization Endpoints

| Method | Path                                           | Auth      | AuthZ                                                          | Handler               |
| ------ | ---------------------------------------------- | --------- | -------------------------------------------------------------- | --------------------- |
| GET    | `/api/v1/orgs/{org}`                           | optAuthMW | Public                                                         | GetOrg                |
| GET    | `/api/v1/orgs/{org}/members`                   | authMW    | Org member                                                     | ListOrgMembers        |
| POST   | `/api/v1/orgs`                                 | authMW    | Any authenticated user                                         | CreateOrg             |
| POST   | `/api/v1/orgs/{org}/members`                   | authMW    | Org owner (service); password + TOTP code to add an owner      | AddOrgMember          |
| DELETE | `/api/v1/orgs/{org}/members/{username}`        | authMW    | Org owner, or self (service)                                   | RemoveOrgMember       |
| POST   | `/api/v1/orgs/{org}/members/{username}/role`   | authMW    | Org owner (service); password + TOTP code to promote to owner  | UpdateOrgMemberRole   |
| POST   | `/api/v1/orgs/{org}/repos`                     | authMW    | Org owner (service)                                            | CreateOrgRepo         |
| POST   | `/api/v1/orgs/{org}/transfer`                  | authMW    | Org owner (handler and service); password + TOTP code          | TransferOrg           |
| POST   | `/api/v1/orgs/{org}/profile`                   | authMW    | Org owner (service)                                            | UpdateOrgProfile      |
| POST   | `/api/v1/orgs/{org}/repo-defaults`             | authMW    | Org owner (service)                                            | UpdateOrgRepoDefaults |
| POST   | `/api/v1/orgs/{org}/rename`                    | authMW    | Org owner (service); password + TOTP code                      | RenameOrg             |
| POST   | `/api/v1/orgs/{org}/delete`                    | authMW    | Org owner (service)                                            | DeleteOrg             |
| GET    | `/api/v1/orgs/{org}/teams/{slug}/repos`        | authMW    | Org member (404 to others); only an owner gets the grants      | ListTeamRepos         |
| POST   | `/api/v1/orgs/{org}/teams/{slug}/repos`        | authMW    | Org owner (handler and service); the only way to grant `admin` | GrantTeamRepo         |
| DELETE | `/api/v1/orgs/{org}/teams/{slug}/repos/{repo}` | authMW    | Org owner (handler and service)                                | RevokeTeamRepo        |
| POST   | `/orgs/{org}/settings/secrets`                 | authMW    | Org owner (`ownedOrgCI`)                                       | SaveOrgCISecret       |
| POST   | `/orgs/{org}/settings/secrets/{name}/delete`   | authMW    | Org owner (`ownedOrgCI`)                                       | DeleteOrgCISecret     |
| POST   | `/orgs/{org}/settings/runners/tokens`          | authMW    | Org owner (`ownedOrgCI`)                                       | CreateOrgRunnerToken  |
| POST   | `/orgs/{org}/settings/runners/{id}/revoke`     | authMW    | Org owner (`ownedOrgCI`)                                       | RevokeOrgRunner       |

### Repository Endpoints — Read

`readableRepoJSON` answers a repo the caller can't read with the missing repo's 404 (see
[Private Repos Look Missing](#private-repos-look-missing)).

| Method   | Path                                                                                                  | Auth      | AuthZ                               | Handler                                                                   |
| -------- | ----------------------------------------------------------------------------------------------------- | --------- | ----------------------------------- | ------------------------------------------------------------------------- |
| GET      | `/api/v1/repos`                                                                                       | optAuthMW | Repos the caller can read           | ListRepos                                                                 |
| GET      | `/api/v1/repos/{owner}/{repo}`                                                                        | optAuthMW | readableRepoJSON                    | GetRepo                                                                   |
| GET      | `/api/v1/repos/{owner}/{repo}/issues`, `.../issues/{number}` (+ `/title`, `/body`, `/comments`)       | optAuthMW | readableRepoJSON + issue visibility | ListIssues / GetIssue / …                                                 |
| GET      | `/api/v1/repos/{owner}/{repo}/pulls`, `.../pulls/{number}` (+ `/reviews`, `/line_comments`, `/stack`) | optAuthMW | readableRepoJSON                    | ListPulls / GetPull / …                                                   |
| GET      | `/api/v1/repos/{owner}/{repo}/{labels,milestones,releases,stargazers,topics,watch}` (and sub-paths)   | optAuthMW | readableRepoJSON                    | List/Get handlers                                                         |
| GET      | `/api/v1/repos/{owner}/{repo}/statuses/{sha}`, `.../commits/{sha}/status`                             | optAuthMW | readableRepoJSON                    | ListStatuses / GetCombinedStatus                                          |
| GET      | `/api/v1/repos/{owner}/{repo}/comments/{id}/reactions`                                                | optAuthMW | readableRepoJSON                    | ListReactions                                                             |
| GET      | `/api/v1/repos/{owner}/{repo}/{hooks,collaborators,keys,branches/protections}`                        | optAuthMW | readableRepoJSON + CanManage        | ListWebhooks / ListCollaborators / ListDeployKeys / ListBranchProtections |
| GET      | `/fragments/{owner}/{repo}/issues/{number}/comments`                                                  | optAuthMW | readableRepoJSON                    | IssueCommentsFragment                                                     |
| GET      | `/{owner}/{repo}/{issues,pulls,releases,milestones,projects,discussions,stargazers,actions}`          | optAuthMW | readableRepoPage                    | PageIssues / PagePulls / …                                                |
| GET      | `/{owner}/{repo}/{pulse,graphs/contributors,network/dependencies}`                                    | optAuthMW | readableRepoPage                    | PagePulse / PageContributors / PageDependencies                           |
| GET      | `/{owner}/{repo}/{issues,milestones,discussions}/{number}`                                            | optAuthMW | readableRepoPage                    | PageIssueDetail / PageMilestoneDetail / PageDiscussionDetail              |
| GET      | `/{owner}/{repo}/releases/tag/{tagName}`, `.../projects/{id}`                                         | optAuthMW | readableRepoPage                    | PageReleaseDetail / PageProjectDetail                                     |
| GET      | `/{owner}/{repo}/{refs,tree,blob,blame,commits,commit}`                                               | optAuthMW | readableRepoPage                    | Code browser                                                              |
| GET/POST | `/{owner}/{repo}/issues/new`                                                                          | authMW    | readableRepo + contribution level   | PageNewIssue / PageNewIssueSubmit                                         |
| GET/POST | `/{owner}/{repo}/pulls/new`                                                                           | authMW    | readableRepo + contribution level   | PageNewPull / PageNewPullSubmit                                           |

Draft releases need `CanWrite` on top of read access: the release lists and the repository page leave them out, and
every route naming one (tag page, JSON, `title`, `body`, asset download) answers as for a missing release.

### Repository Endpoints — Write (Require CanWrite)

Every row checks `readableRepoJSON` first.

| Method            | Path                                                                                              | Auth   | AuthZ Check                                                                | Handler                                           |
| ----------------- | ------------------------------------------------------------------------------------------------- | ------ | -------------------------------------------------------------------------- | ------------------------------------------------- |
| POST              | `/api/v1/repos/{owner}/{repo}/issues`                                                             | authMW | readableRepoJSON + contribution level (private issue: CanWrite in service) | CreateIssue                                       |
| PATCH             | `/api/v1/repos/{owner}/{repo}/issues/{number}`                                                    | authMW | CanWrite (handler)                                                         | UpdateIssue                                       |
| PATCH             | `.../issues/{number}/{title,body}`, POST `.../priority`                                           | authMW | CanWrite (handler)                                                         | EditIssueTitle / EditIssueBody / SetIssuePriority |
| POST              | `/api/v1/repos/{owner}/{repo}/issues/{number}/comments`                                           | authMW | readableRepoJSON + contribution level (CanManage if locked)                | CreateIssueComment                                |
| POST              | `/api/v1/repos/{owner}/{repo}/pulls/{number}/comments`                                            | authMW | readableRepoJSON + contribution level                                      | CreatePullComment                                 |
| PATCH             | `.../{issues,pulls}/{number}/comments/{id}`                                                       | authMW | Author only                                                                | UpdateComment                                     |
| DELETE            | `.../{issues,pulls}/{number}/comments/{id}`                                                       | authMW | Author OR CanWrite                                                         | DeleteComment                                     |
| POST              | `.../pulls/{number}/comments/{id}/(un)resolve`                                                    | authMW | Comment author, PR author OR CanWrite; comment on this PR                  | (Un)ResolveConversation                           |
| POST              | `/api/v1/repos/{owner}/{repo}/pulls`                                                              | authMW | readableRepoJSON (+ service)                                               | CreatePull                                        |
| POST              | `/api/v1/repos/{owner}/{repo}/stacks`                                                             | authMW | writableRepoJSON                                                           | SubmitStack                                       |
| POST              | `/api/v1/repos/{owner}/{repo}/pulls/{number}/restack`                                             | authMW | contentWritableRepoJSON                                                    | RestackPull                                       |
| POST              | `/api/v1/repos/{owner}/{repo}/pulls/{number}/restack/resolve`                                     | authMW | contentWritableRepoJSON                                                    | ResolveRestack                                    |
| PATCH             | `/api/v1/repos/{owner}/{repo}/pulls/{number}`                                                     | authMW | CanWrite (handler)                                                         | UpdatePull                                        |
| POST              | `/api/v1/repos/{owner}/{repo}/pulls/{number}/reviews`                                             | authMW | CanWrite (handler); not PR author (service)                                | SubmitReview                                      |
| POST/DELETE       | `.../pulls/{number}/reviewers`                                                                    | authMW | CanWrite (handler)                                                         | Add/RemovePullReviewer                            |
| POST              | `.../pulls/{number}/line_comments`                                                                | authMW | readableRepoJSON + contribution level                                      | CreateLineComment                                 |
| PATCH             | `.../pulls/{number}/line_comments/{id}`                                                           | authMW | Author only; comment on this PR                                            | UpdateLineComment                                 |
| DELETE            | `.../pulls/{number}/line_comments/{id}`                                                           | authMW | Author OR CanWrite; comment on this PR                                     | DeleteLineComment                                 |
| POST              | `.../pulls/{number}/line_comments/{id}/apply`                                                     | authMW | CanWrite (handler); suggestion on this PR                                  | ApplySuggestion                                   |
| POST              | `.../pulls/{number}/review_threads/{id}/(un)resolve`                                              | authMW | Thread starter, PR author OR CanWrite; thread on this PR                   | (Un)ResolveReviewThread                           |
| POST/DELETE       | `.../{issues,pulls}/{number}/linked-*/{number}`                                                   | authMW | CanWrite (handler)                                                         | Link/UnlinkIssuePull, Link/UnlinkPullIssue        |
| POST              | `/api/v1/repos/{owner}/{repo}/labels`                                                             | authMW | CanWrite (handler)                                                         | CreateLabel                                       |
| DELETE            | `/api/v1/repos/{owner}/{repo}/labels/{id}`                                                        | authMW | CanWrite (handler)                                                         | DeleteLabel                                       |
| POST/DELETE       | `.../{issues,pulls,discussions}/{number}/labels/{labelID}`                                        | authMW | CanWrite (handler)                                                         | Add/Remove\*Label                                 |
| POST/DELETE       | `.../{issues,pulls}/{number}/assignees`                                                           | authMW | CanWrite (handler)                                                         | Add/Remove\*Assignee                              |
| POST              | `/api/v1/repos/{owner}/{repo}/milestones`                                                         | authMW | CanWrite (handler)                                                         | CreateMilestone                                   |
| PATCH             | `/api/v1/repos/{owner}/{repo}/milestones/{number}` (+ `/title`, `/body`, `/due`)                  | authMW | CanWrite (handler)                                                         | UpdateMilestone / EditMilestone\*                 |
| DELETE            | `/api/v1/repos/{owner}/{repo}/milestones/{number}`                                                | authMW | CanWrite (handler)                                                         | DeleteMilestone                                   |
| POST              | `.../{issues,pulls}/{number}/milestone`                                                           | authMW | CanWrite (handler)                                                         | SetIssueMilestone / SetPullMilestone              |
| POST/PATCH/DELETE | `/api/v1/repos/{owner}/{repo}/releases` (and sub-paths)                                           | authMW | CanWrite (handler)                                                         | Release CRUD                                      |
| POST              | `/api/v1/repos/{owner}/{repo}/statuses/{sha}`                                                     | authMW | CanWrite (handler)                                                         | CreateStatus                                      |
| POST/DELETE       | `/api/v1/repos/{owner}/{repo}/branches`                                                           | authMW | CanWrite (handler)                                                         | CreateBranch / DeleteBranch                       |
| POST/DELETE       | `/api/v1/repos/{owner}/{repo}/tags`                                                               | authMW | CanWrite (handler)                                                         | CreateTag / DeleteTag                             |
| POST              | `/api/v1/repos/{owner}/{repo}/wiki/{slug}`, `.../wiki/order`                                      | authMW | CanWrite (handler)                                                         | CreateOrUpdateWikiPage / WikiSetPageOrder         |
| POST              | `/api/v1/repos/{owner}/{repo}/discussions`                                                        | authMW | readableRepoJSON + contribution level                                      | CreateDiscussion                                  |
| POST              | `.../discussions/{number}/replies`                                                                | authMW | readableRepoJSON + contribution level                                      | CreateReply                                       |
| PATCH             | `.../discussions/{number}`                                                                        | authMW | CanWrite (handler)                                                         | MarkAnswer                                        |
| DELETE            | `.../discussions/{number}/replies/{id}`                                                           | authMW | CanWrite (handler)                                                         | DeleteDiscussionReply                             |
| POST              | `/api/v1/repos/{owner}/{repo}/fork`                                                               | authMW | readableRepoJSON; org owner (service); token targets (handler)             | ForkRepo                                          |
| POST              | `/api/v1/repos/from-template`                                                                     | authMW | Public, non-archived template (service)                                    | CreateFromTemplate                                |
| POST/DELETE       | `/api/v1/repos/{owner}/{repo}/star`                                                               | authMW | readableRepoJSON                                                           | StarRepo / UnstarRepo                             |
| PUT/DELETE        | `/api/v1/repos/{owner}/{repo}/watch`                                                              | authMW | readableRepoJSON                                                           | WatchRepo / UnwatchRepo                           |
| POST              | `.../comments/{id}/reactions`, `.../discussions/{number}/reactions`, `.../replies/{id}/reactions` | authMW | readableRepoJSON + contribution level                                      | Toggle\*Reaction                                  |
| GET/POST          | `/{owner}/{repo}/discussions/new`                                                                 | authMW | readableRepo + contribution level                                          | PageNewDiscussion / PageNewDiscussionSubmit       |
| GET/POST          | `/{owner}/{repo}/milestones/new`                                                                  | authMW | readableRepo + CanWrite                                                    | PageNewMilestone / PageNewMilestoneSubmit         |
| POST              | `/{owner}/{repo}/milestones/{number}`                                                             | authMW | readableRepo + CanWrite                                                    | PageMilestoneDetailAction                         |
| GET               | `/{owner}/{repo}/releases/new`                                                                    | authMW | readableRepo + CanWrite                                                    | PageReleaseNew                                    |
| GET/POST          | `/{owner}/{repo}/new/{ref}`                                                                       | authMW | readableRepo + CanWrite                                                    | PageNewFile / SubmitNewFile                       |
| GET/POST          | `/{owner}/{repo}/edit/{ref}/*`                                                                    | authMW | readableRepo + CanWrite; not archived; branch refs only                    | PageEditFile / SubmitEditFile                     |
| POST              | `/{owner}/{repo}/delete/{ref}/*`                                                                  | authMW | readableRepoJSON + CanWrite; not archived; branch refs only                | DeleteFile                                        |
| GET               | `/{owner}/{repo}/fork`                                                                            | authMW | readableRepo                                                               | PageForkRepo                                      |
| GET               | `/{owner}/{repo}/wiki/new`, `.../wiki/{slug}/edit`                                                | authMW | CanRead (404) + CanWrite                                                   | PageWikiNew / PageWikiEdit                        |
| POST              | `/{owner}/{repo}/sync-fork`                                                                       | authMW | contentWritableRepoJSON                                                    | SyncFork                                          |
| POST              | `/{owner}/{repo}/issues/bulk`                                                                     | authMW | writableRepoJSON                                                           | BulkIssues                                        |
| POST              | `/{owner}/{repo}/pulls/bulk`                                                                      | authMW | writableRepoJSON                                                           | BulkPulls                                         |
| DELETE, POST      | `/api/v1/repos/{owner}/{repo}/pulls/{number}/head-branch`                                         | authMW | contentWritableRepoJSON                                                    | DeletePullHeadBranch, RestorePullHeadBranch       |

### Repository Endpoints — Manage (Require CanManage or Owner)

Every `/api/v1/repos` row checks `readableRepoJSON` first.

| Method                | Path                                                                                                               | Auth   | AuthZ Check                                                                  | Handler                                   |
| --------------------- | ------------------------------------------------------------------------------------------------------------------ | ------ | ---------------------------------------------------------------------------- | ----------------------------------------- |
| PATCH                 | `/api/v1/repos/{owner}/{repo}`                                                                                     | authMW | CanManage (service)                                                          | UpdateRepo                                |
| POST                  | `/{owner}/{repo}/settings/rename`                                                                                  | authMW | readableRepo + CanManage; password + TOTP code                               | RenameRepoSettings                        |
| PATCH                 | `.../issues/{number}/pin`                                                                                          | authMW | CanManage (service)                                                          | PinIssue                                  |
| PATCH                 | `.../issues/{number}/lock`                                                                                         | authMW | CanManage (service)                                                          | LockIssue                                 |
| POST                  | `/{owner}/{repo}/issues/{number}/delete`, `/{owner}/{repo}/issues/delete` (also `pulls`; `discussions` one by one) | authMW | CanManage (handler); browser session; password + TOTP code                   | DeleteConversation / DeleteSeveral        |
| POST                  | `/{owner}/{repo}/issues/{number}/deletion-request` (+ `/withdraw`), also `pulls`, `discussions`                    | authMW | The author (service); browser session                                        | AskForDeletion / WithdrawDeletionRequest  |
| POST                  | `/{owner}/{repo}/issues/{number}/deletion-request/decline`, also `pulls`, `discussions`                            | authMW | CanManage (handler); browser session                                         | DeclineDeletionRequest                    |
| POST/PATCH/DELETE     | `.../branches/protections`                                                                                         | authMW | CanManage (handler)                                                          | BranchProtection CRUD                     |
| POST/PATCH/DELETE     | `.../hooks` (+ `/deliveries`, `/redeliver`)                                                                        | authMW | CanManage (handler); POST needs password + TOTP code                         | Webhook CRUD                              |
| GET/POST/PATCH/DELETE | `/api/v1/orgs/{org}/hooks` (+ `/deliveries`, `/redeliver`)                                                         | authMW | Org `owner` (handler); POST needs password + TOTP code                       | Org webhook CRUD                          |
| POST/DELETE           | `/api/v1/repos/{owner}/{repo}/collaborators`                                                                       | authMW | CanManage (handler); POST needs password + TOTP code                         | Collaborator CRUD                         |
| POST/DELETE           | `/api/v1/repos/{owner}/{repo}/keys`                                                                                | authMW | CanManage (handler); POST needs password + TOTP code                         | DeployKey CRUD                            |
| PUT                   | `/api/v1/repos/{owner}/{repo}/topics`                                                                              | authMW | CanManage (handler)                                                          | SetTopics                                 |
| POST                  | `/api/v1/repos/{owner}/{repo}/transfer`                                                                            | authMW | IsOwner (handler); password + TOTP code                                      | TransferRepo                              |
| DELETE                | `/api/v1/repos/{owner}/{repo}/transfer`                                                                            | authMW | IsOwner (handler and service)                                                | CancelRepoTransfer                        |
| POST                  | `/api/v1/repos/{owner}/{repo}/archive`                                                                             | authMW | IsOwner (service)                                                            | ArchiveRepo                               |
| POST                  | `/api/v1/repos/{owner}/{repo}/unarchive`                                                                           | authMW | IsOwner (service)                                                            | UnarchiveRepo                             |
| POST                  | `/api/v1/repos/{owner}/{repo}/delete`                                                                              | authMW | IsOwner (service)                                                            | DeleteRepo                                |
| POST                  | `/api/v1/repos/{owner}/{repo}/restore`                                                                             | authMW | OwnerID + superadmin (service); 404 otherwise                                | RestoreRepo                               |
| PATCH                 | `/api/v1/repos/{owner}/{repo}/template`                                                                            | authMW | IsOwner (service)                                                            | SetRepoTemplate                           |
| DELETE                | `/api/v1/repos/{owner}/{repo}/wiki/{slug}`                                                                         | authMW | CanManage (handler)                                                          | DeleteWikiPage                            |
| GET                   | `/{owner}/{repo}/settings`                                                                                         | authMW | readableRepo + CanManage                                                     | PageRepoSettings                          |
| POST                  | `/{owner}/{repo}/settings/{general,features,visibility}`                                                           | authMW | readableRepo + CanManage (service)                                           | UpdateRepoGeneral / Features / Visibility |
| POST                  | `/{owner}/{repo}/settings/contributions` (+ `/approved`, `/bans`, `/{id}/delete`)                                  | authMW | manageableRepo + CanManage (service); an `admin` is banned by the owner only | [Contributions](./contributions.md)       |
| POST                  | `/{owner}/{repo}/settings/pulls`                                                                                   | authMW | CanManage (service)                                                          | UpdateRepoPulls                           |
| GET                   | `/{owner}/{repo}/settings/export`                                                                                  | authMW | manageableRepo + CanManage (service)                                         | [ExportRepoSettings](./settings-file.md)  |
| POST                  | `/{owner}/{repo}/settings/import` (+ `/preview`)                                                                   | authMW | manageableRepo + CanManage (service)                                         | [ImportRepoSettings](./settings-file.md)  |
| GET, POST             | `/api/v1/repos/{owner}/{repo}/push-mirrors`                                                                        | authMW | manageableRepoJSON                                                           | ListPushMirrors, CreatePushMirror         |
| PATCH, DELETE         | `/api/v1/repos/{owner}/{repo}/push-mirrors/{id}`                                                                   | authMW | manageableRepoJSON                                                           | UpdatePushMirror, DeletePushMirror        |
| POST                  | `/api/v1/repos/{owner}/{repo}/push-mirrors/{id}/sync`                                                              | authMW | manageableRepoJSON                                                           | SyncPushMirror                            |

### Repository Endpoints — Service-Layer Auth (Project Board)

`CreateProject` checks `readableRepoJSON`; the other rows resolve the project through `projectIDInRepo` (readable repo
that owns the project, else 404) before the service check.

| Method | Path                                       | Auth   | AuthZ Check                                                                                    | Handler → Service |
| ------ | ------------------------------------------ | ------ | ---------------------------------------------------------------------------------------------- | ----------------- |
| POST   | `.../projects`                             | authMW | CanWrite (service)                                                                             | CreateProject     |
| PATCH  | `.../projects/{id}`                        | authMW | CanWrite (service)                                                                             | UpdateProject     |
| DELETE | `.../projects/{id}`                        | authMW | CanManage (service)                                                                            | DeleteProject     |
| POST   | `.../projects/{id}/columns`                | authMW | CanWrite (service)                                                                             | CreateColumn      |
| DELETE | `.../projects/{id}/columns/{colID}`        | authMW | CanWrite (service)                                                                             | DeleteColumn      |
| GET    | `.../projects/{id}/card-targets`           | authMW | CanWrite (service)                                                                             | SearchCardTargets |
| POST   | `.../projects/{id}/cards`                  | authMW | CanWrite (service)                                                                             | CreateCard        |
| PATCH  | `.../projects/{id}/cards/{cardID}`         | authMW | CanWrite (service)                                                                             | MoveCard          |
| PATCH  | `.../projects/{id}/cards/{cardID}/details` | authMW | CanWrite (service)                                                                             | UpdateCardDetails |
| PATCH  | `.../projects/{id}/cards/{cardID}/fields`  | authMW | CanWrite (service)                                                                             | UpdateCardFields  |
| POST   | `.../projects/{id}/cards/{cardID}/convert` | authMW | CanWrite, then `allow_issues` (service; 404 `not found` when issues are off, as `CreateIssue`) | ConvertCard       |
| DELETE | `.../projects/{id}/cards/{cardID}`         | authMW | CanWrite (service)                                                                             | DeleteCard        |

### Git Transport

A [Workflow token](#workflow-token) is accepted here too, with the grant standing in for a role.

| Method | Path                               | Auth            | AuthZ Check                                     | Handler        |
| ------ | ---------------------------------- | --------------- | ----------------------------------------------- | -------------- |
| GET    | `/{owner}/{repo}/info/refs`        | optAuthMW       | gitReadableRepo (+ CanWrite for receive-pack)   | GitInfoRefs    |
| POST   | `/{owner}/{repo}/git-upload-pack`  | optAuthMW       | gitReadableRepo                                 | GitUploadPack  |
| POST   | `/{owner}/{repo}/git-receive-pack` | optAuthMW       | gitReadableRepo + CanWrite                      | GitReceivePack |
| SSH    | port 2222                          | Public key auth | CanRead (missing-repo error), CanWrite for push | SSH server     |

### Container Registry (`/v2`)

The whole registry, including its linking rules and operations, is in [package-registry](./package-registry.md); this
section holds the routes and the auth and status-code decisions.

| Method | Path                   | Auth                                           | AuthZ Check                                   | Handler       |
| ------ | ---------------------- | ---------------------------------------------- | --------------------------------------------- | ------------- |
| GET    | `/v2/token`            | Basic `czp_` PAT (or none, for anonymous pull) | Access list = request ∩ CanRead/CanWrite      | RegistryToken |
| \*     | `/v2/`, `/v2/{name}/…` | `Authorization: Bearer <registry token>`       | Token's access list names the name and action | Registry      |

The registry does not use `authMW`, sessions or CSRF. `docker login` sends a `czp_` personal access token (never an
account password) as the Basic password to `GET /v2/token`, which answers with a five-minute JWT (`token` and
`access_token`, `expires_in`, `issued_at`). The JWT is signed with a key derived from `auth.jwt_secret` and a purpose
label, carries `aud` (the host of `server.base_url`) and `typ: registry`, and is refused as a session cookie or a Bearer
on every other route. It may outlive a revoked PAT by its five minutes. `registry.enabled: false` makes the whole tree
`404`, and every response carries `Docker-Distribution-API-Version: registry/2.0`.

| Where       | Case                                                                                       | Answer                                                                          |
| ----------- | ------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------- |
| `/v2/token` | A wrong or missing PAT for a non-public scope, or an account password                      | `401` with `WWW-Authenticate: Basic realm="registry"`                           |
| `/v2/token` | A valid PAT without `packages:read` or `packages:write`, a key-bound PAT, a suspended user | `403` `DENIED` naming the reason                                                |
| `/v2/token` | Valid credentials with no access to a requested name                                       | `200` with that name missing from the access list                               |
| `/v2/token` | No credentials                                                                             | `200` with `pull` on public Repositories' images only; any other scope is `401` |
| `/v2/*`     | No token, an expired or tampered one                                                       | `401` with `Bearer realm,service[,scope],error="invalid_token"`                 |
| `/v2/*`     | A token whose access list lacks the action the request needs                               | `401` with `scope` and `error="insufficient_scope"`                             |
| `/v2/*`     | An invalid name; `/v2/_catalog`                                                            | `400` `NAME_INVALID`; `404`                                                     |

The access list is the request intersected with `CanRead` (`pull`) and `CanWrite` (`push`, `delete`) on the Repository
the image is linked to, capped by the PAT: `packages:read` allows `pull`, `packages:write` all three. A name with no
linked image grants `pull`, `push` and `delete` (a writer may drop a blob it uploaded before a manifest linked the name,
and with no package it deletes nothing) to a caller with `CanWrite` on any Repository of the path owner, or who holds a
pending package there. Because a reader's `push` is dropped from the list, a request for it is `401`, which docker shows
as "unauthorized". The path's first segment is the owner (a user, then an organization, ignoring case); the rest is the
image name, parsed from the right so it may contain segments called `blobs`, `manifests`, `tags` or `referrers`.

#### Manifests, tags and linking

A manifest push (`PUT /v2/{name}/manifests/{ref}`) stores the exact bytes (up to 4 MiB; OCI and Docker v2, image and
index) and answers `201` with `Location` and `Docker-Content-Digest`. Every blob and child it names must be linked to
the package, or it is `MANIFEST_BLOB_UNKNOWN`. The first manifest push to a pending package links it to a Repository,
and a push to a linked package needs `CanWrite` on that Repository:

1. A Repository of the path owner named like the image's first path segment wins, whatever the label says, and needs
   `CanWrite`; without it the push is `403` `DENIED`. A pusher who can't read it gets the refusal of step 3, and the
   label is not consulted, so a private Repository's name neither leaks nor can be claimed.
2. Otherwise the config's `org.opencontainers.image.source` label names a Repository of the path owner (`owner/repo`, or
   a URL on `server.base_url`; a `.git` suffix, a trailing `/`, a path below the Repository and the host's case are
   ignored, another host's URL is not read) on which the caller has `CanManage`. A config over 1 MiB is not read.
3. Otherwise `403` `DENIED` with a message naming both routes, which docker prints as `error from registry: …`.

`DELETE …/manifests/{tag}` removes only the tag; `DELETE …/manifests/{digest}` removes the manifest and its tags and is
`409` `DENIED` while an index names it. `DELETE …/blobs/{digest}` removes the package's link and is `409` `DENIED` while
a manifest names the blob; the object stays for the sweep. All three need `CanWrite` and the token's `delete` action.
`GET`/`HEAD …/manifests/{ref}` return the stored `Content-Type` and `404` `MANIFEST_UNKNOWN` when an `Accept` header
excludes it. `GET …/tags/list` lists every tag in byte order, with `n`, `last` and a `Link: …; rel="next"` header; a
package the caller cannot read is `NAME_UNKNOWN`.

`/v2` is not in `RequireSetup`'s allow-list: before setup it redirects to `/setup`, as git transport does. Rate limits:
`/v2/*` is the `registry` resource, per registry-token user (per IP when anonymous, and for a token that does not
verify); `/v2/token` is `core`, per PAT user.

### Notification Endpoints (Own Data Only)

| Method    | Path                                 | Auth      | AuthZ                                        | Handler                      |
| --------- | ------------------------------------ | --------- | -------------------------------------------- | ---------------------------- |
| POST      | `/api/v1/notifications/read-all`     | authMW    | Own user                                     | MarkAllNotificationsRead     |
| PATCH     | `/api/v1/notifications/{id}`         | authMW    | Own user                                     | MarkNotificationRead         |
| GET       | `/api/v1/notifications/unread-count` | authMW    | Own user                                     | GetUnreadCount               |
| GET, POST | `/notifications/unsubscribe/{token}` | optAuthMW | Signed unsubscribe token (no session needed) | PageUnsubscribe, Unsubscribe |

---

## Security Measures

| Measure            | Implementation                                                                                                                                                                                                                                       |
| ------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| CORS               | Origin restricted to `config.Server.BaseURL`; `localhost:3000` added when the base URL host is `localhost` or `127.0.0.1`                                                                                                                            |
| CSRF               | Double-submit cookie; the layout puts the token in `hx-headers:inherited`, and every POST form renders it as a field                                                                                                                                 |
| Body size limit    | 26 MB on any form body, before CSRF parses it; 1 MB on all `/api/v1/*` routes                                                                                                                                                                        |
| JWT secret warning | Log warning at startup if default secret is still set                                                                                                                                                                                                |
| Cookie security    | `Secure` flag configurable via `config.Auth.CookieSecure`; `HttpOnly` always set                                                                                                                                                                     |
| Input validation   | All URL path params validated via `strconv`; repo/user names validated via regex                                                                                                                                                                     |
| Web commit paths   | No `.git` component (any case, NTFS or HFS+ alias); at most 4096 bytes                                                                                                                                                                               |
| SSRF protection    | Webhooks and imports dial only vetted public addresses, an import's API, images and files included; webhooks follow no redirects                                                                                                                     |
| Branch protection  | A push that violates a rule is refused per ref, before the ref is written; `require_pull_request` also refuses browser commits and branch deletes, admins included unless the rule sets `allow_admin_bypass` (audited as `branch_protection.bypass`) |
| Repository rules   | [Tag rules and push rules](./repo-rules.md) are checked before a ref moves, on push, web commits, the API and merges; a failed check refuses                                                                                                         |
| Password storage   | bcrypt hashed                                                                                                                                                                                                                                        |
| TOTP               | HMAC-SHA1 with bcrypt-hashed backup codes                                                                                                                                                                                                            |
| Passkeys           | Public keys only; user verification required, challenges single use for 5 min, bound to purpose and to user or browser                                                                                                                               |
| PAT                | `crypto/rand` generated, SHA-256-hashed for storage, limited to its scopes                                                                                                                                                                           |
| Email verification | 32 `crypto/rand` bytes, SHA-256 at rest, single use, 24 h, one link a minute                                                                                                                                                                         |
| Password reset     | 32 `crypto/rand` bytes, SHA-256 at rest, single use, 1 h, one email per 5 min                                                                                                                                                                        |
| SQL injection      | All queries use parameterized placeholders (`$1`, `$2`, ...)                                                                                                                                                                                         |
