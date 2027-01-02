# Access Control — Authentication, Authorization, Roles & Permissions

Git LFS routes follow the same Repository roles and token scopes as Git transport. See
[git-lfs](./git-lfs.md#authentication-and-access).

## Authentication Methods

| Method                | Mechanism                                                                                                              | Where                                    |
| --------------------- | ---------------------------------------------------------------------------------------------------------------------- | ---------------------------------------- |
| Form login            | Email + password → JWT cookie (`cz_token`)                                                                             | `POST /login`                            |
| API login             | Email + password → JWT in cookie + JSON body; `401 totp_required` if TOTP is on                                        | `POST /api/v1/auth/login`                |
| Google OAuth          | OAuth 2.0 code flow → JWT cookie                                                                                       | `GET /auth/google` → callback            |
| LDAP                  | Bind as the DN made from the template → JWT cookie                                                                     | `POST /auth/ldap`                        |
| SAML SSO              | SP-initiated (IdP-initiated when allowed), ACS callback → JWT cookie                                                   | `GET /auth/saml` → callback              |
| Passkey               | WebAuthn signature checked against a stored public key → JWT cookie; no TOTP step                                      | `POST /auth/passkey`                     |
| Personal Access Token | `Authorization: Bearer <token>` header; HTTP Basic password for git                                                    | Scoped API endpoints (below)             |
| OAuth App Token       | `Authorization: Bearer <token>` header                                                                                 | Scoped API endpoints (below)             |
| SSH Public Key        | Key fingerprint lookup in `ssh_keys`/`deploy_keys`                                                                     | Git SSH transport                        |
| Device login          | `cz auth login`: code typed at `/login/device`, approved with the confirmation factors, token minted at the first poll | `/login/device`, `/api/v1/auth/device/*` |
| TOTP 2FA              | 6-digit code, or a passkey, after any web sign-in but one by passkey                                                   | `POST /auth/2fa/verify`                  |

Emails match case-insensitively everywhere, and the `users_email_lower_key` index enforces it. This covers login,
invites and Google OAuth linking to an existing account by email. It also covers the existing-account check that makes
LDAP and SAML refuse to auto-link.

A superadmin sets LDAP and SAML up at `/admin/sso` ([settings and the on/off switch](./sso.md#settings)).
[sso](./sso.md#group-mapping) also describes:

- LDAP group mapping, periodic role sync and the test-connection check
- [SCIM](./sso.md#scim), which lets the identity provider create and suspend accounts
- [mapping the identity provider's groups to teams](./sso.md#mapping-groups-to-organizations-and-teams)

Usernames and organization names follow one rule and share one case-insensitive namespace. See [Usernames](#usernames).

Repository names (`service.ValidateName`) use letters, digits, `.`, `-` and `_` and start with a letter or digit. New
repositories can't end in `.wiki`. For repositories named that way before the reservation, see
[api-reference](./api-reference.md).

### Return path after sign-in

The server redirects a signed-out HTML request to `/login?next=<request URI>`. Every sign-in route redirects to `next`
on success, once `safeNextPath` accepts it. `next` must be a rooted same-site path. It may not start with `//`, hold a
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
`signIn` (`auth_page_handler.go`). For a user with TOTP on, `signIn` sets a five-minute `cz_totp_pending` cookie and
redirects to `/auth/2fa` instead of issuing `cz_token`. `VerifyTOTP` starts the session once a code or backup code is
correct.

Both tokens are JWTs signed with `auth.jwt_secret`. Their `typ` claim tells them apart: `session` for `cz_token`,
`2fa_pending` for `cz_totp_pending`. The auth middleware refuses any `typ` but `session`. A session minted before the
claim existed has none and still counts. `TOTPService.ParsePendingToken` accepts only `2fa_pending`. Every web session
starts in `startSession`, which records the `login` audit event.

With TOTP on, `/auth/2fa` also takes a [passkey](#passkeys) instead of the code. Having a passkey doesn't turn the
prompt on.

`VerifyTOTP` checks the code with `ReauthService.CheckSecondFactor`, which draws on the per-user failure limit of
[confirmations](#confirming-sensitive-actions). After five wrong codes or backup codes in 15 minutes, the page refuses
even the right code for the rest of the window. Someone with a stolen password therefore can't guess codes until one
works.

Each code is accepted once per account, across sign-in, confirmations and password reset. `users.totp_last_step`
(migration 221) holds the 30-second step of the last accepted code, and only a later step is accepted. Someone who has
just signed in with a code therefore confirms a sensitive action with the next one.

- **A wrong password** doesn't use up the code. A request that fails after its factors were accepted does.
- **An accepted code entered again** is refused without counting toward the limit. Sign-in and confirmations then say
  that each code works once. They say so whether or not the password was right too, so the message says nothing about
  the password.
- **A password reset** shows one text for a wrong and a used code, because someone with only the link has neither the
  password nor a session.

Turning TOTP on needs the password as well as a code from the new authenticator. With the code alone, someone with a
stolen session could enroll their own authenticator, and lock the owner out at their next sign-in. Turning TOTP off
needs the password and a current code. A passkey can replace the password. When turning TOTP off, it also replaces the
code. Both changes mail the account a notice.

**Lost authenticator.** A superadmin turns 2FA off for another account with `reset-2fa` under
[Managing accounts](#managing-accounts). A sole superadmin, who can't use that on their own account, recovers from the
server instead:

1. `cz-admin reset-2fa <username>` turns 2FA off ([CLI reference](./configuration.md#cz-admin-reset-2fa)). It writes
   `admin.user.2fa_reset` with no actor ID and the actor name `cz-admin`, and mails the security notice. Passkeys stay.
   The command says so and names [`cz-admin remove-passkeys`](./configuration.md#cz-admin-remove-passkeys).
2. If the password is lost too, `cz-admin password-reset-link <username>` prints a link (see
   [Resetting a forgotten password](#resetting-a-forgotten-password)). Neither command bumps `session_version`, so the
   link survives the reset in either order.
3. Sign in and turn 2FA back on from Settings. If someone else might have the old device, use **Sign out other
   sessions** (see [Ending sessions](#ending-sessions)).

Google and SAML users get the prompt too, even when the IdP enforces its own MFA. Cloudzilla can't tell whether it did:
it neither requests nor checks a SAML `AuthnContext`, and Google's userinfo doesn't say. TOTP is opt-in, so the server
asks only users who enrolled. A user whose IdP already handles MFA can leave it off. Gitea and GitLab make the same
default, with a per-provider bypass that Cloudzilla doesn't have yet.

`POST /api/v1/auth/login` has no second step. After the password and `AllowLogin` checks, it refuses a user with TOTP on
with `401 {"error":"totp_required"}`: no `cz_token`, no token in the body, and no `login` event. API clients of such
users authenticate with a personal access token instead. The endpoint accepts no TOTP code on purpose. A code field
would add a second place to guess codes, and would give nothing a PAT doesn't. The endpoint doesn't accept a passkey
either.

### Passkeys

A passkey is a WebAuthn credential on a user's phone, computer or security key. `PasskeyService` runs the ceremonies
with `go-webauthn`, and `passkeys.js` calls the browser. A user keeps up to 20 (`model.MaxPasskeysPerUser`), and adds,
renames and removes them under Settings → Security → Passkeys. Adding and removing one needs a
[confirmation](#confirming-sensitive-actions), mails the account a notice and writes `user.passkey.add` or
`user.passkey.remove`. Renaming does none of that.

**What one is good for.** Every ceremony requires user verification (a PIN, fingerprint or face) and a passkey the
device can find by itself. One passkey is therefore two factors: having the device and unlocking it.

| Use                    | What it replaces                                                      | Where it isn't accepted                                                           |
| ---------------------- | --------------------------------------------------------------------- | --------------------------------------------------------------------------------- |
| Signing in             | The email, the password and the TOTP code                             | LDAP and SAML accounts, which would skip the directory's own check and role sync  |
| The `/auth/2fa` prompt | The TOTP or backup code                                               | —                                                                                 |
| A password reset link  | The TOTP or backup code                                               | Accounts without 2FA, whose link needs no code                                    |
| Confirming a change    | The password and the code, or whatever else the account confirms with | Changing the password, connecting or disconnecting Google (`ConfirmWithPassword`) |

A passkey sign-in still goes through suspension and `allow_login`, and writes `login` with `method: passkey`. At the 2FA
prompt the entry has `second_factor: passkey`. The refusals that depend on the account come only after the signature is
verified, so they tell a stranger nothing.

A Google account can sign in with its passkey after Google has disabled it. Its tokens and SSH keys keep working too.
When someone leaves, [suspend](#suspended-accounts) the account.

No account depends on a passkey ([ADR 0018](./adr/0018-no-account-depends-on-a-passkey.md)): adding one turns nothing
on, and every other way to sign in keeps working. Changing or resetting the password keeps passkeys, as it keeps tokens
and SSH keys, and the notice says so.

**The address.** A passkey belongs to one hostname, taken from
[`server.base_url`](./configuration.md#passkeys-and-the-base-url) and stored with it (`passkeys.rp_id`, migration 211).
Passkeys need an https address with a full hostname, or `localhost`. With any other address they are off:

- The server logs one warning at startup, and `/admin/settings` shows it.
- The login button is gone.
- Settings lists the passkeys a user has but adds none.

After a change of hostname, older passkeys stay listed as unusable and count as no factor anywhere. They work again if
the old address comes back. `/admin/settings` counts them. On a page opened at another address than `server.base_url`,
the browser would refuse a passkey, so a link to the right address replaces the button.

**Challenges.** `passkey_challenges` holds each one by its SHA-256 for 5 minutes. An answer uses it up, so it counts
once, and only for the purpose and user it was made for.

- **Sign-in:** the challenge has no user, so it is tied to the browser. The options response sets a `cz_passkey` nonce
  cookie (HttpOnly, SameSite=Strict) that must come back with the answer. This stops someone from posting their own
  answer in a visitor's browser.
- **Registration:** the challenge carries the confirmation, because only a confirmed request gets one. The transaction
  that stores the passkey uses it up, under a lock on the user. Removing passkeys takes the same lock, so when an admin
  removes them all, a passkey being added at that moment isn't left behind.

**Copied passkeys.** A device that counts its signatures must send a higher number each time. If the number doesn't
rise, the passkey may have been copied. The server then refuses the attempt and writes `user.passkey.clone_suspected` to
the audit log. Synced passkeys always send 0, which the server accepts.

**Limits.** Nobody can guess a signature, so a refused passkey doesn't count among the five wrong attempts. A passkey
still works while those are used up. The routes that need no session (`/auth/passkey` and `/api/v1/auth/passkey/*`)
share 60 requests per 15 minutes per client IP, two for each sign-in.

**A lost device.** The user signs in another way and removes the passkey. A superadmin removes all of an account's
passkeys with `remove-passkeys` under [Managing accounts](#managing-accounts), and an operator with
[`cz-admin remove-passkeys`](./configuration.md#cz-admin-remove-passkeys). Resetting 2FA doesn't change passkeys, and
removing passkeys doesn't change 2FA or sessions.

### Confirming sensitive actions

A session is a bearer credential. Anything that adds a way in that stays after the session ends therefore needs the
account's own factors as well. That holds whether the way in is for the session's holder or for someone they name.

`ReauthService.Confirm` checks a `password` form field when the account has a password, and a `code` field (the TOTP
code) when 2FA is on. An account with neither confirms with `email_code`, a code emailed to it. A [passkey](#passkeys),
in the `passkey` field, confirms by itself in place of all of these. The confirmation applies to:

- changing the email address on `/settings/profile` (other profile fields save without it);
- changing the password, and turning 2FA on or off (see [Two-factor authentication](#two-factor-authentication) and
  [Changing the password](#changing-the-password)). Changing the password takes no passkey;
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
- requesting the transfer of a repository or an organization. The user who accepts a repository needs nothing more,
  since they gain it rather than give it away;
- making someone an organization owner, by adding them as one or promoting a member. Adding a plain member and demoting
  an owner need nothing, since members get no repository until someone adds them to it. The owner check runs first, so a
  non-owner's request doesn't use up an attempt;
- making a private repository public (making one private needs nothing);
- renaming a repository, an organization or an account, and releasing a held former username;
- deleting a repository, an organization or the account, and [deleting](./deleting.md) an issue, a pull request or a
  discussion;
- downloading an account export (`POST /settings/export/{id}/download`);
- superadmin changes:
  - site settings, invitations and manual email verification
  - the LDAP and SAML configuration, including turning a provider on or off and testing its settings
  - every [account action](#managing-accounts), [creating an account](#creating-an-account) and
    [adding an organization owner](#adding-an-organization-owner)

Editing a webhook's events needs nothing: it can't point the webhook somewhere new.

Archiving a repository, deleting it and changing its visibility in either direction also take `confirm_name`, which must
equal the repository's name. Otherwise the answer is `422`, or the dialog's error slot over HTMX. The server checks the
name after it knows the caller may act, and before it checks the password. A typo therefore doesn't use up one of the
five attempts. A `repo:admin` token skips the password but not the name.

Forms ask for these factors in the **Confirm it's you** dialog, not in fields beside the action. The page renders
`components.ConfirmIdentityDialog` once, when `Confirm.Any()`.

- **Submitting.** The script intercepts a form marked `data-confirm-identity="<button label>"` at submit. The dialog
  asks for what the account has. The form is then submitted again with `password`, `code`, `email_code` or `passkey`
  added, so handlers see the same fields as before.
- **Passkeys.** An account with a usable passkey gets **Use a passkey** first and its other factors below. A form that
  takes no passkey is marked `data-confirm-password`, which hides the button.
- **Refusals.** An htmx refusal (`HX-Retarget` to the form's error slot) moves into the dialog. A native form that is
  refused redirects back with its usual error banner.
- **Forms that confirm only some of the time** set the attribute only then. They use `x-bind:data-confirm-identity`: the
  profile form when the email changed, and the invite form when the role is `owner`.

Three places keep inline fields: the password change, where the current and new password belong together, and the OAuth
consent and device approval pages, where the whole page is the confirmation step. Enrolling 2FA asks for the password in
the dialog. The authenticator's 6-digit code stays inline, because it proves the new device and isn't a confirmation
factor.

**Accounts without a password or 2FA** (created by Google, LDAP or SAML sign-up) confirm with what they sign in with:

- An **LDAP** account types its directory password, checked by binding as the DN it signs in with.
- A **Google** or **SAML** account chooses **Confirm with Google** (or single sign-on).
  `POST /settings/reauth/{provider}` sends it to sign in there again, with `max_age=0` for Google and `ForceAuthn` for
  SAML.
  - **State:** it is single-use, lasts 5 minutes and is bound to the account (`oauth_states` purpose `reauth`, migration
    096). For Google it must also come back to the browser that holds the `oauth_reauth_state` cookie.
  - **Callback:** it checks that the provider signed in this same account (the Google ID, or the SAML user). It never
    signs anyone in. It leaves a one-time code in an HttpOnly `cz_reauth` cookie. The code lasts 10 minutes, and the
    next confirmed action in that browser uses it up.
  - **SAML:** the response arrives as a cross-site POST without the session. The code therefore goes to whichever
    browser the IdP authenticated as the account.
- When the instance can send email, any of these accounts except LDAP can also choose **Email me a code**
  (`POST /settings/confirm-code`). Codes go out at most once a minute and five times an hour, and the email warns the
  owner that someone asked.

Any of these accounts can add a passkey and confirm with that from then on.

Codes, emailed or from a sign-in, are six digits and work once. The server stores them only as a bcrypt hash
(`users.reauth_code_*`), and wrong guesses count against the same failure limit. A stolen session can't read the mailbox
or sign in as the owner at the provider. An account can be left with none of these, because the instance turned off its
sign-in provider and has no email. The server refuses such an account (`reauth_unavailable`) rather than letting it
through. Google linking by email also excludes accounts without a password (see
[Google OAuth Sign-in](#google-oauth-sign-in)).

**Personal access tokens** are held to the scopes they were created with ([scopes](#token-scopes)). Only a token created
with **`repo:admin`** reaches the routes for administering repositories and organizations: collaborators, deploy keys,
webhooks, org owners, transfers and deletion. It skips the confirmation for them (`confirmGrant`). OAuth apps can't be
granted `repo:admin`. The scope admits only those routes, never the account's own settings, so such a token can't add a
password, key or token. Other tokens can't reach these routes at all. A session JWT sent as a bearer token confirms like
a browser.

A `repo:admin` token is **bound to a signing key**, given when it's created. The key is an SSH public key of one of
these kinds:

- Ed25519, ECDSA, or RSA of 2048 bits or more
- a hardware key (`sk-ssh-ed25519`, `sk-ecdsa-sha2-nistp256`) that never leaves its security key

The private key must sign every request with the token. Someone who copies the token string from a log, a CI variable or
a commit therefore can't use it. As in OpenSSH, a hardware key's signature must show it was touched, unless the key was
given with the `no-touch-required` option (for unattended use). Creating a `repo:admin` token takes the password, an
expiry within 90 days, and at least one **target**: a repository you manage (`owner/repo`) or an organization you own
(`org`). Each use mails the owner the request it made. Any token can be bound to a key the same way. A bound token can't
be used for git, which can't sign. For the format, see [signed requests](./api-reference.md#signed-requests).

A token's targets (`access_tokens.targets`, migration 098) limit every request it makes that names a repository or
organization (`middleware.TargetAllows`):

- `/api/v1/repos/{owner}/{repo}/…` must match a repository target or an organization target named `owner`.
- `/api/v1/orgs/{org}/…` must match an organization target.
- The repository routes outside `/api` that tokens can reach (Git over HTTP, Git LFS and generic package downloads) must
  match the same way as `/api/v1/repos`.

Anything else gets `403 {"error":"this token isn't allowed for that repository or organization"}`. An organization
covers its settings and every repository it owns, including ones added later. When the token is made, the server checks
that each target exists and that its creator may administer it. It refuses a repository that doesn't exist and one that
isn't yours alike.

A token with targets creates repositories only in an organization that is itself a target. A repository target such as
`acme/site` doesn't allow creating in `acme`. `POST /api/v1/repos` and `POST /api/v1/repos/from-template` always create
in the caller's account, so `TargetAllows` refuses them. A fork names its destination in the request body, so its
handler refuses any destination that isn't an organization target, the caller's own account included. The same rule
applies to a transfer's `new_owner`, so such a token can't move a repository to a user.

A target is stored as a name with the id of what it named (`access_tokens.target_ids`, migration 146).
`AccessTokenService.Validate` looks the name up on each use. A target whose name now belongs to nothing, or to a
different id, covers nothing. A renamed, transferred or deleted target therefore stops matching. The token doesn't cover
a repository or organization that later takes the name. A deleted repository keeps its path until a live one takes it,
so its token can still restore it. Migration 146 gave existing tokens the holder of each name at upgrade time, unless it
was created after the token. Such a token does cover an older repository that had already been renamed or transferred
onto a targeted path. To be sure of what a token names, create it again.

`authMW` and `optAuthMW` check a bound token's signature (`AccessTokenService.VerifySignedRequest`) before anything else
uses it, and fail closed when the validator can't check one. The signature covers the method, path and query, a Unix
timestamp within 5 minutes of the server's clock, a nonce, and the body's SHA-256. The server keeps each nonce for 10
minutes (`access_token_nonces`, migration 097), so nobody can send a captured request again. An auth middleware that
finds claims already set by an outer one passes the request on rather than checking it twice. Otherwise routes under
`optAuthMW` that add `authMW` would find their nonce already used.

The remaining risk is the machine that holds the private key. Whoever controls it can sign, but only within the token's
targets. Nobody can copy a hardware key off that machine, and its touch requirement stops anyone from using it
unattended. Keep a software key out of the repository and separate from the token. If that machine is compromised,
revoke the token.

A wrong password or code gets `403`, or the form's own error. On settings that is a `profile_error=reauth_failed`
redirect. In a modal dialog it is the error slot (`HX-Retarget`), because a toast would be behind the backdrop.

Five failures within 15 minutes block further attempts for the rest of the window with `429` (`reauth_throttled`). They
are counted per user, across all of these actions and the `/auth/2fa` code page. This stops a stolen session from
guessing the password. The counts live on the user row (`reauth_failures`, `reauth_window_start`, migration 094), so
every instance shares them. One conditional `UPDATE` claims each attempt before the password is checked, so concurrent
guesses can't get past the limit. A success gives its attempt back. The window runs from its first failure and doesn't
slide.

Once the attempts are used up, the identity dialog (`components.ConfirmIdentityDialog`) disables Confirm for the rest of
the window. It says what is locked, why, and until when (`components.ReauthLocked`: "in 12 minutes" beside the date and
time, from `ReauthService.LockedUntil`). A refused dialog request gets that notice in its error slot. A page rendered
during the lockout draws the dialog locked: titled "Too many attempts", with Sign out and Reset password in place of the
fields and Confirm. **Use a passkey** stays and works. The dialog enables itself again at that time.

### Device login

`cz auth login` gets its token through the device-code flow (RFC 8628). The JSON endpoints are in
[the API reference](./api-reference.md#device-login). This section covers the browser part and its safety rules.

**Flow**

1. The CLI asks `POST /api/v1/auth/device/code` for a code and prints it. The URL it shows is `<base URL>/login/device`;
   no response or link carries the code.
2. The user opens `/login/device` and types the code from their own terminal. A signed-out visitor is redirected to
   `/login?next=/login/device` and returns to the empty entry page. A `user_code` query parameter is ignored.
3. `POST /login/device` (session and CSRF; field `user_code`) looks the code up. A match answers `303` to
   `/login/device/confirm` and sets the `cz_device_code` cookie. An unknown, expired or already answered code gets `400`
   with one generic message, so the page doesn't say which. Entry is limited to 50 requests an hour per user (`429`
   beyond). The count is kept in the process, so each instance of a multi-instance deployment counts alone.
4. `GET /login/device/confirm` (session) needs the cookie. Without it, the answer is `303` back to `/login/device`. The
   page shows:
   - the code
   - the device name, labelled unverified
   - the requester IP and how long ago it asked
   - the requested scopes as pre-ticked boxes
   - the confirmation fields for the account's factors
5. `POST /login/device/approve` (session and CSRF) takes `action=approve|deny`, `scope` repeated, and the confirmation
   (`password`, `code`, `email_code` or `passkey`, or the `cz_reauth` cookie). The decision is one conditional `UPDATE`
   on a grant that is still pending and unexpired.
6. The CLI's next poll to `POST /api/v1/auth/device/token` mints the personal access token, once. The database never
   holds the raw token.

The pages are session-only: `/login/device*` is not in the [scope allow-list](#token-scopes), so a PAT or OAuth token
gets `403`. The pages are not in `middleware/setup.go`, since no user can approve before setup completes. Every page
sends `X-Frame-Options: DENY`, `Content-Security-Policy: frame-ancestors 'none'` and `Cache-Control: no-store`. The
device name is untrusted input. The service strips control characters and caps it at 40 characters. Templ escapes it on
the page, and `html.EscapeString` escapes it in the email.

**The `cz_device_code` cookie** holds the user code between the entry and the confirm step, so a Google or SAML sign-in
that interrupts the flow can return to the confirm page. The code is never in a URL or a form field.

- **Attributes:** HttpOnly, `SameSite=Lax`, `Secure` when `auth.cookie_secure` is on, `Path=/login/device`, and a
  lifetime of 15 minutes (the grant's lifetime).
- **Value:** the server signs it. It is `base64url(userID|userCode|expiry)` plus an HMAC-SHA256 over it, keyed from the
  JWT secret with a fixed domain-separation prefix. It is valid for 15 minutes and bound to the signed-in user.
- **A bad cookie:** a missing, forged, expired or foreign cookie behaves exactly like no cookie (cleared, `303` to
  `/login/device`). Nobody can therefore use the confirm and approve routes to test guessed codes, and a second user in
  the same browser can't use the first one's cookie.
- **A grant that is gone:** only a cookie signed for this user gets told that its grant was answered, expired or denied
  elsewhere. The answer is `410` with the entry page and "That request expired or was already answered". The same `410`
  answers a decision that loses a race inside the lookup window.
- **Replay:** every request looks the grant up again and requires it pending and unexpired. The decision itself is
  atomic, so a replayed or stale cookie decides nothing.
- **Clearing:** every outcome clears it: a rejected code, a missing grant, approval, denial, and sign-out.

**Approving and scopes**

- Approving needs the same confirmation as `POST /oauth/authorize`
  ([Confirming sensitive actions](#confirming-sensitive-actions)) and shares its limit. A wrong confirmation gets `403`,
  and five failures in 15 minutes get `429`. Denying needs none.
- The user can remove scopes, never add them. The server drops submitted scopes outside the request, so it ignores a
  forged `repo:admin`. It refuses `repo:admin` at code request too. At least one scope must remain, otherwise the answer
  is `400`. That check runs before the confirmation, so it doesn't spend an attempt.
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

Account settings → Security → **Change password** posts to `POST /settings/password`, with `password`, `code` (with
2FA), `new_password` and `new_password_confirm`. `UserService.ChangePassword` does this:

1. It checks the length (8 characters to 72 bytes) before the confirmation, so a typo doesn't use up an attempt.
2. It confirms with `ConfirmWithPassword`.
3. One `UPDATE` swaps the hash and bumps `session_version`. The `UPDATE` matches the hash that was confirmed, so of two
   simultaneous changes with the same old password, only one succeeds.

Every session ends ([Ending sessions](#ending-sessions)) and the current browser gets a fresh cookie. Someone else who
knew the old password is therefore signed out. The handler writes `user.password.change` to the audit log.
`UserService.ChangePassword` mails the account a notice.

Accounts without a password (created by Google, LDAP or SAML sign-up) can't set one here. Nothing could confirm the
change. If the page allowed it, a stolen session could add a password sign-in.

### Resetting a forgotten password

`PasswordResetService` sets a new password from a single-use link. The routes are under `/auth/`, a reserved owner name,
so they can't hide a user or org.

**Asking for a link.** With SMTP on, `/login` shows **Forgot password?**, which leads to `GET /auth/password/forgot`.
`POST` checks the address with `validEmail` and always renders the same "check your inbox" page. A background job
(`concurrency.Go`) then looks the address up:

- An unknown address or a suspended account gets nothing.
- An account with a password gets a link, whether its address is verified or not.
- An account without a password gets a note naming how it signs in (Google, or single sign-on), never a link.

Neither the response nor its timing shows whether an account exists. The server mails an account at most once per 5
minutes. The store's upsert enforces that, so it holds across instances. The note counts too, and so does a failed
delivery. While a link an admin issued is still usable, the form sends nothing, so it can't cancel that link.

**Without SMTP,** `/login` still shows **Forgot password?**, and both forgot routes say the instance can't send email.
What else they show depends on the recovery contact (`site_settings.recovery_contact`, from `/setup` or the **Account
recovery contact** card on `/admin/settings`):

- **A contact is set:** they show it with an **Email the administrator** or **Open the help page** button.
- **No contact is set:** they name up to five active superadmins as links to their profiles
  (`PasswordResetService.AdminContacts`). They say the instance has published no contact, so the user should ask whoever
  invited them, or reach an administrator outside Cloudzilla.
- **No contact is set and no superadmin can be read:** they point at `cz-admin password-reset-link`.

While email is off and no contact is set, `/admin/settings` and `/admin/users` show a warning linking to the contact
card.

**Links.** `<server.base_url>/auth/password/reset/<token>`, where the token is 32 `crypto/rand` bytes,
base64url-encoded. `password_reset_tokens` (migration 105) keeps one row per account, so only the newest link works. The
row holds:

- the token's SHA-256
- the address it was sent to
- the account's `session_version` at issue
- who issued it (`email`, `admin` or `cli`)
- `expires_at` and `used_at`
- `emailed_at` for the cooldown, which a manual link doesn't change

An emailed link lasts 1 hour. One from `IssueLink` (the CLI or the admin action) lasts 24 hours, skips the cooldown and
replaces any outstanding link.

A link works only while it is unused and unexpired. The account must also not be suspended, still have a password, and
have the same email and the same `session_version`. A password change, **Sign out other sessions**, an email change or
another reset therefore revokes it. Suspending bumps `session_version` too, so a link from before a suspension stays
invalid after unsuspending. `middleware.Logger` logs the route pattern, not the token.

**Resetting.** `GET /auth/password/reset/{token}` only checks the link, because mail scanners fetch links, and shows a
form naming the account. `POST` does this in order:

1. It checks that the confirmation matches and the length is 8 characters to 72 bytes.
2. For a 2FA account, it checks a [passkey](#passkeys), or a TOTP or backup code (`ReauthService.CheckSecondFactor`, so
   wrong codes count against the per-user limit).
3. In one transaction, with the user row locked first, it re-checks the link, marks it used, sets the hash and bumps
   `session_version`. For an emailed link only, it also sets `email_verified_at` if it was unset. Only the mailbox's
   owner could open an emailed link, but a link handed over by an admin proves nothing about the address.

A failed check leaves the link usable, but a valid backup code is used up as soon as it is checked. Both the `GET` and
the `POST` respond with `Referrer-Policy: no-referrer` and `Cache-Control: no-store`. An expired link answers 410 and
any other unusable one 400. Success redirects to `/login?reset=done`, signs nobody in, writes `user.password.reset`
(`issued_by`) to the audit log, and mails the account a notice. Sign-in still asks 2FA accounts for a code. Passkeys,
personal access tokens, SSH keys and OAuth app grants keep working, and the notice says so and links to them.

**Issued by an admin.** A superadmin can issue a link from `/admin/users/{username}` (see
[Managing accounts](#managing-accounts)), with or without SMTP. The server shows the admin the link once and never
emails it, since the action is for users whose mail doesn't reach them. With SMTP on, the account is emailed a notice
that an administrator issued one, without the link. Refusals and the audit entry are under
[Managing accounts](#managing-accounts). A 2FA account still needs its code to use the link.

**From the CLI.** `cz-admin password-reset-link <username>` prints a 24-hour link to pass on by hand
([CLI reference](./configuration.md#cz-admin-password-reset-link)). It refuses accounts without a password and suspended
accounts, and writes `user.password.reset_link` to the audit log with no actor ID and the actor name `cz-admin`.

Both `POST` routes are limited to 10 requests per client IP per 15 minutes, each with its own budget.

### Ending sessions

Session JWTs are stateless, so each carries the user's `session_version` (claim `sv`, migration 093) from when it was
issued. With `middleware.WithSessionStates`, every JWT-authenticated request reads the user's current version and
`is_superadmin`. That is one primary-key lookup (`UserStore.SessionState`). The router passes `WithSessionStates` to
`authMW` and `optAuthMW`.

When the version has changed, or the user no longer exists or is [suspended](#suspended-accounts), `authMW` refuses the
request and `optAuthMW` treats it as signed out. Otherwise the claims' `IsSuperadmin` is replaced with the stored one,
so a promotion or demotion applies on the user's next request without signing them out. Tokens from before the claim
existed read as version 0.

Account settings → Sessions → **Sign out other sessions** (`POST /settings/sessions/revoke`) bumps the version, sets a
fresh cookie for the current browser, and writes `user.sessions.revoke` to the audit log. Changing or resetting the
password bumps it too. Passkeys, personal access tokens, SSH keys and OAuth app grants are not sessions. Each is revoked
in its own section.

### JWT Claims

All authenticated requests carry `middleware.Claims` in context.

Extracted via `middleware.ClaimsFromContext(r.Context())`. `claims.HasScope(s)` is always true for JWT sessions, which
are unscoped and keep the user's full access. Token claims (PATs and OAuth-app tokens) never carry `IsSuperadmin`. A
PAT's claims also set `PAT`, its `TokenName` and its `Targets`.

### Middleware Chain

```
Request → Metrics → RequestID → SecurityHeaders → ClientIP → Recoverer → Logger → IPAllowlist
        → APIAlias → CORS → APIRateLimit → MaxFormBodySize → CSRF → RequireSetup → HighlightBudget
        → RepoAlias → UserAlias → DeletedConversations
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
  still refused with 403 on routes its scopes don't cover. It is never silently downgraded to anonymous.
- **superadminMW**: Requires `claims.IsSuperadmin == true`. Returns 403 otherwise.
- **IPAllowlist**: Refuses addresses outside the [IP allowlist](#ip-allowlist) with a one-line `403`, before rate
  limiting and the setup redirect.
- **MaxFormBodySize**: Caps urlencoded and multipart bodies, the ones net/http's form parsing reads, at 26 MB
  (`handler.MaxNewFileBodyBytes`, sized for the New file upload). It has to be global for two reasons. CSRF parses the
  form before routing and auth. Any `Authorization: Bearer` header also makes CSRF skip that parse, which leaves it to
  handlers that no auth middleware guards, such as `POST /login`. Git transport and JSON bodies pass through whole.
- **CSRF**: Double-submit cookie pattern.
  - **Skips** git transport, Bearer-auth, `/v2/*` (the registry's own token), `/api/runner/*`, `POST /oauth/token`
    (client-secret auth), `POST /api/v1/auth/device/code` and `/token`, `POST /auth/saml/callback` (the signed assertion
    is the credential), and safe methods (GET/HEAD/OPTIONS).
  - **Reading the token:** without an `X-CSRF-Token` header it parses the form for a `csrf_token` field. It answers a
    body over MaxFormBodySize's cap with `413 request body is larger than 26 MB`.
  - **Writing the token:** the middleware puts the token in the request context before the handler runs
    (`middleware.CSRFToken`). The token is the cookie's value, or the one it is setting on a first visit. Every
    `method="post"` form starts with `@components.CSRFField()`, which renders it as a hidden `csrf_token` input, so
    forms post with JavaScript off. `CommentEditor` adds the field when its attributes say `method: post`. The layout's
    `injectCSRF` still fills forms built in the browser and skips any that already have the field.
  - **Checks:** `TestEveryPostFormHasCSRFField` fails on a `.templ` form without the field. No page that renders a form
    is cached `public`.
  - **Without JavaScript:** the avatar menu needs Alpine to open, so the header also renders a `<noscript>` Sign out
    form beside it. A control that works only with scripts carries the `js-only` class, which a `<noscript>` style in
    the layout hides, so its `<noscript>` stand-in takes its place. For example, the issue composer's Close (with a
    reason select) and Reopen post to `/issues/:number/state`.

### Token Scopes

A PAT or OAuth-app token acts as its user, but only on routes its scopes admit. Enforcement is a path allow-list in
`internal/middleware/scope.go`, which both `authMW` and `optAuthMW` apply. A route it doesn't list, including any new
route, is closed to tokens. Scopes only narrow access. The handler's own `CanRead`/`CanWrite`/`CanManage` checks against
the user still apply.

Open routes:

- `/api/v1/repos` (list, create), `POST /api/v1/repos/from-template`, `/api/v1/repos/{owner}/{repo}` (read only —
  `PATCH` changes settings).
- Content sub-resources of `/api/v1/repos/{owner}/{repo}`: `issues`, `pulls`, `labels`, `milestones`, `releases`,
  `statuses`, `commits`, `contents`, `compare`, `branches` (not `branches/protections`), `invite-lists`, `tags`,
  `comments`, `stargazers`, `star`, `watch`, `fork`, `projects`, `wiki`, `discussions`, `actions`, `stacks`, and
  `packages` for the packages scopes only. A few of these `GET`s return HTML fragments (e.g. the watch button, issue
  title/body sections) carrying the same data as the JSON.
- `GET /api/v1/orgs/{org}`, `GET /api/v1/orgs/{org}/members`, `GET /api/v1/orgs/{org}/teams/**`,
  `POST /api/v1/orgs/{org}/repos`.
- `GET /api/v1/admin/audit-log`, for `audit:read` only.
- `GET /api/v1/user`, exactly this path. It returns `{id, username}` of the token's owner, for any scope including
  `packages:*`, so `cz auth login` can verify a registry token. Every `/api/v1/user/*` route stays closed.
- `GET /api/v1/users/{username}` and `GET /api/v1/users/{username}/repos`.
- Git smart-HTTP: `info/refs`, `git-upload-pack`, `git-receive-pack`; Git LFS `info/lfs/objects/batch` and
  `lfs/objects/{oid}`.
- `GET` and `HEAD /{owner}/{repo}/releases/download/{tag}/{name}`, a release's file. The other release pages stay
  closed.

| Scope            | Admits on the open routes                                                                                                                                                                                                                                                         |
| ---------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `repo:read`      | `GET`/`HEAD`, including CI runs, logs and artifacts under `.../actions/**`, and release files; git clone/fetch                                                                                                                                                                    |
| `repo:write`     | Everything, including creating repos, merging, applying suggestions, git push, and cancelling, re-running and dispatching CI runs under `.../actions/**`                                                                                                                          |
| `issues:write`   | Reads, plus writes under `.../issues/**`                                                                                                                                                                                                                                          |
| `pulls:write`    | Reads, plus writes under `.../pulls/**` and `.../stacks` — except merging, adding to or removing from a merge queue, enabling auto-merge, allowing edits by maintainers, applying suggestions, updating or restacking the branch, resolving its conflicts, `revert`, and `reveal` |
| `packages:read`  | Personal access tokens and device logins only: `GET`/`HEAD` under `/api/v1/repos/{owner}/{repo}/packages`, and the generic download `/{owner}/{repo}/packages/generic/{name}/{version}/{filename}`. Nothing else                                                                  |
| `packages:write` | Personal access tokens and device logins only: `packages:read`, plus writes under `/api/v1/repos/{owner}/{repo}/packages`. Nothing else                                                                                                                                           |
| `repo:admin`     | Personal access tokens only: `collaborators`, `keys`, `hooks`, `mirror`, `transfer` and `delete` under a repository, and `hooks`, `teams` writes, member changes, `transfer` and `delete` under `/api/v1/orgs/{org}`. Nothing else                                                |
| `audit:read`     | A superadmin's personal access tokens only: `GET /api/v1/admin/audit-log` ([audit log API](#audit-log-api)). Nothing else                                                                                                                                                         |

No scope admits a repository's `push-mirrors` endpoints, `repo:admin` included. Push mirrors can be managed from a
signed-in browser session only ([repo-mirrors](./repo-mirrors.md#push-mirrors)).

The packages scopes are separate:

- A `repo:*` scope never admits a `packages` route.
- `packages:write` admits reads as `repo:write` does, because `docker push` asks for `pull,push` together.
- Neither package scope admits anything outside `packages`.

They are not in `model.Scopes`, which is also the OAuth consent list, so an OAuth app that requests one gets
`invalid_scope`. `model.PackageScopes` holds them, and `IsDeviceScope` and `IsTokenScope` accept them. Only
`IsTokenScope` accepts `audit:read`, so neither an OAuth app nor a device login can hold it.

The same allow-list applies to personal access tokens created with scopes, on `authMW` and `optAuthMW`. Neither sees
git's Basic-auth path, so that path checks the scopes itself (`middleware.ScopeAllows` in `resolveGitUser`). Fetching
needs a read scope, and pushing needs `repo:write`.

Merging and enabling auto-merge are requests to `PATCH .../pulls/{number}`, so `UpdatePull` checks
`claims.HasScope(repo:write)` itself. Turning on `allow_maintainer_edits` needs `repo:write` too, because it gives
others write access to the fork. Turning it off doesn't. The allow-list refuses applying one suggestion or a batch, and
updating a pull request's branch, by path. `UpdateComment`/`DeleteComment` require the comment to belong to the issue or
pull request in the URL, so neither `issues:write` nor `pulls:write` reaches the other's comments.

Everything else is closed whatever the scopes, notably:

- HTML pages and `/fragments/*`. This keeps a user's email, shown on their own profile, away from apps.
- `/settings/*` form posts (including connecting or disconnecting Google and `/settings/email/resend-verification`),
  `/verify-email` and `/auth/google/callback`.
- `/api/v1/user/*` (SSH keys, PATs, TOTP, saved replies, accepting repository transfers), `/api/v1/oauth/*`,
  `/api/v1/admin/*` except the audit log, `/api/v1/notifications/*`, `/api/v1/gists` and `/api/v1/markdown/preview`.
- The repository administration `repo:admin` doesn't cover: `topics`, `archive`, `unarchive`, `restore`, `template`,
  branch protections, tag protections, push rules and settings.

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
  consult. Read and write apply to the Job's own repository only, and `CanWrite` only on a route its permissions admit
  for writing. `CanManage` and `IsOwner` never consult the grant, so branch protection applies without the admin bypass.
- **Routes** are a closed table of their own in `internal/middleware/workflow_token.go`: a route nobody listed answers
  `403`. `TestWorkflowToken_EveryAPIRouteIsListedOrRefused` walks the router and fails on a mismatch. HTML pages, `/v2`,
  `/api/runner/*`, settings, hooks, keys, collaborators, branch protections, tag protections, push rules, discussions,
  wiki and projects are closed.
- **Other repositories**: reads of listed routes work where anyone may read, a private one is `404`, and every write is
  `403`.
- **Fork pull requests**: every permission is capped at `read`, and each request checks that the pull request's author
  can still read the repository.
- **Refused in handlers and services**:
  - approving or requesting changes (a comment review is allowed)
  - turning on auto-merge
  - adding a pull request to a merge queue
  - reverting a pull request or a commit, and cherry-picking
  - any push, merge, suggestion or conflict resolution that changes `.cloudzilla/workflows/`, `.cloudzilla/actions/`, or
    an `action.yml` or `action.yaml` in any directory. An existing branch or tag is compared with its old tip, and a new
    one with the Job's own commit.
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

PATs get the same open routes and scopes as OAuth-app tokens. Being first-party doesn't give them more. Account settings
stay session-only, so a PAT can't mint PATs, add SSH keys or signing keys, or turn off TOTP. So does instance
administration, except the audit log for `audit:read`. Of the tokens, only one with `repo:admin` opens repository and
organization administration, on the routes in the table above. Adding a signing key also needs the password step-up (see
[signed-commits](./signed-commits.md#signing-keys)).

- `POST /api/v1/user/tokens` needs at least one scope, all of them known; otherwise `400`.
- git sends a PAT as the HTTP Basic password, which `authMW` and `optAuthMW` never see. `resolveGitUser`
  (`internal/handler/git_http.go`) therefore checks it against the same policy. A refusal is a plain-text `403` naming
  the missing scope, not `401`, because on a `401` git's credential helper erases the stored token.
- Migration `090` gave every token without a known scope all four scopes. Tokens created without scopes therefore kept
  git and content-API access but lost the routes above. Tokens that named scopes are limited to them.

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
belong to. Both sources fill the Reader, Writer and Admin rows above. A team `admin` has less than the owner rows: it
can't grant or revoke `admin`, transfer, archive or delete. Teams exist only in orgs, and an org owner alone grants them
(see [Organizations](./organizations.md#repository-grants)).

**Write** also opens a repository's Security tab (secret scan alerts, the rules in effect, close, reopen, allow).
Changing the repository's rules needs manage, and changing the instance's rules needs a superadmin. Both need a browser
session, never a token. Readers and anonymous visitors get the missing-repository `404`. See
[secret-scanning](./secret-scanning.md#who-sees-what).

**Private branches** ([private-branches](./private-branches.md)): readers and writers see one only when they are
invited. Everyone with manage sees them all. Writers create them, and a list's creator manages it while they can write.

**Contributing without write access** ([contributions](./contributions.md)): each repository sets who among its readers
can open pull requests and issues, start discussions, and comment. A **ban** caps the account's effective role at
`reader` there and refuses those four as well.

**Edits by maintainers** ([pr-merge](./pr-merge.md#edits-by-maintainers)): somebody who can manage a fork can let the
writers of a pull request's base commit to its head branch. It gives them no role on the fork.

**CI** ([ci](./ci.md)): reading Runs, logs and artifacts needs read. A private repository answers a non-reader with the
missing-repository `404`. Dispatching, cancelling, re-running and approving a fork Run need write.

Everyone, a Workflow token included, dispatches a branch or a tag only. A commit or `refs/pull/<n>/head` may hold a
fork's code, and a dispatched Run would give that code the repository's secrets without an approval.

**Actions and called Workflows** ([ci](./ci.md#where-they-come-from)): only private repositories of the same owner can
use those of a private repository. Someone with manage access must first turn on **Share actions and workflows** (audit
log). Whoever can read a calling repository then sees the scripts in its logs. When the viewer can't read a source, a
Run page names it as the Workflow file does, without a link.

**Deployments** ([environments](./ci.md#environments)): to approve or reject one, a user must be a reviewer of the
environment with read access, whatever their role. An administrator who isn't a reviewer may deploy without review only
where the environment allows it. `POST /{owner}/{repo}/actions/runs/{number}/review` takes a session only. Personal
access tokens, OAuth tokens and the Workflow token get `403`, and `cz run view` and `watch` link to the page instead.

**Manage** includes:

- adding, changing and removing `reader` and `writer` collaborators
- branch protection, and [tag protection and push rules](./repo-rules.md)
- deploy keys, topics, wiki deletion and webhook CRUD
- repo settings page access
- [contribution levels, approved contributors and bans](./contributions.md)
- CI secrets, environments, repository runners and the CI/CD toggle

**Grant / revoke `admin`** (owner-only, `IsOwner`): giving someone the `admin` role, changing an admin's role, and
removing an admin. An admin collaborator who tries gets `403`. Otherwise they could make a second account of theirs
admin, and it would keep managing the repo after their own removal or demotion. A collaborator's role must be `reader`,
`writer` or `admin`, else `400`. The `permissions.role` column's CHECK admits the same three.
`RepoService.AddCollaborator` and `RemoveCollaborator` enforce both.

**Transfer/Delete** (owner-only) includes: repo transfer, archive, unarchive, template toggle, soft-delete/restore. A
transfer's `new_owner` names a user or an org, resolved user first like `/{owner}`. Moving a repo into an org also
requires owning that org, or admin mode. Archive, unarchive, delete and restore write `repo.archive`, `repo.unarchive`,
`repo.delete` and `repo.restore`, with the owner's name in the metadata.

A transfer into an org the requester owns, or into the requester's own account, happens at once. A transfer to any other
user only offers the repo (`repo_transfers`, migration 099). It moves when that user accepts on `/repos/transfers` or
`POST /api/v1/user/transfers/{id}/accept`. Without that consent, nobody can put a repo, its README or its collaborators
into someone else's namespace. Nor can they claim a name there, such as the `<user>/<user>` profile README.

- **Lifetime.** The offer lasts 7 days. It lapses once the requester no longer owns the repo (`RepoService.stillOffers`,
  checked on every read).
- **From admin mode.** An offer made in [admin mode](#admin-mode) records that (`repo_transfers.by_admin`, migration
  212), since the requester never owned the repo. It lapses once they are no longer an active superadmin.
- **Suspended accounts** can't be offered a repo. Only a superadmin is told that this is why.
- **Accepting.** Before accepting, the recipient sees the collaborators who keep their roles. They accept the
  `owner/name` they were shown, and the server refuses a repo renamed or moved in between (`ErrTransferChanged`).
- **One transaction.** Accepting deletes the offer and updates the repo row in one transaction
  (`RepoTransferStore.Accept`), so a transfer cancelled or declined meanwhile moves nothing. The old `owner/name`
  becomes an alias in the same transaction (see [repo-rename](./repo-rename.md)). Any other owner change
  (`RepoStore.UpdateOwner`) ends the offer too.

Renaming needs `CanManage`, not `IsOwner`.

### Organization Repo Ownership

For org repos, `org_id` points to the org and `owner_id` is `NULL`. `created_by` names whoever created the repo but
grants nothing. A creator who leaves the org, or is demoted to member, keeps only their explicit repo role, if any.
`org_members` and those roles determine access:

| Org Role | Create repos | Manage repos | Transfer repos | Delete repos | Appoint admins |
| -------- | :----------: | :----------: | :------------: | :----------: | :------------: |
| `owner`  |     Yes      |     Yes      |      Yes       |     Yes      |      Yes       |
| `member` |      No      |      No      |       No       |      No      |       No       |

Org owners can also appoint `admin` collaborators, who manage settings and `reader`/`writer` collaborators but can't
appoint, demote or remove admins.

---

## Authorization Checks in Code

Four methods on `RepoService` enforce repository permissions:

- `CanRead`: public repos always pass; a private one needs any effective role
- `CanWrite`: the owner, an org owner, or an effective `writer` or `admin`
- `CanManage`: the owner, an org owner, or an effective `admin`
- `IsOwner`: a personal repo's owner, or an owner of an org repo's org (transfer, delete, archive, the admin role)

`IsOwner` looks only at `org_members` for an org repo and only at `owner_id` for a personal one, and the other three
build on it. For a role they ask `RepoStore.EffectiveRole`. It takes the highest of the `permissions` row and the user's
`team_repos` grants, and at most `reader` for a [banned](./contributions.md#bans) account.

Some store queries filter many repos by what the viewer can read. They use `readableBy` and `ownedBy`
(`internal/store/repo_store.go`), the SQL forms of `CanRead` and `IsOwner`. `readableBy` has an `EXISTS` over
`team_repos` and `team_members` (`teamGrants`). These queries are:

- account issue and PR lists and counts
- the activity feed
- the attention inbox
- repo, issue, PR and code search
- the notification inbox with its badge
- the notification email digest

Issue search also applies `issueVisibleTo` (`internal/store/issue_store.go`), the private-issue rule. A private issue
shows only to its author and to the users `CanWrite` lets in: the repo's owners and effective `writer` or `admin`,
direct or by team. Issue pages, pinned issues, milestone issue lists and counts, a pull request's linked issues, and the
repo's Issues tab count use the same rule. Search skips soft-deleted repos.

The activity feed, its counts and the public profile share `eventShown` (`internal/store/event_store.go`):

- An event about a private issue or pull request shows only to the people `issueVisibleTo` or `pullVisibleTo` admits. It
  never shows on a profile, whoever looks at it.
- Events of a repo the viewer can't read, their own included, are hidden until that changes. So are events of a
  soft-deleted repo.

Titles are the current ones of the issue or pull request. `events` stores no comment text. `events.comment_id` names the
comment, and the query reads the text from it. An edit therefore shows at once, and a deleted comment's event is gone.
`events.issue_id` and `events.comment_id` cascade when the issue or comment row is deleted.

Any new query that lists or counts events needs `eventShown`, and one that returns the payload needs `eventCols`.

`CanWrite` doesn't know about [edits by maintainers](./pr-merge.md#edits-by-maintainers), because it also guards the
fork's settings, secrets and other branches. Code that changes one branch asks `HeadGrantService` when `CanWrite`
refuses. `Handler.editBranch`, `Handler.pullHead` and `PushVet.Check` do that.

These four answer for a whole repository. Which of its branches, commits, pull requests and Runs a reader sees is a
second question, asked with a `RefView` after `CanRead`: see [private branches](./private-branches.md#refview).

### Two-Layer Enforcement Pattern

Every state-mutating endpoint enforces authorization at two levels:

1. **Router middleware** (`authMW`) proves identity (authentication)
2. **Handler or service** (`CanWrite`/`CanManage`) proves permission (authorization)

Some handlers delegate authorization to the service layer (e.g., ProjectService checks `CanWrite` internally with the
passed `userID`).

### Private Repos Look Missing

A 403 for a private repo, next to a 404 for a missing one, confirms that the private repo exists. So a caller who can't
read a repo gets exactly the response a missing repo gets, and only readers ever see a 403:

- Signed-in HTML repo pages load the repo with `h.readableRepo`, and pages an anonymous viewer can open with
  `h.readableRepoPage`. Both render the missing repo's 404 page, and run before a feature toggle's 404, which would
  otherwise differ. `TestRepoPageRoutes_PrivateRepo_LooksLikeMissingRepo` walks every route under `/{owner}/{repo}/`,
  git smart HTTP included. It walks them as an anonymous viewer and as a signed-in stranger. Its private repo holds one
  of each issue, pull request, milestone, release, discussion and project the routes name.
- Every `/api/v1/repos/{owner}/{repo}/…` and `/fragments/{owner}/{repo}/…` route starts with `h.readableRepoJSON`, which
  answers `404 {"error":"repo not found"}` in both cases. It runs before sub-resource lookups, body validation, and any
  `CanWrite`/`CanManage`/`IsOwner` check, including checks made in a service.
  `TestRepoAPI_PrivateRepoNonReader_LooksLikeMissingRepo` walks the router and checks this for every such route.
- Project board routes also require the project to belong to the URL's repo (`h.projectIDInRepo`). The project services
  authorize against the project's own repo, so their 403 would otherwise confirm that another repo's project ID exists.
- Line comment update, delete and apply-suggestion only act on a comment on the URL's pull request
  (`h.lineCommentOnURLPull`). Line comment IDs are global, so otherwise write access to one repo would reach another's
  comments, and `/apply` would commit its suggestion content.
- A repo's former name (`repo_aliases`) redirects only a caller who can read the repo. For anyone else it is a missing
  repo, byte for byte. The `RepoAlias` middleware holds back the handler's `404` and asks the alias table only after it,
  and git transport applies the same rule (see [repo-rename](./repo-rename.md)).
- `POST /api/v1/repos/from-template` answers a private repo's ID with the same 404 as a missing ID, before checking that
  it is a template.
- `GET /search/code?repo=owner/name` matches nothing when the viewer can't read that repo, exactly as when it doesn't
  exist (`h.searchableRepo`). Falling back to a search of every repo the viewer can read would tell the two apart.
  `TestCodeSearch_PrivateRepoFilter_LooksLikeMissingRepo` checks this for an anonymous viewer and a signed-in stranger.
- `POST /api/v1/repos/{owner}/{repo}/restore` targets a soft-deleted repo, which `readableRepoJSON` can't see. A caller
  who may not restore it gets the same 404 as when no deleted repo exists.
- Git smart HTTP (`info/refs`, `git-upload-pack`, `git-receive-pack`) loads the repo with `h.gitReadableRepo`, after
  validating the path, the `service` parameter and a Basic PAT's scope. An anonymous caller gets a `401` challenge for a
  private repo and a missing one alike, because git asks for credentials only on a `401`. A signed-in non-reader gets
  `404 repository not found`. Over SSH, a non-reader gets `repository not found`. See
  [git-transport](./git-transport.md#responses).

---

## First-Run Wizard (`/setup`)

When no users exist, **all routes redirect to `/setup`**. The first person to submit the form becomes superadmin. After
any user exists, `/setup` permanently redirects to `/`.

When the instance can't send email (no `smtp.host`), the form also asks for an optional **recovery contact**. The form
fills it in as you type the admin's email, until you edit it. The server checks a value like the admin form's (an email
address or an http(s) URL, `RecoveryContactHref`) before it creates the account. It saves the value to `site_settings`
afterwards. You can leave the field empty, and the admin pages then warn until a contact is set. With email on, the form
doesn't show the field.

`RequireSetup` middleware runs globally. Always passes `/setup`, `/static/`, `/invite/`, `/htmx.min.js`, and
`/alpine.min.js` through unconditionally.

`SiteSettingService.IsSetupComplete()` caches the result atomically via `sync/atomic.Bool`. Once it is true, it never
queries the DB again.

## Instance Settings (`site_settings` table)

| Key                  | Default | When `false`                                                                                   |
| -------------------- | ------- | ---------------------------------------------------------------------------------------------- |
| `allow_registration` | `true`  | Blocks new account creation (form & OAuth). Invite tokens bypass this.                         |
| `allow_login`        | `true`  | Blocks non-superadmin, non-invited logins, by passkey too. "Sign in" link hidden from navbar.  |
| `code_navigation`    | `true`  | Turns [code navigation](./code-navigation.md#turning-it-off) off in every repository.          |
| `recovery_contact`   | empty   | Not a switch: the contact the password recovery page offers when the instance can't send email |
| `terms_content`      | empty   | Not a switch: the Markdown behind `/terms`; empty shows the default text                       |

Terms of service text (`terms_content`) is saved with `POST /api/v1/admin/terms` and served at `/terms`.

## Invitation System

Superadmin generates token link → shares manually. No SMTP required.

1. The superadmin POSTs `email` to `/api/v1/admin/invitations`, which creates a 32-byte hex token with a 7-day expiry.
   - The server refuses an address an account already has (any case) and writes no row, since `GetUsableByToken` would
     treat that invitation as unusable from the start.
   - Optional `org` and `org_role` (`member` when empty, else `owner`) name an organization the account joins
     (`invitations.org_id`, `org_role`, migration 175). An unknown org is refused with `422`, and another role with
     `400`.
   - The superadmin's confirmation covers an owner role too, as it does for
     [adding an organization owner](#adding-an-organization-owner).
2. Admin panel displays `/invite/{token}` link for copying (the button reads **Create invitation link**: Cloudzilla
   never emails an invitation)
3. Recipient visits link → form with `email` pre-filled (read-only), and the organization and role it joins, if any
4. On submit: one transaction claims the invite (`accepted_at`), creates the user with `is_invited = TRUE` and adds the
   org membership, JWT cookie set → redirect `/`. An org deleted before then sets `org_id` to NULL
   (`ON DELETE SET NULL`), so the link still makes the account, without a membership

There are two entry points, and both are behind the [identity confirmation](#confirming-sensitive-actions):

- **The Invitations card** on `/admin/settings#invitations` lists every invitation, with its org and role, and gets the
  list back. Its form has the address alone. A refused address comes back as a 409 (`writeError`, shown as a toast).
- **Create invite link** on `/admin/users` opens a dialog that posts `from=users`. The dialog also has the Organization
  picker, listing every organization, and a Role field shown only once an organization is chosen. It gets back the full
  `<base_url>/invite/{token}` link with a Copy button in place of its form. A refused address comes back as the dialog's
  form with an inline error.

The dialog's response also updates the page's "N pending invitations" line. That line counts invitations whose link
still works, links to the Settings card, and is hidden at zero.

`is_invited` users always bypass `allow_registration` and `allow_login` checks.

An invite is usable only while unaccepted, unexpired, and no account has its email (case-insensitive). Every other
token, unknown ones included, gets the same generic "no longer valid" page without the invitation. The reason is that
accepted invitations stay in the table, and their email now belongs to a registered account.

That page, and the dead self-service sign-up link's, show the same recovery contact box as the forgot-password page
(`contactBox` in `password_reset.templ`). A signed-out visitor has no other way to ask for a new link. The box names the
published contact, else the administrators, else just says to ask whoever invited them. It ends with what to tell them.
Any token reaches these pages, so `authContact` lists administrators only while email is off. At that time
`/auth/password/forgot` already names them to everyone.

Dead reset, verification and sign-up links share one layout (`deadLink` in `password_reset.templ`): the reason, the next
step, and that step as the primary button. With email configured, the step is a new link. Without it, the reset and
verification pages show the contact box under "Ask an administrator" instead. The sign-up page then points at the direct
sign-up form, which is what `/register` serves when email is off.

A wrong email or password on `/login` is one form-level alert, "Email or password is incorrect.", and marks no field,
since it can't say which was wrong.

## Self-Service Signup

With `smtp.host` set, `/register` asks only for an email and always answers "Check your inbox", mailing in the
background:

- New address: a single-use link to `/register/complete/{token}` (24 hours) where the owner picks a username and
  password. The account starts with its email verified, since only the address's owner could open the link.
- Address with an account: a "you already have an account — sign in" email.

The response never reveals whether an address has an account. `signup_tokens` stores links as SHA-256 hashes, one per
address, and a new request replaces it. An address gets at most one email per 5 minutes. `POST /register` and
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
     unverified local address may belong to whoever registered, was invited with, or edited their profile to it first.
     The callback then re-renders the login page with a 409 and links nothing (`ErrOAuthAccountExists`). The owner signs
     in with their password and then either verifies the address or
     [connects Google](#connecting-google-to-an-existing-account) explicitly.
   - The account isn't linked to a Google ID already. A second Google account for the same address gets a 409
     (`ErrOAuthAlreadyLinked`) and the existing link stays.
   - `allow_login` admits the account, as for a linked sign-in (superadmin, invited, or login enabled). Otherwise the
     answer is `ErrLoginDisabled` and nothing is linked.
   - The account has a password. Its email change is then [confirmed](#confirming-sensitive-actions), so a stolen
     session can't swap in an address it controls, verify it, and pull in its own Google account. Accounts created
     through LDAP or SAML have no password and get `ErrOAuthAccountExists`.

   The link is written only after every factor has passed. A link made before the TOTP prompt would stay after a failed
   or abandoned code. It could also claim the account's one Google slot for whoever holds that Google account.

   - Without TOTP, `signInLinking` links before starting the session.
   - With TOTP, the signed `cz_totp_pending` token carries the pending link, and `VerifyTOTP` links once the code is
     correct.

   `OAuthLinkService.LinkByVerifiedEmail` → `UserStore.LinkOAuthByVerifiedEmail` re-checks the email, its verification
   and the empty link in the `UPDATE` itself. An email change or another link that happens in between therefore wins.
   The sign-in then fails, because the Google identity was a first factor only by matching the address. The audit log
   records each link as `user.oauth.connect` (with `"via": "verified_email"`), and the account gets an email, as for an
   explicit connect.

4. Otherwise a new account is created, subject to `allow_registration`, linked to the Google ID, and starts with its
   email verified, since Google verified it.

The callback refuses with 400 before any token exchange unless the `state` parameter equals a non-empty `oauth_state`
(sign-in), `oauth_link_state` or `oauth_reauth_state` cookie. An empty cookie matching an empty `state` does not count,
or a victim's browser could be signed in with an attacker's `code`.

LDAP and SAML still never link on email, verified or not, because only the IdP operator confirms the address they
assert.

## Email Verification

`users.email_verified_at` (migration 091) is `NULL` until the address is proven. Accounts that existed before it start
unverified. Google sign-ups and accounts created from a [signup link](#self-service-signup) start verified. Proving an
address takes a single-use link sent to it, so it needs SMTP (`smtp.host`, see
[configuration](./configuration.md#email-smtp)). Without SMTP, `EmailVerificationService.Available()` is false, and the
server never issues a link. Settings → Email shows a note instead of the resend button, and only a superadmin can mark
an address verified.

**Links.** `<server.base_url>/verify-email?token=<token>`, where the token is 32 `crypto/rand` bytes, base64url-encoded.
`email_verification_tokens` (migration 092) keeps only its SHA-256, with the user, the address it was sent to,
`expires_at` (24 hours) and `used_at`. The server issues a link in three cases:

- when an invite is accepted (the admin supplied that address)
- on an email change
- when the user presses "Resend verification email" in Settings → Email (`POST /settings/email/resend-verification`)

The classic registration form runs only without SMTP, so it issues none. The request issues the token, and the email
goes out in the background so a slow SMTP server doesn't delay the request. The server only logs a delivery error and
keeps the token, since the mail server may have accepted the message before failing the session.

The email and the confirm page name the account (username and address). An address's owner can then refuse to confirm an
account someone else registered with it. Confirming it would let that account take over their later Google sign-in.
Settings → Email says whether a link for the current address is still usable.

An expired or invalid link's page depends on the visitor:

- **Signed in, with SMTP on:** it offers **Send a new link** (a plain `POST` to the settings route), and says to ask an
  administrator second.
- **Signed in, without SMTP:** it says the instance can't send email, so an administrator has to mark the address
  verified.
- **Signed out:** it says to sign in first.

**Rate limit.** One link a minute per user and per address (case-insensitive), counted across resends, invite acceptance
and email changes. It is checked under a lock on the user row and an advisory lock on the address, so concurrent
requests can't both pass. Spent and revoked rows stay until the user's next link replaces them. A deleted user's rows
keep counting for the address (`user_id` is set to `NULL`). Changing the address repeatedly, recreating the account, or
moving the address to another account therefore doesn't get around the limit. A new link revokes older ones. When an
email change happens within the minute, no link goes out. Settings shows that none is pending, and the user resends
after the minute.

**Verifying.** `GET /verify-email` only checks the token and shows a confirm button, because mail scanners fetch links.
`POST /verify-email` (CSRF-protected, no session needed) uses it up. Both respond with `Referrer-Policy: no-referrer`
and `Cache-Control: no-store`. A link verifies the account it was issued to, whoever submits it, and only while that
account's email is still the address it was sent to. Only a pending link shows the account. Otherwise the page reports
verified, expired (410) or invalid (400). Invalid covers unknown, malformed, used and revoked links, and links for an
address the account no longer has. Success uses up all of the user's outstanding links and writes `user.email.verify`
(method `link`) to the audit log.

**Email changes.** Changing the address needs the password and TOTP code
([Confirming sensitive actions](#confirming-sensitive-actions)). `UserService.UpdateProfile` clears `email_verified_at`
and revokes outstanding links in the same transaction as the change. It then emails the old address that the change
happened, naming the new one, and issues a link to the new address, subject to the rate limit. The handler writes
`user.email.change` (from, to) to the audit log. Saving the profile with the same address needs no confirmation and
keeps it verified.

**Manual verification.** A superadmin enters a username and that user's current email under `/admin/settings` → Email
verification (`POST /api/v1/admin/users/verify-email`). Both must match the account, the email case-insensitively (404
otherwise). The action therefore doesn't verify an address changed since the admin checked it. It writes
`user.email.verify` (method `admin`, with the email) to the audit log, with the admin as actor.

**Additional emails.** Settings → Email lists extra addresses besides the account's (`user_emails`, migration 125). They
credit commits and nothing else. Sign-in, notifications and password reset use `users.email`. `userByAuthorEmail`
(`internal/service/commit_email.go`) resolves an author as noreply address, then primary address, then a _verified_
additional address. An unverified one credits nobody, and removing one stops crediting at once. Adding
(`POST /settings/emails`) and removing (`POST /settings/emails/{id}/remove`) confirm like an email change
([Confirming sensitive actions](#confirming-sensitive-actions)) and write `user.email.add` / `user.email.remove` to the
audit log. Adding needs SMTP (`EmailVerificationService.AddAddress` returns `ErrEmailVerificationUnavailable` without
it, and the page hides "Add email"). The primary address has no remove control, and an extra can't become the primary.

An address belongs to one account. `user_emails` has a unique index on `lower(email)`. Triggers on `users` and
`user_emails` refuse a primary that equals an extra, and an extra that equals a primary. Sign-up and `UpdateProfile`
therefore get `ErrEmailTaken` too. The triggers take an advisory lock per address, like the owner-name triggers. An
unverified claim older than the link's 24 hours is dropped when anyone claims the address, so nobody holds an address
they never proved. An account has at most 10 extras and may add one a minute (counted from the rows it still has).

The link is a separate token (`user_email_tokens`, SHA-256 only, 24 hours, single use), but goes to the same
`/verify-email` page. `Check` and `POST /verify-email` try the primary tokens first, then these. Verifying writes
`user.email.verify` with `additional: true`.

A connected Google account is a sign-in that stays after the current session ends. Connecting one from settings
therefore needs the password and TOTP code, not just a session. A link made by verified email (step 3) needs no
confirmation at sign-in, because both Google and the account proved the address. Every way to put a different address on
the account needs confirmation. The server emails the account about the link and lists it under Connected accounts,
where the user can disconnect it. Signing in with it still asks for the TOTP code (see
[Two-factor authentication](#two-factor-authentication)).

## Connecting Google to an Existing Account

Account settings → Security → Connected accounts links a Google account to a signed-in account on request, instead of by
matching emails. `OAuthLinkService` holds the rules. `ConnectGoogle`, `DisconnectGoogle` and the link mode of
`GoogleOAuthCallback` call it.

**Connect** (`POST /settings/connected-accounts/google`, form `password` and `code`):

1. Refused unless `oauth.google_client_id` and `oauth.google_client_secret` are set, and unless the password (plus the
   TOTP code, when TOTP is on; backup codes aren't accepted) is correct. A session alone is not enough, so nobody can
   use a stolen session to add a Google sign-in that stays after it. Accounts without a password (created by Google,
   LDAP or SAML sign-up) cannot re-authenticate, so they cannot connect.
2. `BeginLink` stores a random 32-byte state for 5 minutes in `oauth_states` (migration 088), bound to the user and the
   purpose `link`. Only its SHA-256 is stored, and a newer connect replaces the user's pending one. The raw state goes
   into the `oauth_link_state` cookie (HttpOnly, `Path=/auth/google/callback`) and into Google's authorization URL,
   which asks Google to let the user pick an account (`prompt=select_account`). The redirect is a 303, so the browser
   does not re-post the password to Google.

**Callback, link mode**: `GoogleOAuthCallback` runs link mode only when the `oauth_link_state` cookie matches the
`state` parameter. Otherwise it runs the login flow above, unchanged. The route runs `optAuthMW` so link mode can read
the session. Link mode clears the cookie, then:

1. `ConsumeLinkState` deletes the state before anything else can refuse, so every attempt uses it up. It returns the
   `LinkGrant` that `Link` requires. These are refused and can't be retried: a replay, an expired state, a state started
   by another account, and one that reaches a signed-out browser.
2. The signed-in user must be the one who started the flow.
3. Google must report `verified_email`, and its userinfo must carry an `id`.
4. If that Google ID is linked to this account, nothing changes. If it is linked to another account, or this account is
   already linked to a different Google ID, the link is refused. The update only runs `WHERE oauth_provider = ''`, and
   `users_oauth_idx` refuses a Google ID another account took meanwhile.
5. Link mode never creates an account or issues a session cookie. Errors return to
   `/settings?profile_error=google_…#connected-accounts`. Success shows a one-time notice through the
   `cz_settings_notice` cookie.

**Disconnect** (`POST /settings/connected-accounts/google/disconnect`, form `password` and `code`) needs the same
re-authentication and clears `oauth_provider`/`oauth_id`. An account without a password is refused
(`ErrReauthNoPassword`), and the store's update also requires a password, so the account's only sign-in is never
removed.

Both changes write an audit entry (`user.oauth.connect` with the Google ID and email, `user.oauth.disconnect` with the
Google ID) and, when SMTP is configured, email the account a notice. The notice ignores notification preferences, since
muting it would hide an account takeover. Both routes need CSRF like any cookie-authenticated form post, and are closed
to OAuth-app tokens.

## Usernames

Usernames and organization names are repository path segments. A new one must match `^[A-Za-z0-9][A-Za-z0-9_-]{0,38}$`
and not be a reserved route segment. The reserved segments, compared case-insensitively, are:
`activity admin api apps attachments attention auth authorizations avatars cloudzilla-actions explore file-row fragments from-template ghost gists healthz invitations invite issues latest login logout new notifications oauth organizations orgs pulls read-all readyz register repos search settings setup stars static terms topic unread-count v2 verify-email`.

`service.ValidateOwnerName` checks the rule on create and on rename, never on a stored name. A router test fails if a
top-level route segment is missing from the list. `v2` is the container registry's prefix. Startup logs a warning naming
an existing account called `v2`, which is unreachable at its old URL.

Setup, registration, signup, invites and `POST /api/v1/orgs` reject a name that breaks this rule. Google OAuth derives
the username from the display name by dropping other characters. It falls back to the email's local part, then `user`.
LDAP/SAML replace other characters with `_`, falling back to `sso_user`.

Users and organizations share one namespace (`/{owner}` and `<repos_root>/<owner>/`), compared case-insensitively.
Nobody can register `Acme` while org `acme` exists. Every user and organization insert checks this in the same statement
(`ownerNameTakenCond` in `internal/store/user_store_create.go`). It refuses a taken name with `ErrUsernameTaken`, or
`ErrOrgNameTaken` for `OrgService.Create`. Google OAuth moves on to the next numbered candidate (`2`, `3`, …) instead.
Triggers from migration 080 also lock each exact name, so two concurrent creates of one name cannot both take it.

A username can be changed ([Username rename](./username-rename.md)). The old name is held for 90 days
(`accounts.username_hold`), so every insert and rename above refuses it to anyone else. It redirects until someone takes
it.

An organization can be renamed too ([Rename](./organizations.md#rename)), and the new name follows the same rule and
namespace. The old name stays in `org_aliases` and redirects to the renamed org, but it is not held. Any user or
organization insert or rename onto it succeeds. In that statement, the same trigger deletes the alias and the repo
aliases under that name.

## Account Deletion

`POST /settings/delete-account` calls `UserService.DeleteUser`. In one transaction, `UserStore.DeleteWithOwnedRepos`
does this:

- It deletes the user's personal repositories (soft-deleted ones included) and everything in them.
- It drops the user's pending review requests.
- It hands what the user wrote in repos they don't own, org repos included, to the [ghost user](#the-ghost-user).
- It deletes the user row, which cascades to gists, keys, tokens, stars, watches, reactions and activity.

Org repos have no `owner_id`, so they stay with their org. Their `created_by` becomes `NULL`, and a `deleted_by` naming
the user passes to the ghost. The user's export objects (`exports/<user id>/…`) are deleted after the transaction
commits, like the avatar. See [Account export](./storage.md#account-export).

Before touching any directory, `DeleteUser` refuses in two cases:

- The user is the only owner of an organization (`ErrSoleOrgOwner`, shown as `sole_org_owner`). The transaction checks
  this again with every org the user belongs to locked. Promoting, demoting or removing a member takes the same lock.
- The user is the only active superadmin (`ErrLastSuperadmin`, shown as `last_superadmin`). The transaction re-checks
  this under the lock described in [Managing accounts](#managing-accounts).

Around that transaction, `RepoService.DeleteWithOwner` handles the repo directories:

1. `DeleteWithOwner` renames each personal repo's `<name>.git` and `<name>.wiki.git` to `.deleted.<unix_ts>`.
2. If the transaction fails (for example `ErrOwnedReposChanged`, when a repo was created or restored after step 1), it
   renames them back.
3. Once the row is gone, it removes those directories and the copies of every personal repo the user had soft-deleted,
   which `PurgeExpired` can no longer find. Older soft deletes didn't move the wiki with its repo and left it at
   `<name>.wiki.git`. It removes such a wiki too, unless another row still names it.

The freed username can then be registered or taken as an org name. Names the account had before stay
[held](./username-rename.md#the-hold). Repo creation refuses any name whose directory still exists, so nothing the old
account left on disk is ever served under the new owner.

### The actions bot

A Workflow token acts as the built-in user `cloudzilla-actions` ([Workflow token](#workflow-token)). Migration 186
creates it, with `actions_bot_user_id()`, in the same way as the ghost below. It has no password, identity or verified
email, and notification email is off. It has a reserved name (or the next free `cloudzilla-actions<n>`), and a trigger
refuses to delete the row. Lookups by name, email or search prefix and the account count skip it (`notBuiltIn`), and
`NotificationStore.Create` refuses it a notification. It holds no role anywhere: without a grant in the request context
it reads what anyone may read.

### The ghost user

A deleted account's issues, pull requests, comments, reviews, discussions and other contributions to repos it didn't own
stay, credited to `ghost`. Migration 089 creates that user and an SQL function, `ghost_user_id()`, returning its ID. If
an account named `ghost` already exists, the ghost takes the first free `ghost<n>` instead.

`ghostReassignments` in `internal/store/user_store_delete.go` lists the columns the delete moves to the ghost: every
reference to `users(id)` with no `ON DELETE` action, which would otherwise block it. Usernames copied into those rows
(`author_name`, `actor_name`) are rewritten too, so whoever registers the freed name isn't credited. A migration that
adds such a reference must give it an `ON DELETE` action or add it to the list;
`TestGhostReassignments_CoverEveryUserFKWithoutDeleteAction` fails until it does.

- **Sign-in:** the ghost has no password, OAuth or SSO identity, token or key, and email lookups skip it. Notification
  email is off.
- **Lookups:** lookups by username, email or search prefix skip it (`notBuiltIn`). Nobody can therefore add it to an
  org, transfer a repo or org to it, add it as a collaborator, assign it, mention it or request its review. `/ghost` and
  `GET /api/v1/users/ghost` return 404. Lookups by ID still load it for the content it holds.
- **Setup:** `IsSetupComplete` counts accounts without it (`UserStore.CountAccounts`), so a fresh install still starts
  at `/setup`.
- **Name:** `ghost` is a reserved owner name, and the row itself holds its name against case variants. A trigger refuses
  to delete the row.
- **Reviews:** submitted reviews pass to the ghost and stay on the pull request, but count toward neither merge gate.
  `CountApprovals`, used by branch protection and by the count the pull request page shows, skips them. A ghost's
  `changes_requested` doesn't block merging, since nobody could withdraw it. The one-review-per-reviewer index excludes
  the ghost, so it can hold several reviews on one pull.
- **Imported records:** what an [import](./repo-import.md#outside-authors) brings belongs to the ghost too, with
  `imported_author_id` naming the Outside author. An account can claim a name it is offered, which gives it an author's
  rights on those records, private issues included. Deleting the account returns them to the Outside author, not to a
  plain ghost. An imported review counts toward neither merge gate, claimed or not.
- **Invitations:** pending instance invitations the user sent stay valid, sent by `ghost`. Delete them from the admin
  page to revoke them.

## Managing accounts

`/admin/users` lists every account but the ghost, 50 a page, newest first. Its query parameters are:

- `q` matches any part of a username or email, ignoring case. `%`, `_` and `\` are literal. The leading wildcard means a
  scan of `users`, accepted for its size.
- `role` (`superadmin`, `user`), `status` (`active`, `suspended`) and `twofactor` (`on`, `off`) filter the list. An
  unknown value matches everything.
- `sort` (`created`, `username`, `email`) and `dir` (`asc`, `desc`) order it. An unknown value falls back to newest
  first.

Sorting and paging keep every filter.

`/admin/audit-log` takes `sort` and `dir` too, over `time`, `actor`, `action` and `target`. Below `sm`, where the
columns fold into one, `components.SortStrip` puts all four links in its heading.

- **Filters:** `actor` (a case-insensitive name prefix), `action`, `target_type` and `from` / `to` (`YYYY-MM-DD`, both
  UTC days inclusive). The page ignores an unparsable date.
- **Choices:** action and target type are selects of the values in `model.AuditActions` and `model.AuditTargetTypes`,
  each with a readable label. `TestAuditChoices_CoverEveryConstant` fails when a new `AuditAction*` or `AuditTarget*`
  constant has none. A value outside the list, from an old bookmark, stays selected.
- **Empty result:** a filtered empty result names the filters in force and offers **Clear filters**.
- **Times:** a Details column shows each entry's metadata, where a value that is an RFC 3339 time renders as a UTC date
  and time. The row times carry `data-local-time="fixed"`, which `static/local-time.js` skips. The filters, the rows and
  the labels therefore all name UTC, whatever zone the browser is in.
- **Links:** the actor links to its profile, and a `user`, `org` or `repo` target to its page, only while the row still
  exists. `AuditLogStore.List` joins them, so there is no per-row lookup.

`/admin/users/{username}` shows one account and its actions. It shows the email and verification, role, status, 2FA,
sign-in methods, created date, last web sign-in (from the latest `login` audit entry) and the organizations it solely
owns. The action rows say the account is emailed only when SMTP is configured. An unknown username or the ghost is
a 404.

Each action is a `POST /api/v1/admin/users/{username}/…` and needs the acting admin's
[confirmation](#confirming-sensitive-actions). It refuses the admin's own account (`ErrAdminSelf`, use Settings
instead). It writes an audit entry with the admin as actor and the account as target.

`password-reset-link` answers with the link, `delete` redirects to the list, and `rename` to the account's new address.
The rest reload the page. The page also lists the account's former usernames, and `/admin/users` those of deleted
accounts. **Release** there posts to `/api/v1/admin/held-names/{name}/release` and writes `admin.user.name_release`:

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
| `unlink`                      | Removes the SAML and SCIM link and ends sessions; the account keeps everything else, and its owner can sign in again with a reset link or a passkey ([sso](./sso.md#needs-attention))                                                                                                                                                                                                                                     | —                                                                                                                                              | `admin.scim.unlink`                                                      |
| `delete` (`confirm_username`) | `UserService.DeleteUser`, as for [self-service deletion](#account-deletion)                                                                                                                                                                                                                                                                                                                                               | The account solely owns an organization (an admin can [add another owner](#adding-an-organization-owner)); it would leave no active superadmin | `admin.user.delete` (email)                                              |

An **active superadmin** is `is_superadmin AND suspended_at IS NULL`, excluding the ghost. Refusing the admin's own
account stops one admin alone from removing the last one.

For concurrent actions, suspend, demote and account deletion each lock every active superadmin row and re-count in the
same transaction (`keepActiveSuperadmin`). The lock is `SELECT … FOR NO KEY UPDATE`, ordered by id, before any other row
lock. When two admins remove each other, the second therefore fails with `ErrLastSuperadmin`.

### Creating an account

**Create account** on `/admin/users` opens a dialog with a username (with registration's hint,
`components.UsernameRules`), an email and an optional name. It posts to `POST /api/v1/admin/users`, behind the admin's
[confirmation](#confirming-sensitive-actions). `UserService.CreateByAdmin` validates the username (`ValidateOwnerName`)
and the address, and refuses a taken one (any case) with `ErrUsernameTaken` or `ErrEmailTaken`, which the dialog shows
inline on the field. The account:

- gets a bcrypt hash of 32 random bytes nobody sees, not an empty hash. An empty one marks a single sign-on account,
  which `IssueLink` refuses and the forgot-password mail treats as having no password. No password signs it in until the
  link sets one;
- is `is_invited = TRUE`, so `allow_login = false` doesn't lock out an account an admin just made, as for an accepted
  [invitation](#invitation-system);
- starts with its email unverified, and is mailed the verification link when SMTP is configured (an admin can still
  [mark it verified](#email-verification)).

The handler then issues `PasswordResetService.IssueLink(…, PasswordResetByAdmin)` and writes `admin.user.create` (target
the new account, metadata `email`) with `RecordNow` before answering, so it never shows a link that isn't in the audit
log. The dialog shows the [reset link](#resetting-a-forgotten-password) once, with Copy and a note that it works once
and lasts 24 hours. The server stores only its hash, and closing the dialog drops it from the page. Without HTMX the
route answers `201` with `username`, `link` and `expires_at`, or a `writeError` 400/409.

### Adding an organization owner

Org permission checks look only at `org_members`, so a superadmin has no standing access to an organization outside
[admin mode](#admin-mode). When an org's only owner is suspended, nobody can manage it, and an admin can't delete that
owner (`ErrSoleOrgOwner`). The admin user page lists such orgs under "Sole owner of", each with a field for a new
owner's username. It posts to `POST /api/v1/admin/orgs/{org}/owners` with `username` and an optional `from`, the user
page to return to. [`/admin/organizations`](#repositories-and-organizations) finds them with `owners=none` and offers
the same action. The action needs the admin's [confirmation](#confirming-sensitive-actions) and writes
`admin.org.owner_add` (target the org, `username` in the metadata).

`OrgService.AdminAddOwner` promotes a member or adds a non-member as owner. For an existing owner it changes nothing.
The ghost is a 404 and a suspended account `ErrUserSuspended` (409), since a suspended owner couldn't manage anything.
The superadmin doesn't become a member unless they name themselves. It can't remove or demote an owner. The new owner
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
  [admin mode](#admin-mode), a private repository of someone else has no link and no actions, and the page links to
  `/admin/mode` and back. Restoring a repository and adding an owner work without it.
- **The actions are the owner's own routes**, with their confirmations, refusals and audit entries. The forms send
  `return_to`, which `adminReturn` honours only for these two pages, so the admin lands back on the same filtered list.
- **Restore** sends `repo_id`, because an organization can have several deleted repositories with one name. Without it
  the newest is restored. The list shows who deleted it, when, and the day it is purged.
- **Size** is `repositories.size_bytes`, Git and wiki, as [quotas](./configuration.md#quotas) measure it; "Not measured"
  until the first measurement. LFS is shown beside it, isn't a sort key, and isn't in an organization's total.
- **Deleting an organization** is offered only when it has no live repositories. The dialog says how many deleted ones
  can't be restored afterwards.

### Addresses in the audit log

An entry has the address and user agent of the request behind it. A handler passes its request to `AuditService.Record`.
A service that has only a context calls `RecordAs`, which finds them there (`internal/requester`): `middleware.ClientIP`
puts them in, sign-in adds the account, and the SSH server does both for a push. Pass that context on, or
`context.WithoutCancel` of it. `RecordAs` leaves the address out when the entry's actor isn't the account that sent the
request, such as a rule passed by an auto-merge that somebody else's request set off, and in background work.

### Audit log API

`GET /api/v1/admin/audit-log` ([parameters and response](./api-reference.md#audit-log)) is for collectors such as a
SIEM. It returns everything the log holds, IP addresses and emails included. It is open to a superadmin's session and to
a personal access token with **`audit:read`**.

- **Creating the token** takes a superadmin (`ErrAuditTokenSuperadmin`) and an expiry within a year
  (`ErrAuditTokenNoExpiry`). A [signing key](#confirming-sensitive-actions) is optional.
- **Using it.** Token claims never carry `IsSuperadmin`, so the route sits outside the `/api/v1/admin` group and
  `mayReadAuditLog` looks the owner up on every request. A demoted or suspended superadmin's token stops working at
  once.
- **Actors without an ID.** What the identity provider did has the actor name `scim` or `saml` and a `null` actor ID,
  which tells it from an account of that name.
- **Private branches.** Every superadmin and every collector reads the log. An entry about a
  [private branch](./private-branches.md) therefore says `(private branch)` where the name would be. It names the kind
  of a bypassed rule without the commit or path that broke it. The same goes for an entry about a branch that doesn't
  exist yet, in a repository that has had private branches.
- **Reading forward.** An entry gets its ID before it commits, so one can appear below an ID a collector has read past.
  With `after`, the answer stops short of anything recorded in the last 5 seconds.

## IP allowlist

A superadmin can restrict the Instance to known networks at `/admin/access-policies`. Each rule is a CIDR range or a
single address, IPv4 or IPv6, and can be enabled or disabled. **With no enabled rule there is no restriction.** With one
or more, only addresses inside an enabled rule get in.

`ip_allowlists` (migration 145) holds the rules, each stored as its masked prefix (`service.ParseAllowlistRule`):

- `203.0.113.7/24` is kept as `203.0.113.0/24`.
- A bare address becomes a `/32` or `/128`.
- An IPv4-mapped IPv6 range becomes the IPv4 range.
- A `/0` is refused, since it would let everyone in while looking like a restriction.

A range can be listed once.

**What it covers.** Every HTTP request: pages, the JSON API, Git over HTTP and LFS, the `/v2` registry, the runner API
and static assets. `middleware.IPAllowlist` runs right after `ClientIP` and the request log, ahead of rate limiting and
the setup redirect. A refused address therefore uses no rate budget and never sees `/setup`. Only `/healthz` and
`/readyz` are exempt, because the server answers them before any middleware. Metrics have their own listener. Loopback
isn't exempt either.

A refusal is `403` with the body `Your network address is not allowed to reach this server.` The server logs it as a
warning with the address and path. It doesn't write it to the audit log, because a refusal happens before sign-in and
anyone can cause one.

**Client address.** The same one the rate limiter and audit log use: the peer, or the first untrusted hop of
`X-Forwarded-For` when the peer is in `server.trusted_proxies` (see
[deployment](./deployment.md#behind-a-reverse-proxy)). IPv4-mapped addresses are unmapped first. Behind a proxy that
isn't listed, every client has the proxy's address, so a rule for the clients' network refuses all of them.

**SSH.** The SSH server checks the connection's address when a client offers a key, before it looks the key up. This
holds for user keys and deploy keys alike. A refused address fails authentication like an unknown key. There is no PROXY
protocol support, so behind a TCP proxy SSH sees the proxy's address. Allow the proxy, or don't put SSH behind one.

**Caching.** Each server process caches the enabled rules for 10 seconds (`service.IPAllowlistCacheTTL`), so a change
made by `cz-admin` or another replica takes effect within that time. A change made on a process's own admin page takes
effect there at once. A database error while reloading keeps the last rules. A process that has never loaded them
answers `503` (and SSH refuses) until it can, retrying at most once a second.

**No superadmin bypass** ([ADR 0010](./adr/0010-ip-allowlist-has-no-superadmin-bypass.md)). The allowlist refuses a
signed-in superadmin from outside the list like anyone else. Instead, the page refuses any change (add, enable, disable,
delete) that would leave the requesting address blocked, with `409` and the reason. The change and the check run in one
transaction holding a table lock. Two changes that are each safe alone therefore can't together lock the admin out.
Disabling or deleting the last enabled rule is always allowed, because it turns the list off.

**The page.** `/admin/access-policies` (superadmin only) lists the rules. It shows the address the server sees for you,
and whether a rule covers it. You can add, enable, disable and delete rules there. Every change takes the
[confirmation](#confirming-sensitive-actions) and writes `admin.ip_allowlist.add`, `.enable`, `.disable` or `.delete`
with the rule as target (`ip_allowlist_rule`, named by its CIDR) and its `label` in the metadata.

**Locked out.** On the server, [`cz-admin ip-allowlist`](./configuration.md#cz-admin-ip-allowlist) `disable --all` turns
the list off. `list`, `add` and `disable <id>` do the rest. The command skips the self-lockout check, since it has no
requesting address. Its audit entries have no actor ID and the actor name `cz-admin`.

## Admin mode

A superadmin is a normal user for repositories and organizations. To open or change another user's settings, they
**enter admin mode** at `GET /admin/mode`. The user menu's "Enter admin mode" leads there, and so does the link on the
403 of a repository or organization settings page. [ADR 1](./adr/0001-superadmin-admin-mode.md) records why.

- **Entering** (`POST /admin/mode`, `next` optional) takes the [confirmation](#confirming-sensitive-actions), with its
  failure limit. It sets an HttpOnly `<auth.cookie_name>_admin` cookie holding a random token. `admin_modes`
  (migration 117) keeps its SHA-256, the user, the `session_version` at entry, `expires_at` and `ended_at`. Only that
  browser has admin rights.
- **Length.** `auth.admin_mode_ttl`, one hour by default ([configuration](./configuration.md)). The admin-mode page says
  so: it ends after that time, or sooner on Leave admin mode, sign-out or a password change.
- **Ending.** Any of these ends it: `POST /admin/mode/leave`, logout, losing the superadmin role, the expiry, or a
  `session_version` bump. **Sign out other sessions**, a password change or reset, and suspension bump that version. The
  banner, the admin-mode page and the **Admin mode** tab at the end of the admin tab strip show when it ends. Outside
  admin mode the tab says it is off.
- **Cookie sessions only.** `middleware.WithAdminMode` is on `authMW` and `optAuthMW`. It skips PATs, OAuth-app tokens
  and a session JWT sent as a bearer header. The git smart-HTTP routes use an auth middleware without it. SSH never sees
  it. See [git-transport](./git-transport.md#repository-permission-rules).
- **What it widens.** `RepoService.IsOwner`, `CanRead`, `CanWrite` and `CanManage`, and `OrgService.IsOwner` and
  `IsMember`, pass for the admin-mode user, after the ordinary check fails. The request context carries that user's id
  (`internal/adminmode`). A check for any other `userID`, such as a notification recipient, is unchanged. Owner-only
  actions (transfer, delete, the `admin` role) are included. SQL list filters (`readableBy`, `ownedBy`) are not.
- **Audit.** Viewing a private repository writes nothing. The audit log records:
  - `admin.mode.enter`
  - `admin.mode.leave` with `reason` `left`, `expired` or `revoked`
  - `admin.mode.action` for each POST, PUT, PATCH or DELETE that passed only through the override (`method`, `path`,
    `target_type`, `target`, `status`)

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
provider) is verified, so it doesn't tell a stranger the account exists. `POST /api/v1/auth/login` answers
`403 {"error":"account_suspended"}`.

An identity provider can suspend too, over [SCIM](./sso.md#provisioned-accounts). `users.suspended_by_scim` marks those,
and the identity provider lifts only its own. A suspension or unsuspension by an admin clears the mark.

Nothing changes for other users. The profile, repositories, issues and comments stay, and collaborators keep their
access to the account's repositories. Superadmins see a "Suspended" badge on the profile. `wantsEmail` skips suspended
accounts, so they get no notification mail, immediate or digest. Security notices still go out. OAuth apps the account
owns keep serving the users who authorized them.

---

## Endpoints

Every route and its middleware is in `internal/router/router.go`. [api-reference](./api-reference.md) lists the
endpoints with the access each needs. Neither shows these:

- `/auth/google/callback` runs `optAuthMW`: its [link mode](#connecting-google-to-an-existing-account) needs the
  session.
- Where an action asks for the password and TOTP code, a [passkey](#passkeys) works too, except on `/settings/password`
  and `/settings/connected-accounts/*`.
- `readableRepoJSON` answers a repo the caller can't read with the missing repo's 404 (see
  [Private Repos Look Missing](#private-repos-look-missing)), and every repository API endpoint checks it before the
  caller's role.
- Draft releases need `CanWrite` on top of read access. For a caller without it, the release lists and the repository
  page leave them out, and every route naming one (tag page, JSON, `title`, `body`, asset download) answers as for a
  missing release.
- Project endpoints below `/projects/{id}` first resolve the project through `projectIDInRepo` (readable repo that owns
  the project, else 404). The service then checks `CanWrite`, or `CanManage` to delete the project.
- Git over HTTP runs `noCookieGitMW`: a session cookie never authorizes it, and admin mode doesn't apply. A
  [Workflow token](#workflow-token) is accepted, with its grant standing in for a role.
- `/v2` uses neither `authMW`, sessions nor CSRF. See [package-registry](./package-registry.md).

---

## Security Measures

| Measure           | Implementation                                                                                                                                                                                                                                       |
| ----------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| CORS              | Origin restricted to `config.Server.BaseURL`; `localhost:3000` added when the base URL host is `localhost` or `127.0.0.1`                                                                                                                            |
| CSRF              | Double-submit cookie; the layout puts the token in `hx-headers:inherited`, and every POST form renders it as a field                                                                                                                                 |
| Body size limit   | 26 MB on any form body, before CSRF parses it; 1 MB on `/api/v1/*` except release assets and generic package uploads, which have their own limits                                                                                                    |
| JWT secret        | The server refuses to start on a published or short secret, unless `auth.allow_insecure_jwt_secret` is on ([deployment](./deployment.md#jwt-secret))                                                                                                 |
| Cookie security   | `Secure` flag configurable via `config.Auth.CookieSecure`; `HttpOnly` always set                                                                                                                                                                     |
| Input validation  | All URL path params validated via `strconv`; repo/user names validated via regex                                                                                                                                                                     |
| Web commit paths  | No `.git` component (any case, NTFS or HFS+ alias); at most 4096 bytes                                                                                                                                                                               |
| SSRF protection   | Webhooks and imports dial only vetted public addresses, an import's API, images and files included; webhooks follow no redirects                                                                                                                     |
| Branch protection | A push that violates a rule is refused per ref, before the ref is written; `require_pull_request` also refuses browser commits and branch deletes, admins included unless the rule sets `allow_admin_bypass` (audited as `branch_protection.bypass`) |
| Repository rules  | [Tag rules and push rules](./repo-rules.md) are checked before a ref moves, on push, web commits, the API and merges; a failed check refuses                                                                                                         |
| SQL injection     | All queries use parameterized placeholders (`$1`, `$2`, ...)                                                                                                                                                                                         |
