# API Reference

All JSON endpoints are under `/api/v1/`. Authentication uses a JWT in an httpOnly cookie (`cz_token`) or an
`Authorization: Bearer <token>` header. Personal access tokens (`czp_...`) and OAuth-app tokens are also accepted in the
`Authorization` header. Both are limited to the routes their scopes admit (see
[Token Scopes](./access-control.md#token-scopes)). A running CI Job's
[Workflow token](./access-control.md#workflow-token) (`czw_...`) is accepted the same way. It is limited to its own
repository and to the routes its `permissions` admit.

## Versions

Within `/api/v1` the API only gains: new routes, new optional request fields, new response fields and new values. Ignore
the ones you don't know. Anything else is a breaking change and is announced two minor releases ahead
([ADR 0016](./adr/0016-api-v1-only-gains-and-removals-are-announced-two-releases-ahead.md)). Routes that answer with
HTML serve Cloudzilla's own pages and may change in any release.

The API was unversioned before v0.12.0. Those paths, such as `/api/repos` for `/api/v1/repos`, still work and are the
same routes: same tokens, same permissions, same rate limits. They stay until 1.0; use `/api/v1` in anything new. `Link`
and `Location` headers always name `/api/v1`. The access log shows the path as it was sent, so an operator can find the
clients still on the old ones. The `route` label of the [metrics](./deployment.md) names `/api/v1` for both.

`/api/runner/*` ([CI](./ci.md)), `/api/scim/v2` ([SCIM](./sso.md#scim)) and `/v2`
([package registry](./package-registry.md)) are protocols of their own, with no `/api/v1` form.

## Rate limits

Every request except static assets, avatars and `/api/runner/*` counts against a budget per hour by default
([configuration](./configuration.md#rate-limits)). A signed-in user's browser sessions share one bucket. All of their
personal access tokens and OAuth-app tokens share another, so a busy CI token can't lock its owner out of the web UI.
Requests without a valid credential count per IPv4 address or IPv6 /64. So do requests made with a token bound to a
signing key, so a leaked one can't spend its owner's budget. Each bucket has a separate budget for each resource:

| Resource   | Requests                                                                                                       | Signed in | Anonymous |
| ---------- | -------------------------------------------------------------------------------------------------------------- | --------- | --------- |
| `core`     | everything not listed below, including `POST /api/v1/repos/{owner}/{repo}/archive`                             | 5000      | 1000      |
| `git`      | `GET …/info/refs`, `POST …/git-upload-pack`, `POST …/git-receive-pack`                                         | 1000      | 200       |
| `archive`  | `GET /{owner}/{repo}/archive/…`, `GET /{owner}/{repo}/commit/{sha}.patch` and `.diff`                          | 100       | 20        |
| `search`   | `GET /search`, `/search/code`, `/search/suggest`, `/search/people`, `/search/palette`, `/search/palette/files` | 600       | 60        |
| `registry` | `/v2/*` except `GET /v2/token`                                                                                 | 20000     | 2000      |
| `lfs`      | Git LFS endpoints (`…/info/lfs/…`, `…/lfs/objects/…`)                                                          | 20000     | 2000      |
| `scim`     | `/api/scim/v2/*`, one bucket per SCIM token                                                                    | 50000     | 200       |

Counted responses carry:

| Header                  | Value                                                           |
| ----------------------- | --------------------------------------------------------------- |
| `X-RateLimit-Limit`     | The budget for this window                                      |
| `X-RateLimit-Remaining` | Requests left in this window                                    |
| `X-RateLimit-Reset`     | When the window resets, in Unix seconds                         |
| `X-RateLimit-Resource`  | `core`, `git`, `archive`, `search`, `registry`, `lfs` or `scim` |

Over budget, the response is `429` with `Retry-After` in seconds. `/api/v1/*` answers `{"error":"rate limit exceeded"}`;
git and pages answer plain text. An unlimited resource (budget `0`) sends no rate-limit headers. Sign-up and password
login also have their own per-IP limits.

---

## Quotas

The operator can set [quotas](./configuration.md#quotas). When the target owner holds as many live repositories as the
quota allows, these requests are refused with `403` and `{"error":"repository quota reached (50 of 50)"}`:

- `POST /api/v1/repos`
- `POST /api/v1/orgs/{org}/repos`
- `POST /api/v1/repos/{owner}/{repo}/fork`
- `POST /api/v1/imports`
- `POST /api/v1/repos/from-template`
- `POST /api/v1/repos/{owner}/{repo}/restore`
- `POST /api/v1/repos/{owner}/{repo}/transfer`, when it is offered to a recipient who is full, and again when the
  recipient accepts it

Git over HTTP answers `413` with `storage quota reached (X of Y)` for a push that would take the owner past the storage
quota. What counts is the space its objects take once stored. Over SSH the same message arrives on stderr. A push that
only deletes refs is unaffected. While the owner is at or over the quota, committing a file or editing a wiki page
through the web returns `403` with the same message. With no quota set, none of this applies.

---

## Auth

| Method | Path                    | Auth | Description                                                                                                                                                                                                                                                                                                                                                                                                          |
| ------ | ----------------------- | ---- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| POST   | `/api/v1/auth/login`    | --   | Login (JSON `email`, `password`); sets `cz_token` cookie and returns token in body. A user with TOTP on gets `401 {"error":"totp_required"}` and must use a PAT ([details](./access-control.md#two-factor-authentication)). A suspended account gets `403 {"error":"account_suspended"}` once its password checks out                                                                                                |
| POST   | `/api/v1/auth/logout`   | --   | Clears auth cookie; 204, or form 303/HTMX `HX-Redirect` to `/`                                                                                                                                                                                                                                                                                                                                                       |
| GET    | `/auth/google`          | --   | Begin Google OAuth flow (redirects to Google)                                                                                                                                                                                                                                                                                                                                                                        |
| GET    | `/auth/google/callback` | --   | Google OAuth callback; sets `cz_token` cookie, redirects to `/`; links an existing account only when both Google and the account have verified the email; re-renders login with 403 if Google hasn't verified the email, 409 if the matching account's email is unverified or it is linked to another Google account; redirects to `/auth/2fa` when TOTP is on ([details](./access-control.md#google-oauth-sign-in)) |
| POST   | `/auth/ldap`            | --   | LDAP login (username + password; [SSO](./sso.md))                                                                                                                                                                                                                                                                                                                                                                    |
| GET    | `/auth/saml`            | --   | Initiate SAML SSO flow (redirects to IdP)                                                                                                                                                                                                                                                                                                                                                                            |
| POST   | `/auth/saml/callback`   | --   | SAML assertion consumer service (ACS) callback                                                                                                                                                                                                                                                                                                                                                                       |
| GET    | `/auth/saml/metadata`   | --   | SAML SP metadata XML                                                                                                                                                                                                                                                                                                                                                                                                 |
| GET    | `/auth/saml/return`     | --   | Where a finished SAML sign-in returns to ([SSO](./sso.md))                                                                                                                                                                                                                                                                                                                                                           |

When the `oauth_link_state` cookie matches `state`, `/auth/google/callback` finishes
[connecting Google](#connected-accounts) to the signed-in account instead: it never signs in, and redirects to
`/settings#connected-accounts`.

### Device login

`cz auth login` uses the device-code flow (RFC 8628). Neither endpoint needs a cookie, CSRF token or client secret, and
every response carries `Cache-Control: no-store`. Both accept a URL-encoded form or JSON body, never the query string.

| Method | Path                        | Auth | Description                                                                                                   |
| ------ | --------------------------- | ---- | ------------------------------------------------------------------------------------------------------------- |
| POST   | `/api/v1/auth/device/code`  | --   | Start a login: `scope` (space-separated, default `repo:write`) and `device_name`; 20 requests per hour per IP |
| POST   | `/api/v1/auth/device/token` | --   | Poll: `grant_type=urn:ietf:params:oauth:grant-type:device_code` and `device_code`                             |

`/device/code` answers `{"device_code", "user_code", "verification_uri", "expires_in": 900, "interval": 5}`. `user_code`
is `XXXX-XXXX`, and the user types it at `verification_uri` (`<base URL>/login/device`); no response or link carries it
in a URL. An unknown scope or `repo:admin` is `400 {"error":"invalid_scope"}`. Over 20 requests an hour from one IP is
`429 {"error":"rate limit exceeded"}`; a sixth unexpired grant from one IP is `429 {"error":"too_many_requests"}` with
`Retry-After: 60`. `/device/token` has no limiter of its own beyond the global one and the per-code interval.

`/device/token` answers `200 {"access_token", "token_type": "bearer", "scope"}` once the user has approved, exactly
once. The token is a personal access token without an expiry, named `cz (<device_name>) · <date>` (`cz CLI · <date>`
when no `device_name` was sent) in Settings → Access tokens. Everything else is `400 {"error": …}`:

| `error`                  | When                                                                      |
| ------------------------ | ------------------------------------------------------------------------- |
| `authorization_pending`  | The user hasn't decided yet; keep polling                                 |
| `slow_down`              | Polled before `interval` elapsed; the interval grows by 5 s for this code |
| `expired_token`          | 900 s passed                                                              |
| `access_denied`          | The user denied the login                                                 |
| `invalid_grant`          | Unknown or already redeemed `device_code`                                 |
| `unsupported_grant_type` | `grant_type` is anything but the device-code URN                          |
| `invalid_request`        | `grant_type` or `device_code` missing, or an unreadable body              |

A failure on our side is `500 {"error":"server_error"}`; the cause is logged.

#### Browser pages

`/login/device` and the pages after it are HTML for people to use in a browser, not API. They need a session (a PAT or
OAuth token gets `403`) and, on `POST`, the CSRF token. The flow, the statuses, the cookie and the threat model are in
[access control](./access-control.md#device-login).

## Confirmed actions

Actions that give lasting access take the account's `password`, and also `code` (the TOTP code) when 2FA is on. Send
them as form fields or in the JSON body. An account with neither sends its directory password (LDAP), the code a fresh
sign-in left in the `cz_reauth` cookie (`POST /settings/reauth/{provider}`), or `email_code` from
`POST /settings/confirm-code`. A wrong confirmation gets 403, and five wrong ones in 15 minutes get 429. Each TOTP code
is accepted once, so a script that confirms several actions waits for the next code each time. A personal access token
created with `repo:admin` skips it for repository and organization administration, never for changes to the account. The
full list is in [access control](./access-control.md#confirming-sensitive-actions).

## Signed requests

A token bound to a signing key (every `repo:admin` token) works only for requests signed with the key's private half.
Any other request gets `401 {"error":"this token needs each request signed with its key"}`.

A `repo:admin` token also works only on its targets. A target stops matching once renamed, transferred or deleted, even
if the name is reused. Any other repository or organization gets
`403 {"error":"this token isn't allowed for that repository or organization"}`. The token creates repositories only in
an organization among its targets. `POST /api/v1/repos`, `POST /api/v1/repos/from-template` and forks into your own
account get the same `403`. So does transferring a repository anywhere but into such an organization.

Each request carries three headers besides `Authorization: Bearer czp_…`:

- `X-Cloudzilla-Timestamp`: Unix seconds, within 5 minutes of the server's clock.
- `X-Cloudzilla-Nonce`: 16 to 64 characters from `A-Z a-z 0-9 - _`, never reused with the token.
- `X-Cloudzilla-Signature`: an `ssh-keygen -Y sign -n cloudzilla-api` signature of the message below, without its
  `BEGIN`/`END` lines and line breaks.

The message is six lines, without a trailing newline:

1. `cloudzilla-request-v1`
2. the method
3. the path and query as sent
4. the timestamp
5. the nonce
6. the hex SHA-256 of the body (of nothing for a request without one)

Bodies over 1 MiB are refused. With a hardware key, `ssh-keygen` asks for a touch for each request unless the token's
key was registered with `no-touch-required`. A shell helper:

```sh
#!/bin/sh
# cz-signed METHOD PATH [BODY_FILE] [CONTENT_TYPE]
# Needs CZ_URL, CZ_TOKEN and CZ_KEY (the private key file).
set -eu
method=$1 path=$2 body=${3:-/dev/null} type=${4:-application/x-www-form-urlencoded}
ts=$(date +%s)
nonce=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')
sum=$( (sha256sum 2>/dev/null || shasum -a 256) < "$body" | cut -d' ' -f1)
msg=$(mktemp)
trap 'rm -f "$msg" "$msg.sig"' EXIT
printf 'cloudzilla-request-v1\n%s\n%s\n%s\n%s\n%s' "$method" "$path" "$ts" "$nonce" "$sum" > "$msg"
ssh-keygen -Y sign -q -f "$CZ_KEY" -n cloudzilla-api "$msg"
sig=$(sed '1d;$d' "$msg.sig" | tr -d '\n')
curl -sS -X "$method" "$CZ_URL$path" \
  -H "Authorization: Bearer $CZ_TOKEN" -H "Content-Type: $type" \
  -H "X-Cloudzilla-Timestamp: $ts" -H "X-Cloudzilla-Nonce: $nonce" -H "X-Cloudzilla-Signature: $sig" \
  --data-binary @"$body"
```

For example, `printf 'username=bob&role=writer' > b; cz-signed POST /api/v1/repos/acme/app/collaborators b`.

## Two-Factor Authentication (TOTP)

| Method | Path                          | Auth     | Description                                                                                                                                                                                                                                                        |
| ------ | ----------------------------- | -------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| GET    | `/auth/2fa`                   | --       | TOTP verification page (reads `cz_totp_pending`)                                                                                                                                                                                                                   |
| POST   | `/auth/2fa/verify`            | --       | Verify a TOTP or backup code (`code`), or a `passkey`; five wrong ones in 15 minutes refuse even the right one for the rest of the window                                                                                                                          |
| POST   | `/api/v1/user/totp/enable`    | Required | Enable TOTP (`secret`, `code` from the new authenticator, and `password` or a `passkey`); 303 to `/settings?profile_error=reauth_failed#security` on a wrong password                                                                                              |
| POST   | `/api/v1/user/totp/disable`   | Required | Disable TOTP (`code` and `password`, or a `passkey`)                                                                                                                                                                                                               |
| POST   | `/settings/confirm-code`      | Required | Email a one-time `email_code` to an account with no password or 2FA ([confirming actions](./access-control.md#confirming-sensitive-actions)); one a minute and five an hour (429), 409 for accounts that confirm another way. HTMX gets the status text with a 200 |
| POST   | `/settings/reauth/{provider}` | Required | `google` or `saml`: sign in there again to confirm a change (`return_to` form field). Redirects to the provider; its callback sets the one-time `cz_reauth` cookie and returns to `return_to`                                                                      |
| POST   | `/settings/password`          | Required | Change the password (`password`, `code` with 2FA, `new_password`, `new_password_confirm`); ends every session and sets a fresh cookie; 303 to `/settings?password_changed=1#password`, or `?password_error=<code>#password`                                        |
| POST   | `/settings/sessions/revoke`   | Required | Sign out every other session: ends all session JWTs issued before and sets a fresh cookie for this browser; 303 to `/settings?sessions_revoked=1#sessions`                                                                                                         |

## Passkeys

WebAuthn passkeys ([access control](./access-control.md#passkeys)). An options route answers with the JSON a browser's
`PublicKeyCredential.parseCreationOptionsFromJSON` or `parseRequestOptionsFromJSON` takes, in `publicKey`. The answer is
the credential's `toJSON()` as a string, in the form field `passkey`. A challenge works once, within 5 minutes.

| Method | Path                                    | Auth     | Description                                                                                                                                                                                                                                       |
| ------ | --------------------------------------- | -------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| POST   | `/api/v1/auth/passkey/options`          | --       | Challenge for signing in; sets the `cz_passkey` nonce cookie                                                                                                                                                                                      |
| POST   | `/auth/passkey`                         | --       | Sign in (`passkey`, optional `next`), with the nonce cookie. 303 to `next`, or the login page with the reason                                                                                                                                     |
| POST   | `/api/v1/auth/passkey/2fa-options`      | --       | Challenge for `/auth/2fa/verify`; needs the `cz_totp_pending` cookie, 401 without                                                                                                                                                                 |
| POST   | `/api/v1/auth/passkey/reset-options`    | --       | Challenge for a password reset (`token` from the link); 403 for an unusable link                                                                                                                                                                  |
| POST   | `/api/v1/user/passkeys/options`         | Required | Challenge for adding one; takes the [confirmation](./access-control.md#confirming-sensitive-actions). 409 at 20 passkeys                                                                                                                          |
| POST   | `/api/v1/user/passkeys`                 | Required | Add it (`passkey`, optional `name`, by default the browser and system). 201 with `id`, `name` and `created_at`; 403 for a refused answer, 409 when it is already registered, 422 for a security key that can't store one or can't verify the user |
| PATCH  | `/api/v1/user/passkeys/:id`             | Required | Rename it (`name`, 1 to 100 characters, else 422). 204                                                                                                                                                                                            |
| POST   | `/api/v1/user/passkeys/:id/remove`      | Required | Remove it, with the confirmation. 204; 404 for another user's passkey                                                                                                                                                                             |
| POST   | `/api/v1/user/passkeys/confirm-options` | Required | Challenge for confirming a change with a passkey                                                                                                                                                                                                  |

All of the options routes answer 409 when passkeys are off. The ones for a known account also answer 409 when it has no
passkey for this address. The four routes without a session share 60 requests per 15 minutes per client IP. The
`/api/v1/user/*` ones need a browser session; tokens can't reach them.

## Connected Accounts

Browser form posts from Account settings. Both need the current `password`, plus `code` (the TOTP code) when two-factor
authentication is on. Errors redirect (303) to `/settings?profile_error=google_…#connected-accounts`. OAuth-app tokens
are refused. See [access control](./access-control.md#connecting-google-to-an-existing-account).

| Method | Path                                             | Auth     | Description                                                                                                                                                                                               |
| ------ | ------------------------------------------------ | -------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| POST   | `/settings/connected-accounts/google`            | Required | Re-authenticates, sets the `oauth_link_state` cookie and redirects (303) to Google. Refused when Google OAuth isn't configured or the account is already linked. The callback writes `user.oauth.connect` |
| POST   | `/settings/connected-accounts/google/disconnect` | Required | Re-authenticates and unlinks Google. Refused for an account without a password. Writes `user.oauth.disconnect` to the audit log                                                                           |

## SSH Keys

| Method | Path                    | Auth     | Description                                                                                                                                            |
| ------ | ----------------------- | -------- | ------------------------------------------------------------------------------------------------------------------------------------------------------ |
| GET    | `/api/v1/user/keys`     | Required | List SSH keys for authenticated user                                                                                                                   |
| POST   | `/api/v1/user/keys`     | Required | Add a new SSH public key (`title`, `public_key`, plus `password` and, with 2FA, `code`; form or JSON). 403 on a wrong confirmation, 429 when throttled |
| DELETE | `/api/v1/user/keys/:id` | Required | Delete an SSH key by ID                                                                                                                                |

## Signing Keys

Keys that sign commits, kept apart from the SSH authentication keys above: the same SSH public key may be registered as
both. Session-only. A key belongs to one account instance-wide. How commits are judged against these keys:
[signed-commits](./signed-commits.md).

| Method | Path                                        | Auth     | Description                                                                                                                                                                                                                                                                                                                                       |
| ------ | ------------------------------------------- | -------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| GET    | `/api/v1/user/gpg_keys`                     | Required | List your GPG keys with `status` (`active`, `removed`, `revoked`), `removed_at`, `revoked_at`, subkeys (`can_sign`), expiry and UID emails. Removed keys only with `?include=removed`                                                                                                                                                             |
| POST   | `/api/v1/user/gpg_keys`                     | Required | Add an armored GPG public key (`public_key`, plus `password` and, with 2FA, `code`). Posting a key you already own updates it in place (200) and restores it if removed; 400 for garbage or a private key block, 422 for an expired or revoked new key or one with no signing-capable key, 409 if another account registered it or you revoked it |
| DELETE | `/api/v1/user/gpg_keys/:id`                 | Required | Remove your GPG key: it stays registered but verifies only commits dated before now (204, idempotent); 404 for another user's key                                                                                                                                                                                                                 |
| POST   | `/api/v1/user/gpg_keys/:id/revoke`          | Required | Mark your key compromised: all its commits, past and future, become Unverified. Final (204); 404 for another user's key                                                                                                                                                                                                                           |
| POST   | `/api/v1/user/gpg_keys/:id/restore`         | Required | Re-activate a removed key (`password` and, with 2FA, `code`, as for add). 204; 409 if revoked; 404 for another user's key                                                                                                                                                                                                                         |
| GET    | `/api/v1/user/ssh_signing_keys`             | Required | List your SSH signing keys (SHA256 fingerprint, `status`, `removed_at`, `revoked_at`); `?include=removed` adds removed ones                                                                                                                                                                                                                       |
| POST   | `/api/v1/user/ssh_signing_keys`             | Required | Add an SSH signing key (`title`, `public_key`, plus the same step-up). Posting your own key returns it (200), restoring it if removed. 400 for an unsupported key, 409 if another account registered it or you revoked it                                                                                                                         |
| DELETE | `/api/v1/user/ssh_signing_keys/:id`         | Required | Remove your SSH signing key, as for GPG; 404 for another user's key                                                                                                                                                                                                                                                                               |
| POST   | `/api/v1/user/ssh_signing_keys/:id/revoke`  | Required | Revoke your SSH signing key, as for GPG                                                                                                                                                                                                                                                                                                           |
| POST   | `/api/v1/user/ssh_signing_keys/:id/restore` | Required | Restore a removed SSH signing key (step-up); 409 if revoked                                                                                                                                                                                                                                                                                       |

## Personal Access Tokens

| Method | Path                      | Auth     | Description                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| ------ | ------------------------- | -------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| POST   | `/api/v1/user/tokens`     | Required | Create PAT (`name`, repeated `scopes` from `repo:read`, `repo:write`, `issues:write`, `pulls:write`, `packages:read`, `packages:write`, `audit:read` (superadmins only; needs `expires_at` within a year) and `repo:admin` (needs `signing_key`, `targets` and `expires_at` within 90 days) — optional `expires_at`, optional `signing_key` (an SSH public key, hardware `sk-` keys included; see [signed requests](#signed-requests)), `targets` (`repo:admin` only: `owner/repo` or `org`, one per line or comma-separated, each one you administer), plus `password` and, with 2FA, `code` form fields); redirects to `/settings#tokens`, which shows the raw token once, via an HttpOnly cookie, or to `/settings?profile_error=reauth_failed#tokens` |
| DELETE | `/api/v1/user/tokens/:id` | Required | Revoke a PAT by ID                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |

Raw token format: `czp_<32-byte hex>`. Use as `Authorization: Bearer czp_<token>`, or as the HTTP Basic password for
git. Only the SHA-256 hash is stored; the raw value cannot be recovered after creation.

The `repo:read`, `repo:write`, `issues:write` and `pulls:write` scopes mean what they do for [OAuth apps](#oauth-apps).
`packages:*`, `repo:admin` and `audit:read` exist for PATs only (`packages:*` for device logins too). What each opens is
in [access-control](./access-control.md#token-scopes). Creating a token without a scope, or with an unknown one, gets
`400`. A PAT never reaches account endpoints. Repository and organization administration needs `repo:admin`. Of the
admin endpoints, only the audit log is open, to `audit:read`. A request outside its scopes gets
`403 {"error":"insufficient_scope"}`, or a plain-text `403` from git over HTTP Basic.

## Commit Email Privacy

| Method | Path              | Auth     | Description                                                                                                  |
| ------ | ----------------- | -------- | ------------------------------------------------------------------------------------------------------------ |
| POST   | `/settings/email` | Required | Form: `keep_email_private=on` turns the setting on, omitting it turns it off. Redirects to `/settings#email` |

Commits made through the web UI are authored as `<username> <email>`. These are new files, wiki edits, merge and squash
merges, and applied suggestions. The email comes from `UserService.CommitAuthor`:

- Setting on (the default for every user), or no account email: `<user id>+<username>@users.noreply.<host>`, with
  `<host>` taken from `server.base_url`.
- Setting off: the account email.

Commits pushed over git keep whatever author the client set. Contributor stats resolve a noreply author back to its user
by the id alone, under any username and host. So commits made before a rename or a `base_url` change stay credited. A
non-noreply author resolves to the account whose primary or verified additional email it is
([Additional emails](./access-control.md#email-verification)). Legacy `username@localhost` authors are not resolved.

## Email Verification

| Method | Path                                  | Auth     | Description                                                                                                                                                                                                                                                                                                                         |
| ------ | ------------------------------------- | -------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| POST   | `/settings/email/resend-verification` | Required | Issue a new verification link for the account's address; the email goes out in the background. HTMX: 204, or JSON `error` with 429 (a link went to the user or the address in the last minute), 409 (already verified), 503 (no SMTP), 500. Form: 303 to `/settings#email`, or to `/settings?profile_error=<code>#email` on failure |
| GET    | `/verify-email?token=…`               | --       | Check a link and show a confirm button naming the account; spends nothing. 410 when expired, 400 when invalid                                                                                                                                                                                                                       |
| POST   | `/verify-email`                       | --       | Form `token`: verify the address the link was sent to. 200 on success, 410 when expired, 400 when invalid or used                                                                                                                                                                                                                   |

See [Email Verification](./access-control.md#email-verification).

## Deploy Keys

| Method | Path                                  | Auth      | Description                                                                                                                                 |
| ------ | ------------------------------------- | --------- | ------------------------------------------------------------------------------------------------------------------------------------------- |
| GET    | `/api/v1/repos/:owner/:repo/keys`     | CanManage | List deploy keys for a repository                                                                                                           |
| POST   | `/api/v1/repos/:owner/:repo/keys`     | CanManage | Add deploy key (`title`, `public_key`, `read_only`, plus `password` and, with 2FA, `code`; 403 on a wrong confirmation, 429 when throttled) |
| DELETE | `/api/v1/repos/:owner/:repo/keys/:id` | CanManage | Delete a deploy key by ID                                                                                                                   |

Deploy keys authenticate via SSH using the key's MD5 fingerprint. A `read_only` key cannot push; a read-write key can.
Each key is scoped to a single repository.

## Users

| Method | Path                                          | Auth     | Description                                                                                                                                                                                           |
| ------ | --------------------------------------------- | -------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| GET    | `/api/v1/user`                                | Required | The caller's `{id, username}`; 401 without valid credentials; open to tokens with any read scope                                                                                                      |
| POST   | `/api/v1/user/rename`                         | Required | Change the username (`username`, `password` and, with 2FA, `code`); session only; 409 when taken, held or busy, 422 when invalid or unchanged. See [username-rename](./username-rename.md)            |
| POST   | `/api/v1/user/held-names/:name/release`       | Required | Give up a former username at once (`password` and, with 2FA, `code`); session only; 404 when it isn't the caller's                                                                                    |
| POST   | `/api/v1/user/held-names/:name/stop-redirect` | Required | Stop redirecting a former username; it stays held; session only                                                                                                                                       |
| GET    | `/api/v1/users/:username`                     | --       | Get a user's public profile                                                                                                                                                                           |
| GET    | `/api/v1/users/:username/repos`               | --       | List user's repositories                                                                                                                                                                              |
| POST   | `/api/v1/users/:id/pinned-repos/:repoID`      | Required | Pin a repo to the profile; idempotent; 422 past 6 pins; 404 if the repo is not readable by the caller                                                                                                 |
| DELETE | `/api/v1/users/:id/pinned-repos/:repoID`      | Required | Unpin a repo from the profile; no-op if it is not pinned                                                                                                                                              |
| POST   | `/api/v1/users/:username/follow`              | Required | Follow the user; idempotent; 204, or the Follow button for HTMX, plus the follower count or follow summary that the profile page in `HX-Current-URL` shows; 404 for an unknown user, 422 for yourself |
| DELETE | `/api/v1/users/:username/follow`              | Required | Unfollow the user; no-op if not followed; same errors                                                                                                                                                 |

`:id` is a numeric user ID and must be the caller's own (403 otherwise). Both pin endpoints return `{"ok": true}`. The
follow endpoints are closed to access tokens.

A former username answers `301` on `/api/v1/users/:username` and below (`308` for a write) while it redirects.

Public user objects contain only `id`, `username`, `bio`, `avatar_url` and `created_at`. `GET /api/v1/users/:username`
returns one, and `/api/v1/repos/:owner/:repo/stargazers` returns several (JSON only with `HX-Request: true`; otherwise
it renders the stargazers page). Email addresses and notification preferences are never returned. `avatar_url` is the
absolute URL of the uploaded avatar (`<server.base_url>/avatars/...`) when the user has one, and otherwise the picture
stored at Google sign-up, or `""`. `GET /api/v1/orgs/:org` fills `avatar_url` the same way.

## Repositories

| Method | Path                                   | Auth      | Description                                                                                                                                                                                                                                                                                                        |
| ------ | -------------------------------------- | --------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| GET    | `/api/v1/repos/`                       | --        | List the repositories the caller can read; anonymous callers get public ones only                                                                                                                                                                                                                                  |
| POST   | `/api/v1/repos/`                       | Required  | Create a repository (`name`, `description`, `private`, plus the init options below)                                                                                                                                                                                                                                |
| GET    | `/api/v1/repos/:owner/:repo`           | --        | Get repository details                                                                                                                                                                                                                                                                                             |
| POST   | `/api/v1/repos/:owner/:repo/fork`      | Required  | Fork the repository (see [Forks](#forks))                                                                                                                                                                                                                                                                          |
| POST   | `/api/v1/repos/:owner/:repo/transfer`  | IsOwner   | Transfer repo to a user or an org (`new_owner`, plus `password` and, with 2FA, `code`; 403 on a wrong confirmation, 429 when throttled); an org target must be one you own, and a token with targets may name only one of them. Another user must accept first (see [Repository Transfers](#repository-transfers)) |
| DELETE | `/api/v1/repos/:owner/:repo/transfer`  | IsOwner   | Cancel the repo's pending transfer; 204, or 404 when none is pending                                                                                                                                                                                                                                               |
| POST   | `/api/v1/repos/:owner/:repo/restore`   | IsOwner   | Restore a soft-deleted repository; `repo_id` picks one of several with the same name, else the newest                                                                                                                                                                                                              |
| POST   | `/api/v1/repos/:owner/:repo/archive`   | IsOwner   | Archive a repository (`confirm_name` must equal the repository name; 422 otherwise)                                                                                                                                                                                                                                |
| POST   | `/api/v1/repos/:owner/:repo/unarchive` | IsOwner   | Unarchive a repository                                                                                                                                                                                                                                                                                             |
| PATCH  | `/api/v1/repos/:owner/:repo/template`  | IsOwner   | Toggle repository template flag                                                                                                                                                                                                                                                                                    |
| PATCH  | `/api/v1/repos/:owner/:repo`           | CanManage | Edit `description`, `website` and `license`, or `allow_code_navigation` (form fields, see below); 204 with `HX-Refresh`                                                                                                                                                                                            |
| POST   | `/api/v1/repos/:owner/:repo/delete`    | IsOwner   | Soft-delete the repository; `restore` brings it back. Takes `confirm_name` (the repository name, 422 otherwise) and the [confirmation](#confirmed-actions). HTMX: 204 with `HX-Redirect` to `/:owner`; otherwise 303                                                                                               |
| POST   | `/api/v1/repos/from-template`          | Required  | Create a new repo from a template                                                                                                                                                                                                                                                                                  |

Repository creation (here and under `/api/v1/orgs/:org/repos`) accepts optional init options that seed an initial
commit:

- `add_readme` (bool)
- `gitignore` (`Go`, `Node`, `Python`, `Rust`, `Java`, `C++`, `Ruby`)
- `license` (`mit`, `apache-2.0`, `gpl-3.0`, `bsd-3-clause`, `unlicense`)

An unknown template name leaves the repository empty rather than failing the request.

Creating a repository (here, under `/api/v1/orgs/:org/repos`, or from a template) with a name already used in that
namespace returns 422 `a repository with that name already exists` and creates nothing. A directory left on disk without
a repository row counts as used, so a new repository never takes over an earlier holder's data. A fork skips such names
the same way it skips existing repositories. `POST /api/v1/repos/from-template` checks the name with the same rules as
create and returns 422 `invalid repository name: ...` for one it rejects.

`PATCH /api/v1/repos/:owner/:repo` with a `name` form field renames the repository (`CanManage`: owner, org owner or
`admin` collaborator, behind the same confirmation as a transfer). `name` cannot be sent with `description`, `website`,
`license` or `allow_code_navigation`: that is 422. It answers 200 `{"id", "owner", "name", "full_name"}`. The other
statuses:

- 422 for an invalid name, a name ending in `.wiki`, or the name the repo already has
- 409 when the name is taken (a `<name>.wiki` repo, or a directory left on disk, counts) or while a mirror sync is
  running
- 403 for a reader or writer
- the missing-repo 404 for a repo the caller cannot read

What moves with the name, and the redirect from the old path, are in [repo-rename](./repo-rename.md).

A transfer into an organization you own, or into your own account (an org repo you own), happens at once. The response
redirects to the repository's new URL (`HX-Redirect` for HTMX). It is refused with 422, and nothing moves:

- `a repository with that name already exists` when the new owner has one, or a `<name>.git` or `<name>.wiki.git`
  directory is left on disk under it;
- `No user or organization by that name can receive this repository.` when `new_owner` names neither a user nor an org,
  or names a suspended account;
- `transfer failed` when it names an org the requester does not own, or the current owner.

A superadmin in [admin mode](./access-control.md#admin-mode) can transfer any repository, and into any organization at
once.

### Former repository paths

A path that used to belong to a repository (see `repo_aliases`) redirects to the repository's current path, for the web
site and `/api/v1/repos/{owner}/{repo}/...` alike. `GET` and `HEAD` get `301`; any other method gets `308`, so a client
that follows it resends the method and body. An HTMX `GET` gets `204` with `HX-Redirect`. A caller who cannot read the
target gets the missing-repository reply. See [repo-rename](./repo-rename.md#redirects).

## Git LFS

The LFS Batch API and transfer routes are described in [git-lfs](./git-lfs.md#endpoints).

## Repository Imports

| Method | Path                         | Auth     | Description                                                                                                                                                                                                                                                                                                       |
| ------ | ---------------------------- | -------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| POST   | `/api/v1/imports`            | Required | Start importing a Git repository (`clone_url`, `name`, optional `owner`, `description`, `private`, `auth_username` + `auth_token`, `mirror`, `mirror_interval`, `include`, `provider`, `public_confirmed`). Returns `202 {id, status, owner, name, status_url}`                                                   |
| GET    | `/api/v1/imports/:id`        | Required | The import's `status` (`queued`, `running`, `waiting`, `paused`, `done`, `failed`, `cancelled`), `progress`, `error`, `warning` (a done import whose LFS objects couldn't all be fetched) and the report below. 404 for an unknown or expired import, and for anyone but the importer and the repository's admins |
| POST   | `/api/v1/imports/:id/cancel` | Required | Stop the import and keep what arrived. 204, also when it has ended already                                                                                                                                                                                                                                        |
| POST   | `/api/v1/imports/:id/retry`  | Write    | Go on with a `paused`, `cancelled` or incomplete import, with `auth_token` and optional `public_confirmed`. 202 with the import, or 409 when it is running or complete                                                                                                                                            |

`clone_url` must be `http://` or `https://`, at most 2048 bytes, with no query string (422); credentials in it are
refused too (422). `auth_username` and `auth_token` go together (422). `owner` defaults to the caller; another owner
must be an organization the caller owns (403). A name already used under the owner is 422
`a repository with that name already exists`. A sixth import while five are queued, running or waiting is 429. A token
with an `http://` source is 422 unless `import.allow_local_networks` is on. Personal access tokens and OAuth-app tokens
are refused on every `/api/v1/imports` endpoint (403 `insufficient_scope`); use a session. The import's owner is in the
request body, so a token limited to particular repositories or organizations could not be confined to them. `status_url`
in the response is the HTML status page (`/repos/import/{id}`); API clients poll `GET /api/v1/imports/{id}` for JSON.
Imports run in the background; see [repo-import](./repo-import.md).

`include` lists what else to bring from GitHub or GitLab: `issues`, `pulls`, `wiki`, `releases`, `packages` (not from
GitHub Enterprise Server), and from GitHub only `discussions`. It needs `auth_token`, which then goes without
`auth_username`, and can't be combined with `mirror`. `provider` is `github` or `gitlab`, needed for any host but
`github.com` and `gitlab.com`. All of this is 422 when refused. A private source with `private: false` pauses the import
unless `public_confirmed` is `true`.

With `include`, the report has `counts` (`[{kind, done, problems, left_out, total}]`), the first 500 `problems`
(`[{kind, reason, source_url}]`), `total_problems` and `left_out` (`[{kind, reason, count}]`). A `waiting` import has
`resume_at`, the end of the source's rate limit. `total` is how many the source had when the import started, and is left
out when it doesn't say.

`"mirror": true` makes the new repository a pull mirror that keeps syncing from `clone_url`. `mirror_interval` is a Go
duration (`"8h"`), from `mirror.min_interval` to 30 days; it defaults to `mirror.default_interval`. A mirror with
`auth_token` stores the token sealed, and needs `security.secret_key`. All of these are 422 when refused, as is `mirror`
while `mirror.enabled` is off. See [repo-mirrors](./repo-mirrors.md).

## Repository Mirrors

| Method | Path                                     | Auth   | Description                                                                                                                                                                  |
| ------ | ---------------------------------------- | ------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| GET    | `/api/v1/repos/:owner/:repo/mirror`      | Manage | `{remote_url, auth_username, has_token, interval, next_sync_at, last_sync_at, last_success_at, last_error, consecutive_failures}`. Never the token                           |
| PATCH  | `/api/v1/repos/:owner/:repo/mirror`      | Manage | Change any of `remote_url`, `auth_username`, `auth_token`, `interval`; `clear_token: true` removes the token. An empty `auth_token` keeps the stored one. Returns the mirror |
| DELETE | `/api/v1/repos/:owner/:repo/mirror`      | Manage | Stop mirroring: the repository becomes writable and the token is deleted. 204, or 409 while a sync runs                                                                      |
| POST   | `/api/v1/repos/:owner/:repo/mirror/sync` | Write  | Sync now. 202 `{status: "queued"}`, or 409 while mirroring is off or the mirror is archived                                                                                  |

A repository that isn't a mirror is 404. Invalid values are 422, with the same rules as on import. Scoped tokens need
`repo:admin` for every mirror endpoint. A new URL, username or token makes the mirror sync at once; a new interval
counts from the last sync. A pull mirror refuses pushes and every write to its branches, tags and default branch, and
`POST …/pulls` into it is 422.

## Push Mirrors

Any repository can copy its branches and tags to up to 10 remotes. See [repo-mirrors](./repo-mirrors.md#push-mirrors).
These endpoints take a signed-in browser session only: no token scope admits them, so a personal access token, an OAuth
app or `cz` gets `403`.

| Method | Path                                               | Auth   | Description                                                                                                                                                                                       |
| ------ | -------------------------------------------------- | ------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| GET    | `/api/v1/repos/:owner/:repo/push-mirrors`          | Manage | List: `[{id, remote_url, auth_username, has_token, keep_divergent_refs, sync_on_push, interval, next_sync_at, last_sync_at, last_success_at, last_error, consecutive_failures}]`. Never the token |
| POST   | `/api/v1/repos/:owner/:repo/push-mirrors`          | Manage | Add one: `remote_url`, optional `auth_username` + `auth_token`, `keep_divergent_refs` (default false), `sync_on_push` (default true), `interval`. 201 with the mirror; it syncs at once           |
| PATCH  | `/api/v1/repos/:owner/:repo/push-mirrors/:id`      | Manage | Change any of those fields; `clear_token: true` removes the token, an empty `auth_token` keeps it. Returns the mirror                                                                             |
| DELETE | `/api/v1/repos/:owner/:repo/push-mirrors/:id`      | Manage | Remove it and its token. 204. What the remote already holds stays                                                                                                                                 |
| POST   | `/api/v1/repos/:owner/:repo/push-mirrors/:id/sync` | Manage | Sync now. 202 `{status: "queued"}`, or 409 while mirroring is off                                                                                                                                 |

A mirror that doesn't exist is 404. These values are 422:

- a URL that isn't `http(s)`
- a host on a private network (unless `mirror.allow_local_networks`)
- a token without a username
- an interval outside `mirror.min_interval` to 30 days
- an 11th mirror

POST is 409 while `mirror.enabled` is off. `last_error` holds the failure message while `consecutive_failures` is above
0, and otherwise the note a keep-diverged sync leaves (`2 refs diverged: main, v1`).

## Repository Transfers

A transfer to another user moves nothing until they accept it. `POST /api/v1/repos/:owner/:repo/transfer` answers `202`
with the pending transfer. It notifies the recipient (notification type `repo_transfer`, emailed like other
notifications), and lists the transfer on their `/repos/transfers` page. That page also shows the repository's
collaborators, who keep their access if the transfer is accepted. A repository has at most one pending transfer: a new
one replaces it, and so does any move of the repository. A transfer expires after 7 days (`service.RepoTransferTTL`),
and lapses if the requester stops owning the repository.

```json
{
  "id": 12,
  "repo_id": 40,
  "owner": "alice",
  "repo": "tools",
  "description": "",
  "private": true,
  "requester_id": 3,
  "requester": "alice",
  "recipient_id": 9,
  "recipient": "bob",
  "expires_at": "2026-10-08T12:00:00Z",
  "created_at": "2026-10-01T12:00:00Z"
}
```

| Method | Path                                  | Auth     | Description                                                                                                           |
| ------ | ------------------------------------- | -------- | --------------------------------------------------------------------------------------------------------------------- |
| GET    | `/api/v1/user/transfers`              | Required | Transfers offered to you that you can still accept                                                                    |
| POST   | `/api/v1/user/transfers/:id/accept`   | Required | Accept (`repo`: the `owner/repo` you were offered); 200 with the repository, now yours (`HX-Redirect` to it for HTMX) |
| POST   | `/api/v1/user/transfers/:id/decline`  | Required | Decline; 204 (`HX-Refresh` for HTMX)                                                                                  |
| DELETE | `/api/v1/repos/:owner/:repo/transfer` | IsOwner  | Cancel your repository's pending transfer; 204 (`HX-Refresh` for HTMX)                                                |

Accepting or declining a transfer that isn't yours, has ended or has expired returns 404
`repository transfer not found or expired`. Accepting returns 409 when `repo` no longer matches the repository's
`owner/name`. So a repository renamed or moved after you saw it is never accepted under its new name. It also returns
409 when you already have a repository with that name, or a `<name>.git` or `<name>.wiki.git` directory left on disk.
The transfer then stays pending: free the name, then accept again. Those name checks run only on accept, since refusing
the request would tell the requester whether you hold a private repository of that name.

Repository JSON omits `owner_id` for an org repo, whose owner is `org_id`. `created_by`, when present, records who
created the repo and grants no access.

Names ending in `.wiki` (in any case) are reserved, because `<name>.wiki.git` is the wiki of repository `<name>`.
Creating one returns 422 `invalid repository name: names ending in .wiki are reserved for wikis`. A fork of such a
repository gets a `-1` suffix.

A `<name>.wiki` repository created before the reservation still works. While it exists, even soft-deleted:

- `<name>` cannot be created in its namespace (422 `a repository with that name already exists`) or transferred into it
  (409 on accepting the transfer)
- it cannot be transferred into a namespace that holds `<name>`
- an existing `<name>` has no wiki

Deleting a repository moves its directories to `<name>.git.deleted.<unix_ts>` and `<name>.wiki.git.deleted.<unix_ts>`,
with the same second stored in `deleted_at`. Restore and the 30-day purge act only on the copy whose suffix matches the
row, never on another soft-deleted repository of the same name. (A soft-deleted org repo does not hold its name, so
several can exist.) The purge runs five minutes after the server starts, then daily. Restore returns 422
`a repository with that name already exists` while another repository, or a directory left on disk, holds the name. It
returns 500 `restore failed`, and leaves the row deleted, when the row's copy is missing from disk. Deletes made before
wikis moved with their repository left `<name>.wiki.git` in place. The purge removes such a wiki once no repository row,
live or soft-deleted, names it, so the name can be reused.

`POST /api/v1/repos/` returns `422` with the naming rule when `name` isn't a valid repository name. It returns `422`
with a different message when the caller's username predates the owner-name rule and isn't a valid path segment
(`service.ValidateName`).

`allow_code_navigation` in repository JSON says whether [code navigation](./code-navigation.md#turning-it-off) is on for
the repository. `PATCH /api/v1/repos/:owner/:repo` with the form field `allow_code_navigation` (`true` or `false`)
changes it:

- Sent alone, it leaves the description, website and license as they are. With one of those three, the request replaces
  all three, and one that is left out becomes empty.
- `false` stops the reads that are running in the repository and deletes its stored names, as the settings page does.
- `400` when the value isn't a boolean.
- `403` when the caller can't manage the repository.
- `422` when code navigation is off for the instance. Then the request changes nothing.

No token scope admits this `PATCH`, so the request needs a signed-in session.

`POST /api/v1/repos/from-template` takes form fields `template_repo_id` and `name`, and redirects to the new repository.
The template must be a public repository that is marked as a template and isn't archived. A private one is `404`, like a
missing one, and the other two are `422`. A `name` that isn't a valid repository name returns `422` with the naming
rule. The same `422` comes back, with a different message, when the caller's username predates the owner-name rule and
isn't a valid path segment.

## Issues

| Method | Path                                                                 | Auth      | Description                                                                                                   |
| ------ | -------------------------------------------------------------------- | --------- | ------------------------------------------------------------------------------------------------------------- |
| GET    | `/api/v1/repos/:owner/:repo/issues/`                                 | --        | List issues, newest first ([list parameters](#list-parameters))                                               |
| POST   | `/api/v1/repos/:owner/:repo/issues/`                                 | Required  | Create an issue (see [who can](#who-can-contribute))                                                          |
| GET    | `/api/v1/repos/:owner/:repo/issues/:number`                          | --        | Get issue details                                                                                             |
| PATCH  | `/api/v1/repos/:owner/:repo/issues/:number`                          | CanWrite  | Update issue (open/close); a close takes an optional `reason`, `completed` or `not_planned` (see below)       |
| PATCH  | `/api/v1/repos/:owner/:repo/issues/:number/edit`                     | CanWrite  | Save the title and the body together (form `title`, `body`); neither changes when the title is refused        |
| POST   | `/api/v1/repos/:owner/:repo/issues/:number/state`                    | CanWrite  | The composer's Close and Reopen without JavaScript: form `state` and `reason`, answers `303` to `#event-<id>` |
| PATCH  | `/api/v1/repos/:owner/:repo/issues/:number/pin`                      | CanManage | Pin or unpin an issue                                                                                         |
| PATCH  | `/api/v1/repos/:owner/:repo/issues/:number/lock`                     | CanManage | Lock or unlock an issue                                                                                       |
| GET    | `/api/v1/repos/:owner/:repo/issues/:number/comments`                 | --        | List comments                                                                                                 |
| POST   | `/api/v1/repos/:owner/:repo/issues/:number/comments`                 | Required  | Add a comment (JSON `body`; HTMX sends a form field; a plain form post answers `303` to `#comment-<id>`)      |
| PATCH  | `/api/v1/repos/:owner/:repo/issues/:number/comments/:id`             | Required  | Edit a comment body (author only)                                                                             |
| DELETE | `/api/v1/repos/:owner/:repo/issues/:number/comments/:id`             | Required  | Delete a comment (author or repo writer)                                                                      |
| POST   | `/api/v1/repos/:owner/:repo/issues/:number/priority`                 | CanWrite  | Set `priority` (`P0`, `P1`, `P2`, `P3`; empty or `none` clears it); 400 for anything else                     |
| POST   | `/api/v1/repos/:owner/:repo/issues/:number/linked-pulls/:pullNumber` | CanWrite  | Link a pull request to the issue; 404 when either does not exist                                              |
| DELETE | `/api/v1/repos/:owner/:repo/issues/:number/linked-pulls/:pullNumber` | CanWrite  | Unlink it                                                                                                     |

An issue's JSON carries `close_reason` while it is closed. It is the `reason` the close gave, or `completed` when it
gave none (a closing keyword, a bulk close, a `PATCH` without `reason`). Reopening removes the field. The
[`issues` webhook](./webhooks.md) carries it too.

### Deleted items

An issue, pull request or discussion can be [deleted](./deleting.md) in the browser, not through the API. Every route
that names it then answers `410` with `{"error":"issue was deleted"}`, or with `pull request` or `discussion`. If it was
private, only administrators get the `410`. Everybody else gets the `404` of a number never used.

### Who can contribute

A repository can limit who opens issues and pull requests, starts discussions, and comments or reacts, and can ban an
account ([contributions](./contributions.md)). A reader it refuses gets `403` with the reason as `error`, such as
`Only people with write access can open issues here.` or `You can't contribute to this repository.` The settings
themselves have no JSON API.

## List parameters

The issue and pull request lists, and the branch, tag and commit lists under [Reading code](#reading-code), share these
query parameters. Each answers a JSON array.

| Parameter  | Default | Meaning                                                                                                 |
| ---------- | ------- | ------------------------------------------------------------------------------------------------------- |
| `state`    | `all`   | Issues: `open`, `closed` or `all`. Pull requests: `open` (drafts included), `closed`, `merged` or `all` |
| `page`     | `1`     | 1-based page number                                                                                     |
| `per_page` | `30`    | Items per page, at most `100`; a larger value is capped to 100                                          |

A `page`, `per_page` or `state` that isn't one of the values above is `400`. A page past the end is `200` with `[]`. A
missing repository, and a private one the caller can't read, are both `404`. A failure inside the server is `500`.

`Link` carries `rel="first"`, `"prev"`, `"next"` and `"last"` as paths with the same query, and `X-Total-Count` is the
number of items across all pages. The commit list can't count cheaply, so it sends `next` while more commits follow and
no `last` or `X-Total-Count`. A caller that sends no parameters gets the same order as before, now one page of 30
instead of the first 500.

## Labels

| Method | Path                                                        | Auth     | Description                                                              |
| ------ | ----------------------------------------------------------- | -------- | ------------------------------------------------------------------------ |
| GET    | `/api/v1/repos/:owner/:repo/labels/`                        | --       | List all labels for a repository                                         |
| POST   | `/api/v1/repos/:owner/:repo/labels/`                        | CanWrite | Create label (`name`, `color`, `description`); 422 if the name is in use |
| DELETE | `/api/v1/repos/:owner/:repo/labels/:id`                     | CanWrite | Delete label by ID                                                       |
| POST   | `/api/v1/repos/:owner/:repo/issues/:number/labels/:labelID` | CanWrite | Add label to issue (HTMX-aware)                                          |
| DELETE | `/api/v1/repos/:owner/:repo/issues/:number/labels/:labelID` | CanWrite | Remove label from issue (HTMX-aware)                                     |
| POST   | `/api/v1/repos/:owner/:repo/pulls/:number/labels/:labelID`  | CanWrite | Add label to pull request (HTMX-aware)                                   |
| DELETE | `/api/v1/repos/:owner/:repo/pulls/:number/labels/:labelID`  | CanWrite | Remove label from pull request (HTMX-aware)                              |

## Assignees

| Method | Path                                                             | Auth     | Description                                                   |
| ------ | ---------------------------------------------------------------- | -------- | ------------------------------------------------------------- |
| POST   | `/api/v1/repos/:owner/:repo/issues/:number/assignees`            | CanWrite | Add assignee to issue (`username` in body; HTMX-aware)        |
| DELETE | `/api/v1/repos/:owner/:repo/issues/:number/assignees?username=X` | CanWrite | Remove assignee from issue (HTMX-aware)                       |
| POST   | `/api/v1/repos/:owner/:repo/pulls/:number/assignees`             | CanWrite | Add assignee to pull request (`username` in body; HTMX-aware) |
| DELETE | `/api/v1/repos/:owner/:repo/pulls/:number/assignees?username=X`  | CanWrite | Remove assignee from pull request (HTMX-aware)                |

## Stars

| Method | Path                                    | Auth     | Description                           |
| ------ | --------------------------------------- | -------- | ------------------------------------- |
| POST   | `/api/v1/repos/:owner/:repo/star`       | Required | Star a repository (HTMX-aware)        |
| DELETE | `/api/v1/repos/:owner/:repo/star`       | Required | Unstar a repository (HTMX-aware)      |
| GET    | `/api/v1/repos/:owner/:repo/stargazers` | --       | List users who starred the repository |

An HTMX unstar carrying `?return=/stars?…` (the Unstar button on `/stars`) answers with that page's list, re-rendered
for the same search, sort and page. It also swaps the account subnav out of band with the new count, and shows an
"Unstarred owner/repo" toast. When the unstar empties the last page, the list shows the page before it and
`HX-Replace-Url` moves the address there. If the list can't be reloaded, the star is still gone and the answer is a 500
error toast. Without `return`, the HTMX response is the repository page's star button.

A user's star lists and counts leave out private repositories and those in the trash. These are the profile Stars tab,
`/stars` and its chips, and the subnav count.

## Watching

| Method | Path                               | Auth     | Description                       |
| ------ | ---------------------------------- | -------- | --------------------------------- |
| PUT    | `/api/v1/repos/:owner/:repo/watch` | Required | Watch a repository (HTMX-aware)   |
| DELETE | `/api/v1/repos/:owner/:repo/watch` | Required | Unwatch a repository (HTMX-aware) |
| GET    | `/api/v1/repos/:owner/:repo/watch` | Optional | Get watch button state            |

### Thread subscriptions

| Method | Path                                                          | Auth     | Description                                      |
| ------ | ------------------------------------------------------------- | -------- | ------------------------------------------------ |
| PUT    | `/api/v1/repos/:owner/:repo/issues/:number/subscription`      | Required | Subscribe to or mute an issue (HTMX-aware)       |
| PUT    | `/api/v1/repos/:owner/:repo/pulls/:number/subscription`       | Required | Subscribe to or mute a pull request (HTMX-aware) |
| PUT    | `/api/v1/repos/:owner/:repo/discussions/:number/subscription` | Required | Subscribe to or mute a discussion (HTMX-aware)   |

Body: `{"state": "subscribed" | "muted"}`, or the same `state` as a form field. `subscribed` writes a `manual` row,
which replaces any mute; `muted` writes a mute even when the user only watches the repo. The repo watch is never
changed. HTMX requests get the re-rendered sidebar Notifications section; others get `{"state", "reason"}`. Errors: 401
anonymous, 404 repo the caller can't read or missing thread, 422 any other `state`.

## Forks

| Method | Path                              | Auth     | Description                    |
| ------ | --------------------------------- | -------- | ------------------------------ |
| POST   | `/api/v1/repos/:owner/:repo/fork` | Required | Fork the repository; see below |

The body is optional JSON (`Content-Type: application/json`); any other body forks with the defaults.

| Field                 | Default           | Meaning                                                                  |
| --------------------- | ----------------- | ------------------------------------------------------------------------ |
| `owner`               | the caller        | The caller's username or an organization they own                        |
| `name`                | the source's name | With no name, a taken one gets `-1`, `-2`, …; a named fork fails instead |
| `description`         | the source's      | `""` clears it                                                           |
| `default_branch_only` | `false`           | Copy only the default branch; tags are always copied                     |

A fork keeps the source's visibility. Malformed JSON is a 400 `invalid request body`, and a source the caller can't read
is a 404. A fork can't land in the account or organization that owns the source (422
`a repository can't be forked into the account or organization that owns it`). An organization the caller doesn't own is
a 403 (`you can fork only into your account or an organization you own`). A taken or invalid name is a 422, as for
create.

With `default_branch_only`, the fork's HEAD points at the copied branch. A source whose default branch setting names no
branch is a 422 `the default branch doesn't exist, so it can't be the only branch copied`, and nothing is created. A
source with no commits forks fine.

A JSON request gets 201 `{"owner", "name", "url"}`. Other requests are redirected to the fork, or get `HX-Redirect` from
htmx. A token limited to targets must name the source repository, or the organization that owns it, because the path is
checked against its targets first. It may then fork only into an organization among its targets; any other destination,
the caller's own account included, gets 403 `this token isn't allowed for that repository or organization`.

## Pull Requests

| Method | Path                                                                     | Auth     | Description                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| ------ | ------------------------------------------------------------------------ | -------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| GET    | `/api/v1/repos/:owner/:repo/pulls/`                                      | --       | List pull requests, highest number first ([list parameters](#list-parameters))                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                |
| POST   | `/api/v1/repos/:owner/:repo/pulls/`                                      | Required | Create a pull request (see [who can](#who-can-contribute)) (`head_branch`, `base_branch`, `title`, optional `body`, `is_draft` and `head_repo`, the `owner/name` of a repository in the same fork network that holds `head_branch`; needs `CanWrite` on it; `422` outside the network, when either name isn't an existing branch's short name, or when `head_branch` has no commit `base_branch` lacks)                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| GET    | `/api/v1/repos/:owner/:repo/pulls/:number`                               | --       | Get PR details (`head_repo` is `owner/name` when the head is in another repository; `head_repo_hidden: true` replaces it when the viewer can't read that repository; `allow_maintainer_edits` is there for a pull request from a fork, and only for its author, people who can manage the fork and people who can write to the base)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| PATCH  | `/api/v1/repos/:owner/:repo/pulls/:number`                               | CanWrite | Update PR state. `state=merged` merges using `merge_strategy` (`ff` default, `merge`, `squash` or `rebase`; `422` when the repository's settings disallow it), with an optional `merge_title` and `merge_message` for the commit of a `merge` or `squash` (a blank title keeps the default message; `rebase` keeps each commit's own message). A pull request in a Stack merges every one below it too, or none, and the response lists them in `merged_pulls`, lowest first. On a branch with a [merge queue](#merge-queue) it is `422`, and the message names the route to use. A merge that shows [private commits](#private-branches) to more people is `409` until it is sent with `publish_private=true`; `state=closed` closes without merging; `state=open` reopens, or answers `409` when a private branch with another invite list has taken the head or base name. |
| POST   | `/api/v1/repos/:owner/:repo/pulls/:number/linked-issues/:issueNumber`    | CanWrite | Link an issue the pull request closes; 404 when either does not exist                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| DELETE | `/api/v1/repos/:owner/:repo/pulls/:number/linked-issues/:issueNumber`    | CanWrite | Unlink it                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| POST   | `/api/v1/repos/:owner/:repo/pulls/:number/reviewers`                     | CanWrite | Request a review from `username` (form), or from the team `team` (its slug, form) of the repository's organization; 400 when both are missing or the user is unknown, 403 when that user cannot read the repository, 422 when the team has no write access to it; 204                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| DELETE | `/api/v1/repos/:owner/:repo/pulls/:number/reviewers?username=X`          | CanWrite | Withdraw the request, or a team's with `?team=slug`; 204                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| POST   | `/api/v1/repos/:owner/:repo/pulls/:number/comments`                      | Required | Comment on the conversation (JSON `body`; an HTMX request sends it as a form field, and a plain form post answers `303` to `#comment-<id>` on the pull request page); `parent_id` (JSON or form) replies to that comment, and `resolve` (JSON or form) also resolves the conversation, with the permissions of the resolve endpoint. 400 for a blank body, 404 when `parent_id` is not a comment on this pull request, 422 for `resolve` without `parent_id`                                                                                                                                                                                                                                                                                                                                                                                                                  |
| PATCH  | `/api/v1/repos/:owner/:repo/pulls/:number/comments/:commentID`           | Required | Edit a comment body (author only)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| DELETE | `/api/v1/repos/:owner/:repo/pulls/:number/comments/:commentID`           | Required | Delete a comment (author or repo writer); one with replies stays as a deleted comment above them; 422 for a review summary                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| POST   | `/api/v1/repos/:owner/:repo/pulls/:number/comments/:commentID/resolve`   | Required | Resolve the conversation this comment starts (its author, the pull request's author or a writer; any PR state); returns the comment; 422 for a reply                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| POST   | `/api/v1/repos/:owner/:repo/pulls/:number/comments/:commentID/unresolve` | Required | Reopen it; same permissions                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   |

`private` is `true` for a pull request on a [private branch](#private-branches).

`allow_maintainer_edits` turns [edits by maintainers](./pr-merge.md#edits-by-maintainers) on or off. The create route
takes it with the other fields, and `PATCH` takes it alone. Turning it on needs the right to manage the fork, and
`repo:write` on a token. The author can turn it off without either. The answer is `403` without that right. It is `422`
for a pull request that isn't from a fork or is from the fork's default branch, and for a `PATCH` with another field.

A reply carries `parent_id`, the ID of the comment its conversation starts with. Replying to a reply joins the same
conversation, so the ID returned can differ from the one sent. `deleted_at` marks a deleted comment that still has
replies; `PATCH` and `DELETE` on it answer 404. `review_id` and `review_state` mark the summary of a review, with the
verdict it was submitted with. `resolved_by_id`, `resolved_by_name` and `resolved_at` are set on the first comment of a
resolved conversation, and absent otherwise.

### Merging the commits you looked at

`state=merged` takes two optional fields that name the commits you looked at. When one of them isn't a head any more,
the answer is `409` and nothing merges. Without them, the merge takes the heads as they are.

- `head_sha`: the head of the pull request.
- `stack_head_shas`: the heads of the pull requests below it in its [Stack](#stacks), lowest first, as an array. An
  empty array says that nothing below it may merge. With `head_sha` alone, those below merge at their current heads.

## Stacks

A Stack is a chain of open pull requests in one repository, each based on the head branch of the one below. A new pull
request joins a Stack by itself when its author has write access and its base is the head branch of the Stack's top. The
one below can also be a single open pull request. The new one stays out when that head branch is the default branch or a
protected one; `POST …/stacks` still links them.

| Method | Path                                                       | Auth     | Description                                                                                                                                                                                                                                                                                           |
| ------ | ---------------------------------------------------------- | -------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| GET    | `/api/v1/repos/:owner/:repo/pulls/:number/stack`           | Optional | The Stack this pull request is in; `404` when it is in none                                                                                                                                                                                                                                           |
| POST   | `/api/v1/repos/:owner/:repo/stacks`                        | CanWrite | Create a Stack from `{"pulls": [12, 13, 14]}`, lowest first, or extend one at the top by listing its members and then the new ones. `201` when created, `200` when extended or unchanged, `422` naming the first pull request that breaks the chain, `409` when the Stack changed meanwhile           |
| POST   | `/api/v1/repos/:owner/:repo/pulls/:number/restack`         | CanWrite | Replay this pull request's own commits onto the tip of the one below it, then restack each one above. Answers `{"head_sha"}`; `409` when already up to date, for the lowest one, or when the branch moved meanwhile, `422` with the reason when it can't; 204 for HTMX. Needs `repo:write` on a token |
| POST   | `/api/v1/repos/:owner/:repo/pulls/:number/restack/resolve` | CanWrite | Settle the conflicts of a pull request that needs a restack: see [below](#resolving-a-restack). Needs `repo:write` on a token                                                                                                                                                                         |

The first two answer `{"id", "members"}`, lowest first. A member has `number`, `title`, `state`, `draft`, `head`,
`base`, `needs_restack` and `restack_reason`.

#### Resolving a restack

```json
{
  "base_sha": "…",
  "from_sha": "…",
  "head_sha": "…",
  "commits": [{ "sha": "…", "resolutions": [{ "path": "a.go", "choice": "content", "content": "…" }] }],
  "apply": false
}
```

`base_sha` is the base branch's tip, `from_sha` the commit the pull request's own commits start after and `head_sha` its
head. `commits` holds an answer for each conflicting commit so far. A `choice` is `head` (the commit), `base`, `delete`
or `content`, as for `resolve-conflicts`. Without `apply` nothing is written and the answer is `{"commits", "current"}`.
`commits` has each commit's `state`. `current` is the index of the next one to answer with its `files`, or `-1` when
none is left. `blocked` says why that commit can't be resolved here. With `apply` the branch moves, the ones above are
restacked, and the answer is `{"head_sha"}`. The answer is `409` when a branch moved or no restack is needed. It is
`422` when a rule refuses, the answers don't fit the conflicts, a secret is found, or no commit would be left.

## PR Reviews

| Method | Path                                                                 | Auth      | Description                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| ------ | -------------------------------------------------------------------- | --------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| GET    | `/api/v1/repos/:owner/:repo/pulls/:number/reviews`                   | Optional  | List all reviews for a pull request                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| POST   | `/api/v1/repos/:owner/:repo/pulls/:number/reviews/:reviewID/dismiss` | CanManage | Dismiss a reviewer's standing request for changes (`reason`, required, at most 500 characters); the review becomes `dismissed` and stops blocking the merge. `409` when it is not a standing request for changes, `404` when the review belongs to another pull request; audited as `pull.review.dismiss`; 204 for HTMX                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| POST   | `/api/v1/repos/:owner/:repo/pulls/:number/update-branch`             | CanWrite  | Merge the base branch into the head branch as a commit by the caller; `409` when head already has everything on base or moved meanwhile, `422` on a conflict; 204 for HTMX. For a pull request from a fork, `422` unless it [allows edits by maintainers](./pr-merge.md#edits-by-maintainers)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           |
| POST   | `/api/v1/repos/:owner/:repo/pulls/:number/resolve-conflicts`         | CanWrite  | Merge the base branch into the head branch as one commit that settles every conflict. Body `{base_sha, head_sha, message, resolutions: [{path, choice: head\|base\|delete\|content, content}]}`, one resolution per conflicting path (`content` only for a text file, up to 1 MiB; `delete` only when one side deleted it). `409` when either tip moved since the page read it, `422` for a fork pull request, a closed one, a path set that is not the conflict set, or a conflict the browser cannot express; 200 `{head_sha}`, 204 for HTMX. Allowed on a draft. Needs `repo:write` on a token                                                                                                                                                                                                                       |
| DELETE | `/api/v1/repos/:owner/:repo/pulls/:number/head-branch`               | CanWrite  | Delete the head branch of a merged pull request whose head is in the same repository; `422` for a protected, default or base branch, or one another open pull request uses; `409` if it moved meanwhile; 204 for HTMX                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| POST   | `/api/v1/repos/:owner/:repo/pulls/:number/head-branch`               | CanWrite  | Recreate that branch at the commit the pull request merged (`201`); `422` when the commit was not recorded; 204 for HTMX                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                |
| POST   | `/api/v1/repos/:owner/:repo/pulls/:number/reviews`                   | CanWrite  | Submit or update a review (`state` of `approved`, `changes_requested` or `commented`, `body`, required unless approving, and `head_sha`, the head commit the reviewer saw, defaulting to the current head; see [stale approvals](./pr-merge.md)); upserts per reviewer, but a `commented` review never replaces the reviewer's standing verdict (its non-empty `body` only becomes a comment); a non-empty `body` is also added to the conversation as a comment with `review_id` and `review_state`; it also publishes the caller's pending line comments, and then a `commented` review needs no `body`; a closed or merged pull request takes only `commented`; the PR author may only submit `commented`; `state=changes_requested` blocks all merge buttons until the reviewer changes it or deletes their account |

Valid `state` values: `approved`, `changes_requested`, `commented`, `requested`, `dismissed`. A `requested` entry is a
review request that has not been answered yet; it was `pending` before migration 148.

## PR Line Comments

| Method | Path                                                                    | Auth     | Description                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  |
| ------ | ----------------------------------------------------------------------- | -------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| DELETE | `/api/v1/repos/:owner/:repo/pulls/:number/reviews/pending`              | Required | Discard the caller's pending review with its comments; `204`                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| GET    | `/api/v1/repos/:owner/:repo/pulls/:number/line_comments`                | Optional | List the line comments the caller may see: published ones plus their own pending ones (`pending_review_id` set)                                                                                                                                                                                                                                                                                                                                                                                              |
| POST   | `/api/v1/repos/:owner/:repo/pulls/:number/line_comments`                | Required | Create a line comment: `thread_id` and `body` to reply, or `path`, `line`, `body`, `diff_side` to start a thread, plus `start_line` for a comment on several lines (`line` is the last); `422` unless the pull request is open and `body` is not blank; `pending=true` adds it to the caller's pending review (`403` without write access, `422` on a draft); `resolve=true` with `thread_id` also resolves the thread, under the rule of the resolve endpoint (`422` with `pending` or without `thread_id`) |
| GET    | `/api/v1/repos/:owner/:repo/pulls/:number/line_comments/form`           | Required | Returns inline comment form HTML fragment (`?path=...&line=N`, optional `start_line=M`)                                                                                                                                                                                                                                                                                                                                                                                                                      |
| PATCH  | `/api/v1/repos/:owner/:repo/pulls/:number/line_comments/:id`            | Required | Edit a line comment body (author only)                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| DELETE | `/api/v1/repos/:owner/:repo/pulls/:number/line_comments/:id`            | Required | Delete a line comment (author or repo writer only)                                                                                                                                                                                                                                                                                                                                                                                                                                                           |
| POST   | `/api/v1/repos/:owner/:repo/pulls/:number/line_comments/:id/apply`      | CanWrite | Apply a code review suggestion; `409` if already applied                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| POST   | `/api/v1/repos/:owner/:repo/pulls/:number/suggestions/apply`            | CanWrite | Apply several suggestions in one commit (`ids`, at most 50); all or none. Needs `repo:write` on a token                                                                                                                                                                                                                                                                                                                                                                                                      |
| POST   | `/api/v1/repos/:owner/:repo/pulls/:number/review_threads/:id/resolve`   | Required | Resolve a thread (its starter, the pull request's author or a writer; any PR state); returns the thread                                                                                                                                                                                                                                                                                                                                                                                                      |
| POST   | `/api/v1/repos/:owner/:repo/pulls/:number/review_threads/:id/unresolve` | Required | Reopen a resolved thread; same permissions                                                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| POST   | `/api/v1/repos/:owner/:repo/pulls/:number/visit?at=`                    | Required | Record the caller's first visit; later ones change nothing. `at` is a Unix time in microseconds; any signed-in reader, in any PR state                                                                                                                                                                                                                                                                                                                                                                       |
| POST   | `/api/v1/repos/:owner/:repo/pulls/:number/comments/:id/seen?at=`        | Required | Mark the conversation that comment `id` starts as seen up to `at`; `404` for a reply                                                                                                                                                                                                                                                                                                                                                                                                                         |
| POST   | `/api/v1/repos/:owner/:repo/pulls/:number/review_threads/:id/seen?at=`  | Required | Mark a review thread as seen up to `at`                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| PUT    | `/api/v1/repos/:owner/:repo/pulls/:number/viewed_files`                 | Required | Mark a file viewed: `path` and `blob`, the blob the page rendered; `422` for a blob that is not a git object ID; any signed-in reader, in any PR state                                                                                                                                                                                                                                                                                                                                                       |
| DELETE | `/api/v1/repos/:owner/:repo/pulls/:number/viewed_files`                 | Required | Remove the caller's viewed mark on `path`                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |

When `diff_side` is `right` (the default, and what the Files tab posts), `line` is a line number in the head branch's
version of `path`. Applying a suggestion replaces that line. When it is `left`, `line` is a line number in the base side
of the Files tab's diff. That is the version of `path` at the branches' merge base, and applying returns `422`. Any
other `diff_side` is rejected with `422`.

Every comment carries `thread_id`, and `path`, `diff_side` and `line` are its thread's. A `thread_id` in a create
request replies to that thread (which must be on this pull request) and the position fields are ignored. Resolving
returns the thread: `id`, `pull_id`, `repo_id`, `path`, `diff_side`, `line`, `started_by_id`, `started_by_name`,
`outdated_at`, `resolved_by_id`, `resolved_by_name`, `resolved_at`, `created_at`. `outdated_at` is absent unless the
thread is outdated, and the `resolved_*` fields are absent while it is unresolved. Deleting a comment keeps its thread's
other comments and removes the thread with its last one.

The viewed endpoints take `path` and `blob` as JSON, a form body or, for HTMX, the query string. `DELETE` needs only
`path`. They answer `{path, blob, viewed}`, or `204` to an HTMX request. They need only read access to the repository.
Marking changes nothing in it, so archived repositories, mirrors and closed or merged pull requests accept it.

The Files tab shows each side's comments as a thread of their own, under the row that displays the line. A `right`
thread is under the added or context line with that head-file number. A `left` thread is under the deleted or context
line with that base-file number. A comment on a line outside the diff's hunks doesn't show there.

Applying a suggestion, merging a PR, and editing the wiki return `409` when a push moved the branch while the change was
being committed. The push is kept, and the client should reload and retry (see [pr-merge](./pr-merge.md#merge-flow)).

## Reactions

| Method | Path                                                | Auth     | Description                          |
| ------ | --------------------------------------------------- | -------- | ------------------------------------ |
| GET    | `/api/v1/repos/:owner/:repo/comments/:id/reactions` | Optional | List reactions on a comment          |
| POST   | `/api/v1/repos/:owner/:repo/comments/:id/reactions` | Required | Toggle a reaction emoji on a comment |

## Branch Protections

| Method | Path                                                  | Auth      | Description                                                                                                                                                                                                                         |
| ------ | ----------------------------------------------------- | --------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| GET    | `/api/v1/repos/:owner/:repo/branches/protections`     | CanManage | List all branch protection rules for the repository                                                                                                                                                                                 |
| POST   | `/api/v1/repos/:owner/:repo/branches/protections`     | CanManage | Create a rule (`pattern`, `require_review_count`, `require_status_checks[]`, `block_force_push`, `require_pull_request`, `ignore_stale_approvals`, default `true`, plus the fields below); a malformed glob such as `[` returns 422 |
| PATCH  | `/api/v1/repos/:owner/:repo/branches/protections/:id` | CanManage | Update an existing rule (same fields as POST; a field left out is reset, so `require_pull_request` turns off, except `pattern`, `ignore_stale_approvals` and the fields below, which a request without them keeps)                  |
| DELETE | `/api/v1/repos/:owner/:repo/branches/protections/:id` | CanManage | Delete a protection rule                                                                                                                                                                                                            |

`require_pull_request` (default `false`) refuses every direct update of a matching branch, with no bypass for admins
unless the rule sets `allow_admin_bypass`. A direct update is:

- a push (create, update or delete)
- a branch create or delete through the API
- a file created, edited, renamed or deleted from the browser

Changes reach the branch only by merging a pull request. The refusal is
`422 pull request required by branch protection: rule "<pattern>"`; over git it is the per-ref status of the push
([git-transport](./git-transport.md#concurrent-ref-updates)).

More form fields work on create and update. An update that leaves one out keeps it.

- `require_resolved_threads`, `require_signed_commits`, `require_code_owner_review` and `allow_admin_bypass` are each
  `true` or `false`, by default `false`.
- `merge_queue` (default `false`) gives each matching branch a [merge queue](./merge-queue.md). It needs at least one
  name in `require_status_checks`, or the answer is `422`.
- `merge_queue_builds` is how many entries are tested at once: 1 to 10, by default 3. `merge_queue_timeout_minutes` is
  the time limit: 5 to 1440, by default 60.
- `push_allowlist` and `merge_allowlist` hold usernames and `org/team-slug` names of the repository's organization,
  separated by commas, spaces or newlines. An empty value clears the list. A name that is no user or team returns 422
  `unknown user or team: "<name>"`.

The JSON of a rule carries the flags and the lists as `push_allowlist` and `merge_allowlist`, arrays of `{name, team}`.
Saving a non-empty list sets `restrict_pushes` or `restrict_merges`, which the rule's JSON returns. Saving it empty
clears the flag, which means anyone with write access. While the flag is set, deleting every listed user or team leaves
the action to admin bypass alone. See [pr-merge](./pr-merge.md#the-pr-pages-merge-box) for what each rule refuses on
merge and [git-transport](./git-transport.md#concurrent-ref-updates) on push.

## Tag Protections

| Method | Path                                             | Auth      | Description                                       |
| ------ | ------------------------------------------------ | --------- | ------------------------------------------------- |
| GET    | `/api/v1/repos/:owner/:repo/tag-protections`     | CanManage | List the tag rules, in the order they are matched |
| POST   | `/api/v1/repos/:owner/:repo/tag-protections`     | CanManage | Create a rule; `201` with the rule                |
| PATCH  | `/api/v1/repos/:owner/:repo/tag-protections/:id` | CanManage | Update a rule; a field left out keeps its value   |
| DELETE | `/api/v1/repos/:owner/:repo/tag-protections/:id` | CanManage | Delete a rule; `204`                              |

Form fields:

- `pattern` (required, unique in the repository)
- `restrict_creation`, `allow_workflows` and `allow_admin_bypass` (`true` or `false`, default `false`)
- `create_allowlist` and `move_allowlist`, names as in `push_allowlist` above

With `restrict_creation` off anyone with write access creates matching tags. An empty `move_allowlist` means nobody
moves or deletes one, and `allow_move=false` empties it. A bad pattern, a pattern already used or an unknown name is
`422`. The JSON carries the same names, the lists as arrays of `{name, team}`. See
[repo-rules](./repo-rules.md#tag-rules).

## Push Rules

| Method | Path                                    | Auth      | Description                                                                            |
| ------ | --------------------------------------- | --------- | -------------------------------------------------------------------------------------- |
| GET    | `/api/v1/repos/:owner/:repo/push-rules` | CanManage | The repository's push rules; all off, with `updated_at` null, until they are first set |
| PUT    | `/api/v1/repos/:owner/:repo/push-rules` | CanManage | Change them; a field left out keeps its value                                          |

Form fields:

- `max_file_mb` (a number of MB, up to 2048; empty or 0 is no limit)
- `protected_paths` (one glob per line)
- `allowlist` (who may change them, names as above)
- `commit_message_pattern` (a Go regular expression, empty for any message)
- `allow_admin_bypass`

A value that can't be saved is `422`. The answer is
`{max_file_bytes, protected_paths, allowlist, commit_message_pattern, allow_admin_bypass, updated_at}`, with the size in
bytes. See [repo-rules](./repo-rules.md#push-rules).

A write that a rule refuses, on any route that commits, merges or makes a branch or tag, is `422` with the refusal.

## Reading code

JSON reads over a repository's git data. Each needs read access: a private repository the caller can't read is `404`,
like a missing one. A token needs `repo:read`, `repo:write`, `issues:write` or `pulls:write`. A repository with no
commits answers `404` `repository is empty` on every endpoint that resolves a ref, and `[]` on the branch and tag lists.
An unknown ref or path is `404`. `{ref}`, `{branch}` and a path may contain `/`.

| Method | Path                                               | Auth     | Description                                                                                                                                                                                                                        |
| ------ | -------------------------------------------------- | -------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| GET    | `/api/v1/repos/:owner/:repo/branches`              | Optional | List branches by name: `{name, sha, default, protected}`. `sha` is the full commit SHA; `protected` is whether a [branch protection rule](#branch-protections) matches. A private branch adds `private: true` and `invite_list_id` |
| GET    | `/api/v1/repos/:owner/:repo/branches/:branch`      | Optional | One branch, same shape. A branch named `protections` or starting with `protections/` is shadowed by the rules endpoints                                                                                                            |
| GET    | `/api/v1/repos/:owner/:repo/tags`                  | Optional | List tags by name: `{name, sha}`, where `sha` is the tagged commit, peeled through an annotated tag                                                                                                                                |
| GET    | `/api/v1/repos/:owner/:repo/commits`               | Optional | Commit log, newest committer date first. `sha` is a branch, tag or full SHA (default: the default branch); `path` keeps commits that touch a file or directory                                                                     |
| GET    | `/api/v1/repos/:owner/:repo/commits/:ref`          | Optional | One commit with `additions`, `deletions` and `files` (`filename`, `previous_filename`, `status`, `additions`, `deletions`, `binary`; no patch). `:ref` is a branch, tag or full SHA                                                |
| GET    | `/api/v1/repos/:owner/:repo/contents/*path`        | Optional | A file or directory at `?ref=` (default: the default branch); `/contents` is the root. See below                                                                                                                                   |
| GET    | `/api/v1/repos/:owner/:repo/compare/:base...:head` | Optional | What a pull request from `head` into `base` would hold. See below                                                                                                                                                                  |

A commit is `{sha, message, author, committer, parents}`, where `message` is the whole message and `author` and
`committer` are `{name, email, date}`.

`/commits` pages with `page` and `per_page` like the other lists. Each page walks the log from the start, so a deep page
costs as much as every page before it. On a history without merges, you can pass the last `sha` of one page as `?sha=`
for the next, and drop its first commit, which repeats. That reads the log at constant cost per page. Across merges that
cursor skips older commits from the merged side, which aren't ancestors of it, so page there.

A commit's patch and diff (`/{owner}/{repo}/commit/{sha}.patch` and `.diff`, see
[code-browser](./code-browser.md#commit-patches)) and the source archive (`/{owner}/{repo}/archive/{ref}`) are browser
routes, not API. No token scope admits them, so a personal access token or OAuth-app token gets `403`
`insufficient_scope`. A session reads them, and so does an anonymous request to a public repository.

`/contents` answers one of these:

- a file: `{type, name, path, ref, sha, size, encoding: "base64", content}`
- a directory: `{type: "dir", name, path, ref, sha, entries: [{type, name, path, sha, size}]}`, directories first, then
  by name
- a submodule: `{type: "submodule", sha}` with no content

`type` is `file`, `symlink`, `dir` or `submodule`. For a symlink, `content` is the link target. A file over 1 MiB is
answered `200` with its metadata only. `content` is then empty, `encoding` is `"none"` and `download_url` is its raw URL
(the raw view serves files up to 25 MiB).

`/compare/:base...:head` answers
`{status, ahead_by, behind_by, base_sha, head_sha, merge_base_sha, total_commits, commits, total_files, additions, deletions, files}`.
`status` is `identical`, `ahead`, `behind` or `diverged`. `commits` are the commits `head` has that `base` lacks, newest
first, at most 250. `files` is the diff from the merge base, at most 300 entries. The totals count all of them. A
missing `...` is `400`. Here and on `/commits/:ref`, a file [too large to compare](./code-browser.md#large-diffs) has
`too_large: true` and is in no count. The answer then has `too_large: true` too, as its totals are too low. Both are
left out otherwise. A diff too large to count is `422`. `generated: true` says that
[`.gitattributes`](./code-browser.md#gitattributes) marks the file as `linguist-generated`, and it is left out
otherwise.

`:head` is a branch of the repository, or `owner/name:branch` of a repository in its fork network that the caller can
read. `owner/name:` alone is that repository's default branch. The fork is read where it is and nothing is copied. A
head repository that doesn't exist or can't be read is the same `404`, and a readable repository outside the network is
`422`. `repo:read` is enough on a token.

There is no JSON search endpoint: `/search` and `/search/code` render pages with their own rate budget.

## Revert and cherry-pick

Each makes one commit on a new branch and opens a pull request with it. See
[pr-merge](./pr-merge.md#reverting-and-cherry-picking).

| Method | Path                                                  | Auth     | Description                                                                      |
| ------ | ----------------------------------------------------- | -------- | -------------------------------------------------------------------------------- |
| POST   | `/api/v1/repos/:owner/:repo/pulls/:number/revert`     | CanWrite | Undo a merged pull request on its base branch                                    |
| POST   | `/api/v1/repos/:owner/:repo/commits/:sha/revert`      | CanWrite | Undo a commit on `base_branch` (default: the default branch), which must hold it |
| POST   | `/api/v1/repos/:owner/:repo/commits/:sha/cherry-pick` | CanWrite | Copy a commit to `base_branch` (required), which must not hold it                |

The body is a JSON object, `{}` at least. All other fields are optional:

- `branch`: the new branch. Default: `revert-pull-<number>`, `revert-<sha>` or `cherry-pick-<sha>`, with `-2` and so on
  when the name is taken.
- `title`, `body`: of the pull request. Default: words that name what is reverted or picked.
- `is_draft`

The answer is `201` with the pull request. A refusal creates neither a branch nor a pull request:

- `403`: no write access, a read-only repository, a ban, a contribution level or a full storage quota.
- `404`: a commit or pull request that doesn't exist or that the caller can't see.
- `409`: the branch name is taken, or private branches changed meanwhile.
- `422`: every other refusal. On a conflict, `conflicts` lists the paths: `{error, conflicts: [path]}`.

A token needs `repo:write`; `pulls:write` isn't enough. A [Workflow token](./access-control.md#workflow-token) can't use
these routes.

## Branches & Tags

| Method | Path                                         | Auth     | Description                                                                                                                                                                                                                               |
| ------ | -------------------------------------------- | -------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| POST   | `/api/v1/repos/:owner/:repo/branches`        | CanWrite | Create branch (`name`, `from`, `private` form fields; `from` defaults to default branch; `private=true` makes an [invite-only branch](#private-branches); 422 under `require_pull_request`, or for a name `git check-ref-format` rejects) |
| DELETE | `/api/v1/repos/:owner/:repo/branches?name=X` | CanWrite | Delete branch (400 for the default branch; 422 under `block_force_push` or `require_pull_request`)                                                                                                                                        |
| POST   | `/api/v1/repos/:owner/:repo/tags`            | CanWrite | Create tag (`name`, `from` form fields; 422 for a name `git check-ref-format` rejects)                                                                                                                                                    |
| DELETE | `/api/v1/repos/:owner/:repo/tags?name=X`     | CanWrite | Delete tag                                                                                                                                                                                                                                |

All four endpoints require write access. For HTMX requests they return an HTML fragment; otherwise JSON.

Creating a branch answers `201` with `{name, private}`, and `invite_list_id` when it is private. A branch made from
private commits is private without `private=true`. A `private` that isn't `true` or `false` is `400`.

Deleting a branch whose protection rule has `block_force_push` returns 422
`cannot delete a branch whose protection rule blocks force pushes`. The reason is that deleting and pushing again is a
force push in two steps. HTMX requests get the refusal as JSON too. `git push --delete` is refused the same way
([git-transport](./git-transport.md#concurrent-ref-updates)).

## Private branches

A private branch, its Stack and its pull requests answer `404` to anyone who isn't invited, like a missing one.

| Method | Path                                                            | Auth     | Description                                                                                                                                                                                                    |
| ------ | --------------------------------------------------------------- | -------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| POST   | `/api/v1/repos/:owner/:repo/branches/make-private`              | CanWrite | Make a branch (`name` form field) private with [the branches above it](./private-branches.md#making-one). 403 with the reason when [only an administrator can](./private-branches.md#who-may-make-one-private) |
| GET    | `/api/v1/repos/:owner/:repo/invite-lists`                       | Required | The invite lists the caller can see                                                                                                                                                                            |
| GET    | `/api/v1/repos/:owner/:repo/invite-lists/:id`                   | Required | One list: `{id, can_manage, branches: [{name, pulls}], open_pulls, members: [{username, creator, invited_by, has_access}]}`                                                                                    |
| PUT    | `/api/v1/repos/:owner/:repo/invite-lists/:id/members/:username` | Required | Invite someone. 422 when nobody with that username can read the repository                                                                                                                                     |
| DELETE | `/api/v1/repos/:owner/:repo/invite-lists/:id/members/:username` | Required | Remove someone. 403 for anyone but an administrator when they have a pull request or a branch on the list                                                                                                      |
| POST   | `/api/v1/repos/:owner/:repo/invite-lists/:id/make-visible`      | Required | Make every branch on the list visible, with its open pull requests                                                                                                                                             |
| POST   | `/api/v1/repos/:owner/:repo/pulls/:number/reveal`               | Required | Show a merged or closed private pull request to everyone who can read the repository. 422 while it is open                                                                                                     |

**Answers.** `make-private` and both `members` routes answer `200` with the list, in the shape above. `make-visible`
answers `200` `{"branches": [names]}`, and `reveal` answers `200` with the pull request. `open_pulls` has the numbers of
all the open pull requests that `make-visible` shows. One of them can come from a fork or from a deleted branch, and
then no branch in `branches` names it.

**Refusals** carry the reason as `error`:

- `403` when the caller isn't one of the people who may do it, and for a pull mirror or an archived repository
- `404` for a list, branch or pull request that doesn't exist or that the caller can't see
- `422` for `make-private` on the default branch, a branch that is already private, or one with an open pull request to
  another repository
- `422` for `reveal` on a pull request that isn't private

Branches that build on each other share one list. Its creator, while they can write, and the repository's administrators
manage it. Anyone else who can see it gets `403` on a change. In an archived repository nobody can invite, make visible
or reveal, and only administrators can remove someone. OAuth-app and Workflow tokens are refused on all of these routes.
A personal access token needs `repo:write` to change something. `has_access` is false for someone invited who can't read
the repository any more: the invite works again if they get access back.

Merging a private branch where more people can see it publishes its commits, not its pull request.
`PATCH .../pulls/:number` answers `409` until the request carries `publish_private=true`, both for a merge and for
turning on auto-merge. A merge into a branch on the same list asks nothing. OAuth-app and Workflow tokens can't send the
flag (`403`). Auto-merge can be turned on without the flag when nothing would be published yet. If the merge would
publish by then, the pull request stays open until someone turns auto-merge off and on again.

`auto_merge=enable` with `auto_merge_strategy` turns auto-merge on. A pull request from a fork also needs `head_sha`,
the commit you looked at. Without it the answer is `422`, and `409` when the head has moved since. A later push from the
fork can turn auto-merge off ([pr-merge](./pr-merge.md#auto-merge-from-a-fork)).

## Merge queue

| Method | Path                                             | Auth     | Description                                                                      |
| ------ | ------------------------------------------------ | -------- | -------------------------------------------------------------------------------- |
| GET    | `/api/v1/repos/:owner/:repo/queue`               | --       | The [merge queue](./merge-queue.md) of `?branch=`, by default the default branch |
| POST   | `/api/v1/repos/:owner/:repo/pulls/:number/queue` | CanWrite | Add a pull request, and those below it in its Stack                              |
| DELETE | `/api/v1/repos/:owner/:repo/pulls/:number/queue` | CanWrite | Take its entry out; `204`                                                        |

The `POST` body takes `merge_strategy` (`merge`, `squash` or `rebase`; by default the first that the repository allows),
`merge_title`, `merge_message` and `publish_private`. It also takes `head_sha` and `stack_head_shas`, which
[name the commits you looked at](#merging-the-commits-you-looked-at) as they do for a merge. It answers `201` with the
branch and the entry. With a login session it also approves Runs of the commits that it names, where a
[fork's commit](./merge-queue.md#pull-requests-from-a-fork) needs that. Adding and removing need `repo:write`;
`pulls:write` gets `403`. An OAuth-app token can't send `publish_private`, and a Workflow token can't add.

- `409` when the merge would show [private commits](#private-branches) to more people and `publish_private` isn't
  `true`. Also when the entry is merging right now. Also when a commit that you named isn't a head any more, or other
  pull requests would join
- `422` with the reason when the branch has no queue, the pull request is in one already, or something a merge asks for
  is missing. Also when a commit that you didn't name needs somebody to approve a Run

```json
{
  "branch": "main",
  "enabled": true,
  "builds": 3,
  "timeout_minutes": 60,
  "entries": [
    {
      "place": 1,
      "private": false,
      "state": "testing",
      "pulls": [{ "number": 42, "title": "Add scopes", "head_sha": "9c8e2a4…" }],
      "merge_strategy": "squash",
      "added_by": "ada",
      "added_at": "2027-01-02T10:00:00Z",
      "base_sha": "b81e0d4…",
      "commit_sha": "4f0c2ab…",
      "checks": { "total": 6, "passed": 4, "failed": [] }
    },
    { "place": 2, "private": true }
  ]
}
```

`state` is `waiting`, `testing` or `landing`. A `waiting` entry has no commit and no checks. Its `waits_for` can say
what holds it: `private`, `fork` or `conflict`. An entry with a pull request that the caller can't see has only `place`
and `private`. An unknown branch, or one that the caller can't see, is `404`.

## Topics

| Method | Path                                | Auth      | Description                          |
| ------ | ----------------------------------- | --------- | ------------------------------------ |
| PUT    | `/api/v1/repos/:owner/:repo/topics` | CanManage | Set repository topics (replaces all) |
| GET    | `/api/v1/repos/:owner/:repo/topics` | Optional  | Get topics fragment (HTMX-aware)     |

## Releases

| Method | Path                                                      | Auth     | Description                                                                                                                                                                                                                                                     |
| ------ | --------------------------------------------------------- | -------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| GET    | `/api/v1/repos/:owner/:repo/releases`                     | --       | List releases                                                                                                                                                                                                                                                   |
| POST   | `/api/v1/repos/:owner/:repo/releases`                     | CanWrite | Create a release (`tag_name`, `target`, `name`, `body`, `is_prerelease`, `is_draft`); a missing tag is created at `target` (a branch, tag or commit) or on the default branch; 422 for a tag name git rejects or one already released, with `field: "tag_name"` |
| GET    | `/api/v1/repos/:owner/:repo/releases/latest`              | --       | Get the most recently published non-draft, non-pre-release                                                                                                                                                                                                      |
| GET    | `/api/v1/repos/:owner/:repo/releases/:id`                 | --       | Get release by ID                                                                                                                                                                                                                                               |
| PATCH  | `/api/v1/repos/:owner/:repo/releases/:id`                 | CanWrite | Update a release                                                                                                                                                                                                                                                |
| DELETE | `/api/v1/repos/:owner/:repo/releases/:id`                 | CanWrite | Delete a release; HTMX requests return `HX-Redirect` to the releases list                                                                                                                                                                                       |
| PATCH  | `/api/v1/repos/:owner/:repo/releases/:id/prerelease`      | CanWrite | Set `is_prerelease` (`true`; anything else clears it)                                                                                                                                                                                                           |
| PATCH  | `/api/v1/repos/:owner/:repo/releases/:id/publish`         | CanWrite | Publish a draft; 422 when it is already published                                                                                                                                                                                                               |
| POST   | `/api/v1/repos/:owner/:repo/releases/:id/assets`          | CanWrite | Upload one asset (multipart field `file`); 201 with the asset. See [Release assets](#release-assets)                                                                                                                                                            |
| DELETE | `/api/v1/repos/:owner/:repo/releases/:id/assets/:assetID` | CanWrite | Delete an asset; HTMX requests return `HX-Refresh`                                                                                                                                                                                                              |
| GET    | `/:owner/:repo/releases/download/:tag/:name`              | Optional | Download an asset (a web route, not under `/api`)                                                                                                                                                                                                               |
| GET    | `/:owner/:repo/releases/latest/download/:name`            | Optional | Redirect to that asset of the latest release (a web route)                                                                                                                                                                                                      |
| GET    | `/:owner/:repo/releases/latest`                           | Optional | Redirect to the latest release's tag page; 404 when there is none (a web route)                                                                                                                                                                                 |

### Release assets

`GET` on a release, on `/releases/latest` and on the list adds an `assets` array: `id`, `release_id`, `name`, `size`,
`sha256`, `uploader_id`, `created_at`, `download_count` and `download_url`.

A draft release exists only for callers with `CanWrite`. The lists leave it out, and `GET` on it, its `title` or its
`body` answers 404 to everyone else.

Uploads work on a draft or a published release and take one file per request. Send `X-CSRF-Token` with a session, or a
Bearer token:

```sh
curl -H "Authorization: Bearer $TOKEN" -F file=@app-1.0.tar.gz \
  https://git.example.com/api/v1/repos/ada/app/releases/7/assets
```

The name is cleaned to `[A-Za-z0-9._-]` (anything else becomes `-`) and cut to 100 characters, keeping its extension.
Limits come from `release.max_asset_bytes` and `release.max_assets` ([configuration](./configuration.md)):

| Status | Meaning                                            |
| ------ | -------------------------------------------------- |
| 409    | The release already has an asset with this name    |
| 413    | The file is over `release.max_asset_bytes`         |
| 422    | The release is at `release.max_assets`, or no file |

`GET /:owner/:repo/releases/download/:tag/:name` checks read access on every request. It takes a token with a read scope
as well as a session. A draft's assets are served to writers only, and an unreadable repo, a draft, an unknown tag and
an unknown name are the same 404. The response is `application/octet-stream` with `Content-Disposition: attachment`,
`X-Content-Type-Options: nosniff` and `Content-Security-Policy: default-src 'none'; sandbox`, so an uploaded HTML file
can't run on the instance's origin. Percent-encode a tag that contains `/`. The `ETag` is the file's SHA-256 and
`Cache-Control` is `private, no-cache`. Each `GET` that serves the file adds one to the asset's `download_count`; `HEAD`
and `304` responses don't.

An install script that wants no tag uses `/:owner/:repo/releases/latest/download/:name`, which answers `302` to the URL
above for the latest release, so follow redirects (`curl -L`). It is 404 when there is no latest release or it has no
asset of that name.

## Packages

Generic files are described below; container images are pushed and pulled over `/v2` and managed here. The overview is
[package-registry](./package-registry.md).

| Method | Path                                                                   | Auth                                                             | Description                                                                                                                                                             |
| ------ | ---------------------------------------------------------------------- | ---------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| GET    | `/api/v1/repos/:owner/:repo/packages`                                  | Optional (`packages:read`)                                       | List the packages linked to the repository, containers and generic: `name`, `type`, `latest_version`, `version_count`, `tag_count`, `size`                              |
| GET    | `/api/v1/repos/:owner/:repo/packages/container/:name...`               | Optional (`packages:read`)                                       | A container package: `tags` (`name`, `digest`, `size`, `platforms`, `publisher`, `pull_count`) and `untagged` manifests, which leave out signatures and other referrers |
| DELETE | `/api/v1/repos/:owner/:repo/packages/container/:name...`               | CanManage or path owner (`packages:write`)                       | Delete the whole package; `204`. A writer gets `403`. Only rows go: the sweep reclaims blobs once no package links them                                                 |
| DELETE | `/api/v1/repos/:owner/:repo/packages/generic/:name`                    | CanManage or path owner (`packages:write`)                       | Delete the whole generic package and its files                                                                                                                          |
| POST   | `/api/v1/repos/:owner/:repo/packages/relink`                           | Path owner, or CanManage on both repositories (`packages:write`) | Body `{"type", "name", "repo": "owner/repo"}`: link the package to another repository of its path owner; `204`. Another owner's repository is `400`                     |
| GET    | `/api/v1/repos/:owner/:repo/packages/generic/:name`                    | Optional (`packages:read`)                                       | Versions newest first, each with its files: `filename`, `size`, `sha256`, `download_url`                                                                                |
| PUT    | `/api/v1/repos/:owner/:repo/packages/generic/:name/:version/:filename` | CanWrite (`packages:write`)                                      | Upload a file; the body is the file. 201 with the stored `sha256` and `size`                                                                                            |
| DELETE | `/api/v1/repos/:owner/:repo/packages/generic/:name/:version/:filename` | CanWrite (`packages:write`)                                      | Delete a file; a version left with no files, and a package left with no versions, go with it                                                                            |
| DELETE | `/api/v1/repos/:owner/:repo/packages/generic/:name/:version`           | CanWrite (`packages:write`)                                      | Delete a version and its files                                                                                                                                          |
| GET    | `/:owner/:repo/packages/generic/:name/:version/:filename`              | Optional (`packages:read`)                                       | Download a file (a web route, not under `/api`); `HEAD` works too                                                                                                       |

A caller authenticates with a Bearer token or with HTTP Basic whose password is a personal access token, so `curl`
works:

```sh
curl -u ci:$TOKEN -T app-1.0.tar.gz \
  https://git.example.com/api/v1/repos/ada/app/packages/generic/app/1.0/app-1.0.tar.gz
curl -u ci:$TOKEN -LO https://git.example.com/ada/app/packages/generic/app/1.0/app-1.0.tar.gz
```

The token needs `packages:write` to upload or delete and `packages:read` (or `packages:write`) to read. A Basic PAT
without the scope gets a plain `403`, not `401`, so a client does not erase the credential. A Bearer one gets the usual
`insufficient_scope`. A Basic upload needs no `X-CSRF-Token`. The `repo:*` scopes admit nothing here.

The path owner may delete or re-link a package whatever the repository's permissions say, so after a transfer it can
still reach its own package. These routes live under the package's current repository, so a path owner who cannot read
that repository (a private one transferred away) cannot use them.

A name, version or filename may contain only `[A-Za-z0-9._-]` (at most 255 characters) and can't be `.` or `..`; it is
refused, never cleaned.

| Status | Meaning                                                                                                                                |
| ------ | -------------------------------------------------------------------------------------------------------------------------------------- |
| 400    | A name, version or filename outside the rule above                                                                                     |
| 401    | No usable credentials on an upload or delete (`WWW-Authenticate: Basic realm="packages"`)                                              |
| 403    | A reader, a token without the scope, or the package quota (`quota.{user,org}.package_bytes`) is reached                                |
| 404    | An unreadable or unknown repository, or an unknown file; on download these are all the same 404                                        |
| 409    | The file exists in that version (published files are never replaced), or the package name is linked to another repository of the owner |
| 413    | The file is over `packages.max_file_bytes`                                                                                             |

The size cap and the quota are enforced while the body streams, so a refused upload leaves no object and no row. A
download runs `CanRead` on every request, so making a repository private stops serving at once. The response carries
`Content-Disposition: attachment`, `nosniff`, `Content-Security-Policy: default-src 'none'; sandbox`,
`Cache-Control: private, no-cache` and an `ETag` that is the file's SHA-256.

## Commit Statuses

| Method | Path                                             | Auth     | Description                                                                                                                               |
| ------ | ------------------------------------------------ | -------- | ----------------------------------------------------------------------------------------------------------------------------------------- |
| POST   | `/api/v1/repos/:owner/:repo/statuses/:sha`       | CanWrite | Create or update a status (`state`, `context`, `target_url`, `description`); see [private branches](./ci.md#private-branches) for a `404` |
| GET    | `/api/v1/repos/:owner/:repo/statuses/:sha`       | --       | List all statuses for a commit SHA                                                                                                        |
| GET    | `/api/v1/repos/:owner/:repo/commits/:sha/status` | --       | Get combined status (`{state, statuses:[]}`) -- aggregated from all contexts                                                              |

Valid `state` values: `pending`, `success`, `failure`, `error`. Combined state uses worst-case: `error` > `failure` >
`pending` > `success`.

The Actions tab's **Commit statuses** filter (`/{owner}/{repo}/actions?source=statuses`) lists the commits with reported
statuses, most recently updated first. `/{owner}/{repo}/checks` redirects there, and lists them itself when `ci.enabled`
is off. A status owned by a CI Run carries its `run_id`.

## Workflow runs

CI Runs, read with the `repo` scope (or `repo:read`) and acted on with `repo:write`. They exist only while `ci.enabled`
is on. A viewer who can't read the repository gets `404 {"error":"repo not found"}`, the same as for a repository that
doesn't exist. A missing Run or Job in one they can read is `404 {"error":"not found"}`. See [ci](./ci.md) for what a
Run is.

| Method | Path                                                                   | Auth     | Description                                                                                                                                                                                                                 |
| ------ | ---------------------------------------------------------------------- | -------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| GET    | `/api/v1/repos/:owner/:repo/actions/runs`                              | CanRead  | Runs, newest first: `?workflow=<path>` `?branch=` `?status=` `?event=push\|pull_request\|schedule\|manual` `?page=` `?per_page=` (at most 100)                                                                              |
| GET    | `/api/v1/repos/:owner/:repo/actions/runs/:number`                      | CanRead  | One Run with its Jobs                                                                                                                                                                                                       |
| GET    | `/api/v1/repos/:owner/:repo/actions/runs/:number/jobs/:id/logs`        | CanRead  | A window of a Job's log: `?offset=` `?limit=`; poll with `next_offset` until `complete`. `times[i]` is when the server received the chunk holding `lines[i]` (RFC 3339; absent once the chunks have expired)                |
| GET    | `/api/v1/repos/:owner/:repo/actions/runs/:number/jobs/:id/logs/search` | CanRead  | Lines of the whole log that hold `?q=` (1–200 bytes, plain text, case-folded unless `?case=1`): `{matches: [{line, snippet}], total, capped}`, `line` 1-based as in `#L<n>`; `?limit=` up to 1000, `capped` when more match |
| GET    | `/api/v1/repos/:owner/:repo/actions/runs/:number/artifacts`            | CanRead  | Artifacts with `download_url`                                                                                                                                                                                               |
| POST   | `/api/v1/repos/:owner/:repo/actions/runs/:number/cancel`               | CanWrite | Cancel a queued, waiting or running Run                                                                                                                                                                                     |
| POST   | `/api/v1/repos/:owner/:repo/actions/runs/:number/rerun`                | CanWrite | Re-run a finished Run; body `{"failed_only": true}` re-runs only what failed. The Run's `attempt` goes up                                                                                                                   |
| POST   | `/api/v1/repos/:owner/:repo/actions/dispatch`                          | CanWrite | Start a Workflow: `{"workflow": "ci.yml", "ref": "main", "inputs": {"version": "1.2"}}`; `201` with the new Run                                                                                                             |

A Run is
`{id, number, workflow_path, workflow_name, event, ref, sha, status, waiting_for, attempt, error, html_url, created_at, started_at, finished_at}`,
plus `jobs: [{id, name, context, status, message, environment, started_at, finished_at}]` where a single Run is
returned. `status` is `waiting`, `queued`, `running`, `success`, `failure` or `cancelled` (a Job may also be `skipped`).
A `waiting` Run has `waiting_for`: `fork_approval` for a [fork's pull request](./ci.md#fork-pull-requests), or
`environment` when only Jobs [held at an environment](./ci.md#waiting-and-deciding) are left. Such a Job is `waiting`,
names its `environment` and says in its `message` what it waits for, also while other Jobs keep the Run `running`. The
Jobs of a [called Workflow](./ci.md#reusable-workflows) are named `<calling job> / <called job>`; the calling Job, which
runs nothing, is not listed. A Run that is still fetching its actions is `queued` with no Jobs. A refused control is:

- `403` for a reader
- `409` when the Run's state doesn't allow it (cancelling a finished Run, re-running an unfinished one, CI off)
- `422` when there is nothing to do (no failed Job to re-run, an unknown branch or tag, a workflow without
  `workflow_dispatch`)

`ref` is the short name of a branch or a tag (`main`, `v1.2.0`). A commit SHA or a full name such as `refs/heads/main`
or `refs/pull/7/head` starts no Run and answers
`422 {"error":"you can only dispatch a branch or a tag, by its short name"}`.

`inputs` is optional and maps each [declared input](./ci.md#inputs) to a string, a boolean or a number. One left out or
`null` takes its default. Values the Workflow refuses start no Run and answer `422` with a message per input:
`{"error": "version is required; count must be a number", "inputs": {"version": "version is required", "count": "count must be a number"}}`.

Approving a fork Run and deciding on a deployment are page actions, not an API.

A `workflow_run` [webhook](./webhooks.md#workflow_run) tells an integrator when a Run completes.

## Milestones

| Method | Path                                                  | Auth     | Description                                                    |
| ------ | ----------------------------------------------------- | -------- | -------------------------------------------------------------- |
| GET    | `/api/v1/repos/:owner/:repo/milestones`               | --       | List all milestones (with open/closed issue counts)            |
| POST   | `/api/v1/repos/:owner/:repo/milestones`               | CanWrite | Create a milestone (`title`, `description`, `due_date`)        |
| GET    | `/api/v1/repos/:owner/:repo/milestones/:number`       | --       | Get milestone by number                                        |
| PATCH  | `/api/v1/repos/:owner/:repo/milestones/:number`       | CanWrite | Update or change state (`state=closed`/`open` to close/reopen) |
| DELETE | `/api/v1/repos/:owner/:repo/milestones/:number`       | CanWrite | Delete a milestone (issues/PRs have `milestone_id` cleared)    |
| POST   | `/api/v1/repos/:owner/:repo/issues/:number/milestone` | CanWrite | Set or remove milestone on an issue (`milestone_id` in body)   |
| POST   | `/api/v1/repos/:owner/:repo/pulls/:number/milestone`  | CanWrite | Set or remove milestone on a pull request                      |

## Projects (Kanban)

| Method | Path                                                            | Auth      | Description                                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| ------ | --------------------------------------------------------------- | --------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| POST   | `/api/v1/repos/:owner/:repo/projects`                           | CanWrite  | Create a project board                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| DELETE | `/api/v1/repos/:owner/:repo/projects/:id`                       | CanManage | Delete a project board                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| PATCH  | `/api/v1/repos/:owner/:repo/projects/:id`                       | CanWrite  | Close or reopen a board (JSON `closed`), or rename it (JSON `name`, required and non-blank, and `description`, which it replaces); 200 with the board                                                                                                                                                                                                                                                                                                                     |
| POST   | `/api/v1/repos/:owner/:repo/projects/:id/columns`               | CanWrite  | Create a column                                                                                                                                                                                                                                                                                                                                                                                                                                                           |
| DELETE | `/api/v1/repos/:owner/:repo/projects/:id/columns/:colID`        | CanWrite  | Delete a column                                                                                                                                                                                                                                                                                                                                                                                                                                                           |
| GET    | `/api/v1/repos/:owner/:repo/projects/:id/card-targets`          | CanWrite  | Search the repo's issues and PRs by title or number (`q`) for the card link picker; up to 8 results                                                                                                                                                                                                                                                                                                                                                                       |
| POST   | `/api/v1/repos/:owner/:repo/projects/:id/cards`                 | CanWrite  | Create a card                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| PATCH  | `/api/v1/repos/:owner/:repo/projects/:id/cards/:cardID`         | CanWrite  | Move a card to a place in a column of the board (JSON `column_id`, and `position` counted from 0)                                                                                                                                                                                                                                                                                                                                                                         |
| PATCH  | `/api/v1/repos/:owner/:repo/projects/:id/cards/:cardID/details` | CanWrite  | Replace a card's title, description, due date, assignees, labels and link                                                                                                                                                                                                                                                                                                                                                                                                 |
| PATCH  | `/api/v1/repos/:owner/:repo/projects/:id/cards/:cardID/fields`  | CanWrite  | Change only the card fields named in the body; 200 with the card (below)                                                                                                                                                                                                                                                                                                                                                                                                  |
| POST   | `/api/v1/repos/:owner/:repo/projects/:id/cards/:cardID/convert` | CanWrite  | Turn an unlinked note card into a public issue; the issue gets copies of the card's title, description, labels and assignees, and the card keeps its own fields and gains the link (400 if the card is already linked; 404 `not found` when the repository has issues disabled, as for `POST .../issues`, with no issue created and the card untouched); responds with the card, whose `issue_id`, `issue_number`, `issue_title` and `issue_state` describe the new issue |
| DELETE | `/api/v1/repos/:owner/:repo/projects/:id/cards/:cardID`         | CanWrite  | Delete a card                                                                                                                                                                                                                                                                                                                                                                                                                                                             |

`POST .../cards` takes `column_id` plus the card fields. `PATCH .../cards/:cardID/details` takes the same fields without
`column_id`, and replaces all of them:

- `title` and `description`
- `due_date` (`YYYY-MM-DD` or empty)
- `assignee_ids` and `label_ids`
- at most one of `issue_id` and `pull_id`

A card needs a non-empty `title` unless it is a bare issue/PR link. Assignees must be the repo owner or a collaborator,
and labels must belong to the repo, else 400. An issue or PR from another repo is 404. `due_date` must fall in years
0001-9999. A card holds at most 65536 bytes of `description`, 50 `assignee_ids` and 50 `label_ids`. Going over any of
them is a 400. A card may keep an assignee who has since left the repo, but cannot gain one.

`PATCH .../cards/:cardID/fields` takes any non-empty subset of the same keys and leaves the absent ones as stored. The
board's card modal saves one field at a time through it. `""` or `null` clears `due_date`, `null` clears `issue_id` and
`pull_id`, and `[]` clears the sets. `title`, `description`, `assignee_ids` and `label_ids` may not be `null`.
`issue_id` and `pull_id` are separate fields, so moving a link from one kind to the other sends both
(`{"issue_id": 7, "pull_id": null}`). The change is merged into the card as stored, under a row lock, so two fields
saved at once both survive. The merged card must pass the same rules as `details`: a titled card keeps a non-empty
title, and a card without a link needs one. An empty body, `{}`, an unknown key or a value of the wrong type is 400. A
card of another project is 404. The response is the card as `convert` returns it, with `issue_number`, `issue_title`,
`issue_state` or the `pull_*` fields for a link. It adds:

- `description_html`: the description rendered like the board's, with `#N` linked to the issues and PRs the caller can
  see
- `assignees` (`id`, `username`)
- `labels` (`id`, `name`, `color`, ...)

When the caller can't see the linked issue or pull request, the card has `issue_hidden: true` or `pull_hidden: true` in
place of its number, title and state.

## Wiki

| Method | Path                                    | Auth      | Description                                                 |
| ------ | --------------------------------------- | --------- | ----------------------------------------------------------- |
| POST   | `/api/v1/repos/:owner/:repo/wiki/:slug` | CanWrite  | Create or update a wiki page                                |
| DELETE | `/api/v1/repos/:owner/:repo/wiki/:slug` | CanManage | Delete a wiki page                                          |
| POST   | `/api/v1/repos/:owner/:repo/wiki/order` | CanWrite  | Set the sidebar order (`order`: comma-separated slugs); 200 |

Slugs, access rules and conflicts are in [wiki](./wiki.md). Wiki pages are stored as files in a bare git repository
(`<repo>.wiki.git`) that moves with the repository when it is deleted, restored, purged or transferred. Page content is
Markdown. A repository named `<repo>.wiki` from before that suffix was reserved can hold the path. `<repo>`'s wiki pages
then return 404, and the directory stays with `<repo>.wiki`.

## Discussions

| Method | Path                                                                   | Auth     | Description                                                                              |
| ------ | ---------------------------------------------------------------------- | -------- | ---------------------------------------------------------------------------------------- |
| POST   | `/api/v1/repos/:owner/:repo/discussions`                               | Required | Create a discussion (see [who can](#who-can-contribute))                                 |
| POST   | `/api/v1/repos/:owner/:repo/discussions/:number/replies`               | Required | Reply to a discussion; `parent_id` threads it (see below)                                |
| PATCH  | `/api/v1/repos/:owner/:repo/discussions/:number`                       | CanWrite | Mark a reply as the accepted answer, replacing any other; `answer_id: null` clears it    |
| DELETE | `/api/v1/repos/:owner/:repo/discussions/:number/replies/:id`           | CanWrite | Delete a reply                                                                           |
| POST   | `/api/v1/repos/:owner/:repo/discussions/:number/labels/:labelID`       | CanWrite | Add a label to a discussion                                                              |
| DELETE | `/api/v1/repos/:owner/:repo/discussions/:number/labels/:labelID`       | CanWrite | Remove it                                                                                |
| POST   | `/api/v1/repos/:owner/:repo/discussions/:number/reactions`             | Required | Toggle a reaction (`emoji`); answers the reaction bar HTML, 400 for an unsupported emoji |
| POST   | `/api/v1/repos/:owner/:repo/discussions/:number/replies/:id/reactions` | Required | Toggle a reaction on a reply                                                             |

Threads are one level deep. A reply's `parent_id` must name a reply of the same discussion, else `400`. The reply is
stored under that reply's top-level reply, so `parent_id` in the response is always the thread's root. `reply_to_id`
keeps the reply it answered, which the page names as "replied to". A form post may send `reply_to` (the card answered)
beside `parent_id`; `reply_to` wins. Only a top-level reply can be marked as the answer: `answer_id` naming a nested
reply is `400`. A plain form post (`application/x-www-form-urlencoded`, without `HX-Request`) answers `303` to the
reply's anchor on the discussion page.

## Gists

A private gist answers 404 to everyone but its owner.

| Method | Path                         | Auth     | Description                                                                                   |
| ------ | ---------------------------- | -------- | --------------------------------------------------------------------------------------------- |
| POST   | `/api/v1/gists`              | Required | Create a gist                                                                                 |
| PATCH  | `/api/v1/gists/:id`          | Required | Update a gist                                                                                 |
| DELETE | `/api/v1/gists/:id`          | Required | Delete a gist                                                                                 |
| GET    | `/api/v1/gists/file-row`     | Required | Add file row (HTMX fragment)                                                                  |
| POST   | `/api/v1/gists/:id/star`     | Required | Star a gist (`DELETE` unstars)                                                                |
| POST   | `/api/v1/gists/:id/fork`     | Required | Copy a gist to your account; 400 for your own                                                 |
| POST   | `/api/v1/gists/:id/comments` | Required | Comment on a gist (form `body`, Markdown); a plain form post answers `303` to `#comment-<id>` |
| GET    | `/gists/:id/raw/*`           | Optional | One file as `text/plain`                                                                      |
| GET    | `/gists/:id/archive.zip`     | Optional | Every file as a zip                                                                           |

## Search

| Method | Path                    | Auth     | Description                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| ------ | ----------------------- | -------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| GET    | `/search`               | Optional | Full-text search. Query params: `q` (search term), `type` (`all`, `repos`, `orgs`, `issues`, `pulls`, `users`), `sort` (empty for best match, `newest`, `updated`), `page` (20 results per page on a single type, up to page 100; `all` shows each type's first 5 with a link to the rest). Tab counts are totals. A failed query is logged and the page says the results may be incomplete. Each word in `q` matches as a prefix, so `bra` finds `brave`; a query made only of stop words, such as `a`, matches word prefixes too, while a stop word beside a real word is ignored. An unknown `type` searches `all` and the page says "Showing all results". The Code tab has no count: code search runs only when it is opened. `close:completed` or `close:not_planned` in `q` narrows the issues to closed ones with that close reason, and with no other words lists every such issue; the other types ignore it. Returns only repos, issues and PRs the viewer can read, never from soft-deleted repos. |
| GET    | `/search/code`          | Optional | Code search page. Query params: `q`, `repo` (`owner/name`), `lang`, `page` (20 results per page).                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              |
| GET    | `/search/suggest`       | Optional | HTML fragment for the topnav dropdown, not JSON: up to 4 repos, 3 users and 3 orgs whose names start with `q`. `q` shorter than 2 characters returns an empty fragment. Repos follow the same visibility rules as `/search`. Sent with `Cache-Control: private, no-store`.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| GET    | `/search/people`        | Yes      | JSON `[{name, kind, avatar_url}]` for the fields that take a username: up to 8 accounts whose names start with `q` (2 characters or more, a leading `@` ignored). `orgs=1` adds organizations; `owner` and `repo` add the teams of that repository's organization the caller can see. `kind` is `user`, `org` or `team`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |
| GET    | `/search/palette`       | Optional | HTML fragment of the ⌘K palette's server rows. Query params: `q`, `mode` (`issues` or `people`; empty for the default mix), `owner` and `repo` to scope it (a scope the caller can't read is 404). Up to 5 issues and PRs, 4 repos, 4 users and orgs. With `format=json` it answers `{people: [{name, avatar_url}], teams: [{name, display_name}], issues: [{number, title, pull, ref}]}` for the Markdown editor's `@` and `#` suggestions: users, not orgs, and in `people` mode on an org repo the org's teams (`org/slug`) for an org member. Sent with `Cache-Control: private, no-store`.                                                                                                                                                                                                                                                                                                                                                                                                                |
| GET    | `/search/palette/files` | Optional | JSON `{ref, files, truncated}`: file paths of the repository's default branch, which the palette matches in the browser. `owner` and `repo` are required; 404 when missing or unreadable. Sent with `Cache-Control: private, no-store`.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |

## Webhooks

| Method | Path                                              | Auth      | Description                                                                                                                                                                                                |
| ------ | ------------------------------------------------- | --------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| GET    | `/api/v1/repos/:owner/:repo/hooks/`               | CanManage | List webhooks for repository                                                                                                                                                                               |
| POST   | `/api/v1/repos/:owner/:repo/hooks/`               | CanManage | Create webhook (JSON `url`, `secret`, `events`, plus `password` and, with 2FA, `code`; 400 for a URL that isn't http(s) or resolves to a private address, 403 on a wrong confirmation, 429 when throttled) |
| PATCH  | `/api/v1/repos/:owner/:repo/hooks/:id`            | CanManage | Update webhook settings                                                                                                                                                                                    |
| DELETE | `/api/v1/repos/:owner/:repo/hooks/:id`            | CanManage | Delete webhook                                                                                                                                                                                             |
| GET    | `/api/v1/repos/:owner/:repo/hooks/:id/deliveries` | CanManage | List delivery history                                                                                                                                                                                      |
| POST   | `/api/v1/repos/:owner/:repo/hooks/:id/redeliver`  | CanManage | Redeliver a webhook event; 422 when its issue or pull request is private, 404 once it is deleted                                                                                                           |

An organization's webhooks live under `/api/v1/orgs/:org/hooks`, owner only. A scoped token needs `repo:admin` (list
included, since the response carries payload URLs) and, like the repository routes, a target that covers the org:

| Method | Path                                     | Auth  | Description                                                                                      |
| ------ | ---------------------------------------- | ----- | ------------------------------------------------------------------------------------------------ |
| GET    | `/api/v1/orgs/:org/hooks/`               | Owner | List the organization's webhooks                                                                 |
| POST   | `/api/v1/orgs/:org/hooks/`               | Owner | Create one, with the same fields and confirmation as a repository webhook; 400 for a URL         |
| PATCH  | `/api/v1/orgs/:org/hooks/:id`            | Owner | Update the event filter                                                                          |
| DELETE | `/api/v1/orgs/:org/hooks/:id`            | Owner | Delete webhook                                                                                   |
| GET    | `/api/v1/orgs/:org/hooks/:id/deliveries` | Owner | List delivery history                                                                            |
| POST   | `/api/v1/orgs/:org/hooks/:id/redeliver`  | Owner | Redeliver a webhook event; 422 when its issue or pull request is private, 404 once it is deleted |

A member or a repository `admin` gets 403. The events, their payloads and the signature are in
[webhooks](./webhooks.md).

## Repository Collaborators

| Method | Path                                                 | Auth      | Description                                                                                                                                                                                                                                                                                                           |
| ------ | ---------------------------------------------------- | --------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| GET    | `/api/v1/repos/:owner/:repo/collaborators`           | CanManage | List collaborators with usernames                                                                                                                                                                                                                                                                                     |
| POST   | `/api/v1/repos/:owner/:repo/collaborators`           | CanManage | Add collaborator or change their role (`username`, `role` of `reader`, `writer` or `admin`, else 400, plus `password` and, with 2FA, `code`; `lift_ban=1` also lifts a [ban](./contributions.md#bans); 403 on a wrong confirmation or when a non-owner grants `admin` or changes an admin's role, 429 when throttled) |
| DELETE | `/api/v1/repos/:owner/:repo/collaborators?user_id=N` | CanManage | Remove collaborator by user ID (403 when a non-owner removes an admin)                                                                                                                                                                                                                                                |

See [access-control.md](access-control.md) for the full permission model. `CanManage` requires owner, org owner, or
`admin` collaborator role.

## Markdown image attachments

| Method | Path                        | Auth     | Description                                                                                                                                                                                                                                                                                                    |
| ------ | --------------------------- | -------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| POST   | `/:owner/:repo/attachments` | Required | Upload an image as multipart field `file`: PNG, JPEG, GIF or WebP, at most 10 MB. Returns `{"url": "/attachments/<token>.<ext>", "markdown": "![name](/attachments/<token>.<ext>)"}`. 404 when the repo is unknown or the caller can't read it; 413 over 10 MB; 422 for anything else that isn't such an image |
| GET    | `/attachments/:name`        | Optional | Serve the image if the caller can read its repo, with `Cache-Control: private, no-cache` and an `ETag` (304 on `If-None-Match`); 404 otherwise, including for an unknown or malformed name                                                                                                                     |

See [storage](./storage.md#markdown-image-attachments).

## Avatars

| Method | Path                                | Auth     | Description                                                                                                                                                                                                    |
| ------ | ----------------------------------- | -------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| POST   | `/settings/avatar`                  | Required | Upload the caller's avatar as multipart field `avatar`: PNG, JPEG, GIF or WebP, at most 2 MB and 4096 × 4096 px. Redirects (303) to `/settings`; 413 over 2 MB; 422 for anything else that isn't such an image |
| POST   | `/settings/avatar/delete`           | Required | Remove the caller's avatar                                                                                                                                                                                     |
| POST   | `/orgs/:org/settings/avatar`        | Required | Upload the org's avatar; owner only (403), 404 for an unknown org; writes `org.avatar.update` to the audit log                                                                                                 |
| POST   | `/orgs/:org/settings/avatar/delete` | Required | Remove the org's avatar; owner only; writes `org.avatar.remove`                                                                                                                                                |
| GET    | `/avatars/:key`                     | --       | Serve a stored avatar with `Cache-Control: public, max-age=31536000, immutable` and an `ETag` (304 on `If-None-Match`); 404 for an unknown or malformed key                                                    |

With `HX-Request: true`, upload errors come back as a message for the form's error slot instead of a 4xx. See
[storage](./storage.md).

## Organizations

| Method | Path                                              | Auth     | Description                                                                                                                                                                                                        |
| ------ | ------------------------------------------------- | -------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| POST   | `/api/v1/orgs/`                                   | Required | Create organization (`name`, `display_name`, `description`); 422 when `name` is invalid or taken                                                                                                                   |
| GET    | `/api/v1/orgs/:org`                               | --       | Get organization by name, including `website`, `location`, `contact_email`, `default_repo_visibility`, `default_branch_name`                                                                                       |
| GET    | `/api/v1/orgs/:org/members`                       | Required | List organization members; members only                                                                                                                                                                            |
| POST   | `/api/v1/orgs/:org/members`                       | Required | Add member (`username`, `role`, optional `team` slug); owner only; adding an owner also needs `password` and, with 2FA, `code`                                                                                     |
| DELETE | `/api/v1/orgs/:org/members/:username`             | Required | Remove member; owner only, except a member may remove themselves; last owner blocked; 409 while a [group at the identity provider](./sso.md#mapping-groups-to-organizations-and-teams) gives the membership        |
| POST   | `/api/v1/orgs/:org/members/:username/role`        | Required | Change a member's role (`role` form field: `owner` or `member`); owner only; promoting to `owner` also needs `password` and, with 2FA, `code`; demoting the last owner is rejected                                 |
| POST   | `/api/v1/orgs/:org/repos`                         | Required | Create a repository under the organization (same body as `POST /api/v1/repos/`); owner only                                                                                                                        |
| POST   | `/api/v1/orgs/:org/transfer`                      | Required | Transfer org ownership (`new_owner`, optional `confirm_name`, plus `password` and, with 2FA, `code`; 403 on a wrong confirmation, 429 when throttled); owner only; demotes self to member; redirects to `/:org`    |
| POST   | `/api/v1/orgs/:org/profile`                       | Required | Update profile (`display_name`, `description`, `website`, `location`, `contact_email` form fields); owner only                                                                                                     |
| POST   | `/api/v1/orgs/:org/repo-defaults`                 | Required | Update repo defaults (`default_repo_visibility`, `default_branch_name` form fields); owner only                                                                                                                    |
| GET    | `/api/v1/orgs/:org/teams`                         | Required | List teams with `member_count`; any member of the organization, 404 to others. Team lists need `repo:read` on a scoped token, changes `repo:admin`                                                                 |
| POST   | `/api/v1/orgs/:org/teams`                         | Required | Create a team (`name`, `description` form fields); owner only; 422 for a taken slug or a name with no letter or digit                                                                                              |
| POST   | `/api/v1/orgs/:org/teams/:slug`                   | Required | Rename a team or change its description; owner only; the slug follows the name                                                                                                                                     |
| DELETE | `/api/v1/orgs/:org/teams/:slug`                   | Required | Delete a team; owner only                                                                                                                                                                                          |
| GET    | `/api/v1/orgs/:org/teams/:slug/members`           | Required | List a team's members; any member of the organization                                                                                                                                                              |
| POST   | `/api/v1/orgs/:org/teams/:slug/members`           | Required | Add an organization member to the team (`username`); owner only; 422 when they aren't a member                                                                                                                     |
| DELETE | `/api/v1/orgs/:org/teams/:slug/members/:username` | Required | Remove a member from the team; owner only; 409 while a group at the identity provider gives the membership                                                                                                         |
| GET    | `/api/v1/orgs/:org/teams/:slug/repos`             | Required | A team's repository grants (`repo`, `role`); an owner gets them, any other member an empty list                                                                                                                    |
| POST   | `/api/v1/orgs/:org/teams/:slug/repos`             | Required | Grant the team a role on an org repository (`repo`, `role`: `reader`, `writer` or `admin`), or change it; owner only; 400 for another role, 422 when the repo isn't the org's                                      |
| DELETE | `/api/v1/orgs/:org/teams/:slug/repos/:repo`       | Required | Remove the team's grant on a repository; owner only                                                                                                                                                                |
| POST   | `/api/v1/orgs/:org/rename`                        | Required | Rename the organization (`name`, plus `password` and, with 2FA, `code`); owner only; 409 when the name is taken or a mirror sync is running, 422 when invalid or unchanged; redirects to `/orgs/:newname/settings` |
| POST   | `/api/v1/orgs/:org/delete`                        | Required | Delete the organization (`confirm_name`, plus `password` and, with 2FA, `code`); owner only; 422 while the org still owns repositories                                                                             |

The three member-changing endpoints answer an HTMX request with the People tab's list (`#org-people-list`), filtered by
the tab's `q` and `filter_role` when sent, and the tab's count out of band. `DELETE` takes these as query parameters.

Org avatars are uploaded outside `/api/v1/orgs`, whose 1 MB body limit is smaller than an image; see
[Avatars](#avatars).

`POST /api/v1/orgs/:org/repos` applies the org's `default_repo_visibility` when `private` is omitted (`private` for an
org whose defaults were never changed), and uses the org's `default_branch_name` as the initial branch.

`confirm_name` must equal the org name. It is required by `delete`; `transfer` checks it only when sent.
`default_repo_visibility` is `public` or `private`; `default_branch_name` must be non-empty with no whitespace.
`website` must be an `http`/`https` URL, and a bare host such as `acme.dev` is stored as `https://acme.dev`.

The profile, repo-defaults, and delete endpoints are browser form posts. They redirect (303) to `/orgs/:org/settings`,
`/orgs/:org/settings#repo-defaults`, and `/organizations` respectively. Each writes an audit-log entry
(`org.profile.update`, `org.defaults.update`, `org.delete`).

`POST /api/v1/orgs/` takes JSON `name`, `display_name` and `description`. A `name` that breaks the owner-name rule
returns `422` with the rule. A `name` that a user or organization already holds, in any case, returns `422`
`{"error":"That name is already taken"}`. See [access-control](./access-control.md) for the rule.

`POST /api/v1/orgs/:org/repos` returns `422` with the repository naming rule when `name` isn't a valid repository name.
It returns `422` with a different message when the organization's name predates the owner-name rule and isn't a valid
path segment.

## Notifications

| Method | Path                                 | Auth     | Description                                                                                                                                                    |
| ------ | ------------------------------------ | -------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| GET    | `/api/v1/notifications/unread-count` | Required | Returns `{"count": N}`, the inbox's Unread: threads, not rows                                                                                                  |
| PATCH  | `/api/v1/notifications/:id`          | Required | Mark a single notification as read                                                                                                                             |
| POST   | `/api/v1/notifications/read-all`     | Required | Mark all notifications as read                                                                                                                                 |
| POST   | `/api/v1/notifications/done`         | Required | Mark the notifications in repeated form field `ids` as read (at most 100; other users' ids are ignored). `all=1` acts on every row matching the filter instead |
| POST   | `/api/v1/notifications/unread`       | Required | Mark the notifications in `ids` as unread                                                                                                                      |
| POST   | `/api/v1/notifications/save`         | Required | Save the thread behind each notification in `ids` ([saved threads](./notifications.md#saved-threads))                                                          |
| POST   | `/api/v1/notifications/unsave`       | Required | Remove the saved mark from those threads                                                                                                                       |
| POST   | `/api/v1/notifications/unsubscribe`  | Required | Mute the thread behind each notification in `ids` and mark its unread notifications read; the repo watch is unchanged                                          |

## Saved Replies

| Method | Path                       | Auth     | Description                   |
| ------ | -------------------------- | -------- | ----------------------------- |
| GET    | `/api/v1/user/replies`     | Required | List saved replies (fragment) |
| POST   | `/api/v1/user/replies`     | Required | Create a saved reply          |
| PATCH  | `/api/v1/user/replies/:id` | Required | Update a saved reply          |
| DELETE | `/api/v1/user/replies/:id` | Required | Delete a saved reply          |

## OAuth Apps

| Method | Path                               | Auth     | Description                                                                   |
| ------ | ---------------------------------- | -------- | ----------------------------------------------------------------------------- |
| GET    | `/oauth/authorize`                 | Optional | OAuth authorization page                                                      |
| POST   | `/oauth/authorize`                 | Required | Confirm authorization grant; approving needs `password` and, with 2FA, `code` |
| POST   | `/oauth/token`                     | --       | Exchange auth code for access token                                           |
| POST   | `/api/v1/oauth/apps`               | Required | Register an OAuth application (HTMX-aware)                                    |
| DELETE | `/api/v1/oauth/apps/:id`           | Required | Delete an OAuth application (HTMX-aware)                                      |
| DELETE | `/api/v1/oauth/authorizations/:id` | Required | Revoke an OAuth authorization (HTMX-aware)                                    |

Registering an app returns `client_secret` once; only its bcrypt hash is stored. JSON callers get it in the body; HTMX
form posts (`name`, `homepage_url`, `redirect_uri`, `description`) get the apps-list fragment with the secret revealed.

`POST /api/v1/oauth/apps` takes `name`, `homepage_url`, `description` and `redirect_uris`, and returns the app with its
`client_secret`, shown once. At least one redirect URI is required. Each is an absolute `http`/`https` URL with no
fragment or comma. Anything else returns `400`.

`/oauth/authorize` takes `client_id`, `redirect_uri`, `state`, and a space-delimited `scope`. `redirect_uri` must
exactly match one the app registered. If it doesn't, or a scope is unknown, the response is `400` and nothing is
redirected. Apps registered before redirect URIs were required have none, so they must be registered again. The consent
page can't be framed (`X-Frame-Options: DENY`, `Content-Security-Policy: frame-ancestors 'none'`). Approving needs the
account's password and TOTP code (see [access-control](./access-control.md#confirming-sensitive-actions)). A wrong one
re-renders the consent page with `403`, or `429` once throttled. Approving redirects to `redirect_uri` with `code` and
`state` added to its query, keeping any query it already has. Denying needs no confirmation, and adds
`error=access_denied` and `state` instead.

`/oauth/token` exchanges `code` (with `grant_type=authorization_code` and the `redirect_uri` sent to `/oauth/authorize`)
for `{"access_token": "...", "token_type": "bearer"}`. The client authenticates with HTTP Basic
(`Authorization: Basic base64(client_id:client_secret)`, each part form-encoded first, per RFC 6749 §2.3.1). Or it sends
`client_id` and `client_secret` in the form body, but not both. The endpoint needs no CSRF token. A code is single-use
and expires after 5 minutes. Only the app it was issued to can redeem it, with the same `redirect_uri`. A refused
attempt leaves it redeemable by its own app. Errors follow RFC 6749 §5.2: the body is `{"error": "<code>"}` and nothing
else. Every response, success or error, carries `Cache-Control: no-store` (RFC 6749 §5.1).

| Status | `error`                  | When                                                                                                                          |
| ------ | ------------------------ | ----------------------------------------------------------------------------------------------------------------------------- |
| 400    | `invalid_request`        | `grant_type` or `code` missing, a malformed Basic header, or credentials in both the header and the body                      |
| 400    | `unsupported_grant_type` | `grant_type` is anything but `authorization_code`                                                                             |
| 401    | `invalid_client`         | Unknown `client_id`, wrong `client_secret`, or no credentials; adds `WWW-Authenticate: Basic realm="oauth"` if Basic was used |
| 400    | `invalid_grant`          | Code unknown, expired, already redeemed, issued to another app, or `redirect_uri` doesn't match                               |
| 500    | `server_error`           | Anything else; the cause is logged server-side                                                                                |

| Scope          | Grants                                                                                                                                                      |
| -------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `repo:read`    | Read repos, issues, pulls, releases, orgs and user profiles; git clone/fetch                                                                                |
| `repo:write`   | `repo:read`, plus repo content writes, creating repos, merging, git push                                                                                    |
| `issues:write` | Reads, plus writes under `/api/v1/repos/:owner/:repo/issues/**`                                                                                             |
| `pulls:write`  | Reads, plus writes under `/api/v1/repos/:owner/:repo/pulls/**`, except merging, allowing edits by maintainers, applying suggestions and updating the branch |

`packages:read` and `packages:write` exist for personal access tokens and device logins only; OAuth apps can't request
them. `packages:read` admits reads under `/api/v1/repos/:owner/:repo/packages` and the generic download path.
`packages:write` admits the same reads and the writes. No `repo:*` scope admits either. The same two scopes decide what
`GET /v2/token` issues for `docker login`; see [package-registry](./package-registry.md#tokens-scopes-and-docker-login).

A request outside the token's scopes gets `403 {"error":"insufficient_scope"}` with a
`WWW-Authenticate: Bearer error="insufficient_scope", scope="..."` header naming the scope to request. Only listed
routes are open to OAuth tokens and PATs. Account endpoints and HTML pages never are. Administration opens only to a PAT
with `repo:admin`, and the [audit log](#audit-log) only to one with `audit:read`. Route list:
[access-control](./access-control.md#token-scopes).

## Instance Admin (superadmin only)

| Method | Path                                                | Auth                       | Description                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| ------ | --------------------------------------------------- | -------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| GET    | `/admin/settings`                                   | Superadmin                 | Admin panel: instance settings + invitation management                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| POST   | `/api/v1/admin/settings`                            | Superadmin                 | Toggle a setting (`key`, `value`, plus `password` and, with 2FA, `code`; HTMX-aware)                                                                                                                                                                                                                                                                                                                                                                                                                      |
| POST   | `/api/v1/admin/signing-key/rotate`                  | Superadmin                 | Retire the instance commit-signing key and generate a new one (`password` and, with 2FA, `code`; 409 without `security.secret_key`; audit-logged). HTMX: `HX-Refresh`, form: 303 to `/admin/settings#commit-signing`. See [signed-commits](./signed-commits.md#rotation)                                                                                                                                                                                                                                  |
| POST   | `/api/v1/admin/terms`                               | Superadmin                 | Save the Markdown behind `/terms` (`terms`; an empty value restores the default text; 400 when too long; `password` and, with 2FA, `code`)                                                                                                                                                                                                                                                                                                                                                                |
| POST   | `/api/v1/admin/recovery-contact`                    | Superadmin                 | Save the contact the password recovery page offers (`contact`: an email address or http(s) URL, else 400; `password` and, with 2FA, `code`). HTMX: 204, form: 303 to `/admin/settings`                                                                                                                                                                                                                                                                                                                    |
| POST   | `/api/v1/admin/invitations`                         | Superadmin                 | Create invitation (`email`, optional `org` and `org_role` (`member` or `owner`) for an organization the account joins, plus `password` and, with 2FA, `code`; HTMX-aware). 409 for an address an account already has, 400 for a malformed one or another role, 422 for an unknown org. With `from=users` and HTMX (the `/admin/users` Invite dialog) it answers 200 with the `/invite/{token}` link and the pending count, or the form with an inline error                                               |
| DELETE | `/api/v1/admin/invitations/:id`                     | Superadmin                 | Delete an invitation (HTMX-aware)                                                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| GET    | `/admin/users`                                      | Superadmin                 | Account list (`q` part of a username or email, `role` = `superadmin`/`user`, `status` = `active`/`suspended`, `twofactor` = `on`/`off`, `sort`, `dir`, `page`; 50 per page)                                                                                                                                                                                                                                                                                                                               |
| GET    | `/admin/users/:username`                            | Superadmin                 | One account's details and actions; 404 for an unknown username or the ghost                                                                                                                                                                                                                                                                                                                                                                                                                               |
| GET    | `/admin/repositories`                               | Superadmin                 | Every repository (`q`, `state` = `active`/`archived`/`deleted`, `visibility` = `public`/`private`, `sort`, `dir`, `page`; 50 per page)                                                                                                                                                                                                                                                                                                                                                                    |
| GET    | `/admin/organizations`                              | Superadmin                 | Every organization (`q`, `owners=none`, `sort`, `dir`, `page`; 50 per page)                                                                                                                                                                                                                                                                                                                                                                                                                               |
| GET    | `/api/v1/admin/audit-log`                           | Superadmin or `audit:read` | Audit log entries ([below](#audit-log))                                                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| POST   | `/api/v1/admin/users`                               | Superadmin                 | Create an account (`username`, `email`, optional `name`, plus `password` and, with 2FA, `code`) with an unusable password, `is_invited`, and its email unverified (verification mailed when SMTP is on), then issue a 24-hour single-use set-password link and record `admin.user.create`. HTMX (the `/admin/users` New user dialog) gets the link once, or the form with an inline error; otherwise 201 with `username`, `link`, `expires_at`, 400 for an invalid username or email, 409 for a taken one |
| POST   | `/api/v1/admin/users/:username/suspend`             | Superadmin                 | Suspend (optional `reason`); ends the account's sessions. 409 if it would leave no active superadmin                                                                                                                                                                                                                                                                                                                                                                                                      |
| POST   | `/api/v1/admin/users/:username/unsuspend`           | Superadmin                 | Unsuspend; tokens and keys work again, sessions don't                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| POST   | `/api/v1/admin/users/:username/promote`             | Superadmin                 | Make a superadmin; 409 while suspended                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| POST   | `/api/v1/admin/users/:username/demote`              | Superadmin                 | Remove superadmin; 409 if it would leave no active superadmin                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| POST   | `/api/v1/admin/users/:username/reset-2fa`           | Superadmin                 | Turn the account's 2FA off and mail it a notice                                                                                                                                                                                                                                                                                                                                                                                                                                                           |
| POST   | `/api/v1/admin/users/:username/remove-passkeys`     | Superadmin                 | Remove all of the account's passkeys and mail it a notice                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| POST   | `/api/v1/admin/users/:username/revoke-credentials`  | Superadmin                 | Delete the account's passkeys, PATs, SSH keys, GPG and SSH signing keys and OAuth app authorizations, end its sessions, and mail it a notice                                                                                                                                                                                                                                                                                                                                                              |
| POST   | `/api/v1/admin/users/:username/password-reset-link` | Superadmin                 | Issue a 24-hour single-use password reset link, replacing any earlier one, and mail the account a notice without it. 200 with `{"link", "expires_at"}`, or for HTMX the shown-once panel; `Cache-Control: no-store`. 409 for a suspended or passwordless account                                                                                                                                                                                                                                          |
| POST   | `/api/v1/admin/users/:username/unlink`              | Superadmin                 | [Unlink](./sso.md#needs-attention) from SAML and SCIM and end the sessions; the owner can sign in again with a reset link or a passkey                                                                                                                                                                                                                                                                                                                                                                    |
| POST   | `/api/v1/admin/users/:username/delete`              | Superadmin                 | Delete the account (`confirm_username` must equal it; 400 otherwise). 409 for a sole organization owner or the last active superadmin. HTMX: `HX-Redirect` to `/admin/users`                                                                                                                                                                                                                                                                                                                              |
| POST   | `/api/v1/admin/users/:username/rename`              | Superadmin                 | Change the username (`new_username`); 409 when taken or busy, 422 when invalid or unchanged; 303 or `HX-Redirect` to the new address                                                                                                                                                                                                                                                                                                                                                                      |
| POST   | `/api/v1/admin/held-names/:name/release`            | Superadmin                 | Free a former username, a deleted account's too (`password` and, with 2FA, `code`); 404 when nobody holds it                                                                                                                                                                                                                                                                                                                                                                                              |
| POST   | `/api/v1/admin/users/verify-email`                  | Superadmin                 | Mark a user's email verified (`username`, `email`, plus `password` and, with 2FA, `code`; `email` must be their current address, else 404; 400 when either is missing). HTMX: 204, form: 303 to `/admin/settings`; audit-logged                                                                                                                                                                                                                                                                           |
| POST   | `/api/v1/admin/orgs/:org/owners`                    | Superadmin                 | Make `username` an owner of any organization (optional `from`: the admin user page to return to, plus `password` and, with 2FA, `code`). 404 for an unknown user or organization, 409 for a suspended user                                                                                                                                                                                                                                                                                                |
| GET    | `/admin/access-policies`                            | Superadmin                 | The IP allowlist: rules, the address the server sees for you, and the forms below                                                                                                                                                                                                                                                                                                                                                                                                                         |
| POST   | `/api/v1/admin/ip-allowlist`                        | Superadmin                 | Add an enabled rule (`cidr`, a range or one address; optional `label`; plus `password` and, with 2FA, `code`). 422 for a bad range or `/0`, 409 for a duplicate or when it would block your own address                                                                                                                                                                                                                                                                                                   |
| POST   | `/api/v1/admin/ip-allowlist/:id/enable`             | Superadmin                 | Enable a rule (`password` and, with 2FA, `code`). 409 when it would block your own address, 404 for an unknown rule                                                                                                                                                                                                                                                                                                                                                                                       |
| POST   | `/api/v1/admin/ip-allowlist/:id/disable`            | Superadmin                 | Disable a rule (`password` and, with 2FA, `code`). 409 when it would block your own address, 404 for an unknown rule                                                                                                                                                                                                                                                                                                                                                                                      |
| POST   | `/api/v1/admin/ip-allowlist/:id/delete`             | Superadmin                 | Delete a rule (`password` and, with 2FA, `code`). 409 when it would block your own address, 404 for an unknown rule                                                                                                                                                                                                                                                                                                                                                                                       |
| GET    | `/admin/sso`                                        | Superadmin                 | LDAP and SAML settings ([sso](./sso.md#settings))                                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| POST   | `/admin/sso`                                        | Superadmin                 | Save one provider's settings (`provider` = `ldap`/`saml`), including LDAP [group mapping](./sso.md#group-mapping)                                                                                                                                                                                                                                                                                                                                                                                         |
| POST   | `/admin/sso/test`                                   | Superadmin                 | Try the settings as typed and save nothing ([test connection](./sso.md#test-connection)); `password` and, with 2FA, `code`                                                                                                                                                                                                                                                                                                                                                                                |
| POST   | `/api/v1/admin/sso/:provider/enabled`               | Superadmin                 | Turn `ldap` or `saml` sign-in on or off (`enabled=true`, plus `password` and, with 2FA, `code`); 404 for another provider, 422 until the settings it needs are saved ([sso](./sso.md#settings))                                                                                                                                                                                                                                                                                                           |
| POST   | `/api/v1/admin/scim/enabled`                        | Superadmin                 | Turn [SCIM](./sso.md#scim) on or off (`enabled=true`, plus `password` and, with 2FA, `code`); 422 while SAML is off                                                                                                                                                                                                                                                                                                                                                                                       |
| POST   | `/api/v1/admin/scim/settings`                       | Superadmin                 | Choose the SCIM field that is the SAML NameID (`nameid_field`: `userName` or `externalId`, `superadmins_seen` from the page, plus `password` and, with 2FA, `code`); 409 when an account lacks it or a superadmin changed since                                                                                                                                                                                                                                                                           |
| POST   | `/api/v1/admin/scim/tokens`                         | Superadmin                 | Create a SCIM token (`name`, `expires_days`, plus `password` and, with 2FA, `code`); the answer is the only time it is shown                                                                                                                                                                                                                                                                                                                                                                              |
| POST   | `/api/v1/admin/scim/tokens/:id/delete`              | Superadmin                 | Delete a SCIM token (`password` and, with 2FA, `code`)                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| POST   | `/api/v1/admin/scim/conflicts/link`                 | Superadmin                 | [Link](./sso.md#needs-attention) accounts, all or none (`conflict=<id>:<fingerprint>` repeated, `revoke=<id>` for those whose tokens and keys go, plus `password` and, with 2FA, `code`); 409 when one changed since the page was loaded                                                                                                                                                                                                                                                                  |
| POST   | `/api/v1/admin/scim/conflicts/:id/approve`          | Superadmin                 | Give a superadmin the new sign-in identity (`seen`, plus `password` and, with 2FA, `code`)                                                                                                                                                                                                                                                                                                                                                                                                                |
| POST   | `/api/v1/admin/scim/conflicts/:id/rename`           | Superadmin                 | Settle a refused rename (`seen`, `username`, plus `password` and, with 2FA, `code`)                                                                                                                                                                                                                                                                                                                                                                                                                       |
| POST   | `/api/v1/admin/sso/groups/settings`                 | Superadmin                 | Where [groups](./sso.md#mapping-groups-to-organizations-and-teams) come from (`source`: `off`, `saml` or `scim`; `attribute` for SAML, plus `password` and, with 2FA, `code`)                                                                                                                                                                                                                                                                                                                             |
| POST   | `/api/v1/admin/sso/groups/mappings`                 | Superadmin                 | Map a group (`source`, `group`: a SAML value or a SCIM group ID, `target`: `org` or `org/team`, plus `password` and, with 2FA, `code`)                                                                                                                                                                                                                                                                                                                                                                    |
| POST   | `/api/v1/admin/sso/groups/mappings/:id/delete`      | Superadmin                 | Delete a mapping and the memberships only it gave (`password` and, with 2FA, `code`)                                                                                                                                                                                                                                                                                                                                                                                                                      |

The `/api/v1/admin/ip-allowlist` routes are audit-logged. HTMX requests get the rule list back to swap in, forms a 303
to `/admin/access-policies`. See [IP allowlist](./access-control.md#ip-allowlist).

The `/api/v1/admin/users/:username/…` actions take `password` and, with 2FA, `code`. They refuse the admin's own account
with 403, and are audit-logged. HTMX requests get 204 with `HX-Refresh`, and forms a 303 to the user page. The exception
is `password-reset-link`, which answers with the link. See [Managing accounts](./access-control.md#managing-accounts). A
suspended account's personal access tokens and OAuth app tokens get `403 {"error":"account_suspended"}` on every
endpoint.

### Audit log

`GET /api/v1/admin/audit-log` returns audit log entries, newest first, to a superadmin's session or to a superadmin's
personal access token with [`audit:read`](./access-control.md#audit-log-api). Any other account gets `403`.

| Parameter         | Meaning                                                                                                        |
| ----------------- | -------------------------------------------------------------------------------------------------------------- |
| `actor`           | A username, exact, ignoring case: the account's entries under every name it has had, and those under that name |
| `actor_id`        | The account's ID                                                                                               |
| `action`          | One action, exact, such as `repo.delete`. An unknown one matches nothing                                       |
| `since`, `until`  | RFC 3339 times; `since` is inclusive, `until` exclusive                                                        |
| `before`, `after` | An entry ID. `before` returns older entries; `after` returns newer ones, oldest first. They can't be combined  |
| `per_page`        | 30 by default, at most 100                                                                                     |

Filters combine. An unknown or repeated parameter, or a value that doesn't parse, is `400`, so a typo never returns the
whole log.

```json
[
  {
    "id": 4182,
    "created_at": "2026-12-26T14:03:11Z",
    "actor": { "id": 7, "name": "alice" },
    "action": "repo.delete",
    "target": { "type": "repo", "id": 93, "name": "website" },
    "ip_address": "203.0.113.9",
    "user_agent": "Mozilla/5.0 …",
    "metadata": { "owner": "acme" }
  }
]
```

Names are the ones at the time. `actor.id` is `null` when no account is behind the entry, such as a failed sign-in or
`cz-admin`, and once the account is deleted. An account can share a name with such an actor, so tell them apart by `id`;
`actor_id` returns only the account's own entries. `target` is `null` when the action has none. `Link: <…>; rel="next"`
names the following page, and there is no total.

To collect continuously, start with `after=0`, follow `next` while there is one, then ask again with `after` set to the
last ID you read. Entries appear there once they are 5 seconds old, so none is skipped.

## Setup & Invitations

| Method | Path             | Auth | Description                                         |
| ------ | ---------------- | ---- | --------------------------------------------------- |
| GET    | `/setup`         | --   | First-run wizard (redirects to `/` when setup done) |
| POST   | `/setup`         | --   | Submit setup form (creates superadmin, sets cookie) |
| GET    | `/invite/:token` | --   | Invitation acceptance form                          |
| POST   | `/invite/:token` | --   | Accept invitation (creates user, sets auth cookie)  |

## Git Operations (HTTP Smart Protocol)

| Method | Path                                              | Auth      | Description               |
| ------ | ------------------------------------------------- | --------- | ------------------------- |
| GET    | `/:owner/:repo/info/refs?service=git-upload-pack` | Depends\* | List refs (clone/fetch)   |
| POST   | `/:owner/:repo/git-upload-pack`                   | Depends\* | Upload pack (clone/fetch) |
| POST   | `/:owner/:repo/git-receive-pack`                  | Depends\* | Receive pack (push)       |

\*Public repos: no auth for clone/fetch; push always requires auth. Private repos: requires HTTP Basic Auth or JWT
cookie for all operations. Push requires write permission (owner or `writer`/`admin` role). Unauthenticated receive-pack
requests receive `401` with `WWW-Authenticate: Basic` challenge. Both HTTP and SSH pushes fire `push` webhooks.

## HTMX Fragments

| Method | Path                                              | Description                                                                                                                                |
| ------ | ------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------ |
| GET    | `/fragments/:owner/:repo/issues/:number/comments` | Returns rendered HTML fragment for HTMX swap                                                                                               |
| POST   | `/api/v1/markdown/preview`                        | Signed-in only. Renders the `body` form field as HTML for the editors' Preview tabs; a blank body returns a "Nothing to preview" paragraph |

### Inline edit sections

The issue, release and milestone pages edit their title, body and due date in place. Each section is a `GET` that
returns its HTML (`?mode=edit` returns the form) and a `PATCH` that saves and returns the section again. They exist for
the page's own HTMX requests rather than for API clients. A blank title is 400.

| Method    | Path                                                  | Auth          | Field         |
| --------- | ----------------------------------------------------- | ------------- | ------------- |
| GET/PATCH | `/api/v1/repos/:owner/:repo/issues/:number/title`     | -- / CanWrite | `title`       |
| GET/PATCH | `/api/v1/repos/:owner/:repo/issues/:number/body`      | -- / CanWrite | `body`        |
| GET/PATCH | `/api/v1/repos/:owner/:repo/releases/:id/title`       | -- / CanWrite | `name`        |
| GET/PATCH | `/api/v1/repos/:owner/:repo/releases/:id/body`        | -- / CanWrite | `body`        |
| GET/PATCH | `/api/v1/repos/:owner/:repo/milestones/:number/title` | -- / CanWrite | `title`       |
| GET/PATCH | `/api/v1/repos/:owner/:repo/milestones/:number/body`  | -- / CanWrite | `description` |
| GET/PATCH | `/api/v1/repos/:owner/:repo/milestones/:number/due`   | -- / CanWrite | `due_date`    |

## Auth Levels Reference

| Level      | Meaning                                                                               |
| ---------- | ------------------------------------------------------------------------------------- |
| --         | No authentication required                                                            |
| Optional   | Unauthenticated OK; authenticated users may see more data                             |
| Required   | Must be authenticated                                                                 |
| CanWrite   | Authenticated + write permission (owner, org owner, or `writer`/`admin` collaborator) |
| CanManage  | Authenticated + manage permission (owner, org owner, or `admin` collaborator)         |
| IsOwner    | Authenticated + repo owner or org owner only                                          |
| Superadmin | Instance superadmin only                                                              |
