# Passkeys

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent

Stream [08](../../docs/roadmap/streams/08-passkeys.md). Docs to read first:
[access-control](../../docs/access-control.md#two-factor-authentication), [sso](../../docs/sso.md),
[configuration](../../docs/configuration.md).

| Branch          | Worktree                   | PR title                                                               |
| --------------- | -------------------------- | ---------------------------------------------------------------------- |
| `feat/passkeys` | `.worktrees/feat+passkeys` | `feat(auth): passkeys as a second factor and for passwordless sign-in` |

Written against `main` at `928dd009`.

## Problem Statement

Signing in takes a password, which can be phished, and with 2FA a typed code, which can be phished too. Confirming a
sensitive action asks for both again. Someone who loses their authenticator needs a backup code or an admin.

## Solution

A user adds passkeys in account settings. A passkey signs them in by itself, answers the 2FA prompt in place of a code,
and confirms sensitive actions. No account ever depends on one: every way in that works today keeps working.

## User Stories

1. As a user, I want to sign in with my fingerprint, face or device PIN, without a password or a code.
2. As a user with 2FA on, I want to use a passkey when I'm asked for a code.
3. As a user, I want to confirm a sensitive action with a passkey, because I may not remember my password.
4. As a user, I want to see, name and remove my passkeys, and be told by mail when one is added or removed.
5. As a user who lost their authenticator, I want to turn 2FA off with a passkey, without asking an admin.
6. As a superadmin, I want to remove a user's passkeys after a device is stolen, without touching their 2FA.
7. As an operator, I want a wrong `server.base_url` to lock nobody out, and to be told what is wrong.
8. As an operator of a company directory, I want a passkey never to replace the directory's own sign-in.

## Decisions agreed with the user (2026-12-26)

1. **Library.** `github.com/go-webauthn/webauthn`, v0.18.2 or later. No attestation is requested.
2. **Sign-in.** A passkey sign-in is complete by itself. The device must verify the user, so it already is two factors,
   and no TOTP code follows.
3. **2FA stays what it is.** Adding a passkey does not turn 2FA on. 2FA still means TOTP; where it is on, a passkey is
   accepted in place of the code. Accepted cost: a password alone still opens an account that has a passkey and no TOTP.
4. **Hostname.** The relying-party ID is the hostname of `server.base_url`, with no setting of its own, and is stored
   with each passkey.
5. **Confirming.** A fresh passkey check satisfies "Confirm it's you" by itself, for any account that has a passkey.
   Changing the password and connecting or disconnecting Google still need the password, and the TOTP code with 2FA on.
6. **LDAP and SAML accounts** use passkeys at the 2FA prompt and to confirm, never to sign in without the provider.
   Google accounts may sign in with one.
7. **Which passkeys.** Only discoverable credentials with user verification. Older security keys are refused, with the
   reason.
8. **Admin.** "Remove passkeys" is separate from "Reset two-factor". Neither signs the user out.
9. **`cz-admin remove-passkeys <username>`** is new. `reset-2fa` is unchanged, except that it says so when the account
   still has passkeys.
10. **Lost authenticator.** A passkey is accepted to turn 2FA off, and in place of the code on a password reset link.
11. **Lockout.** A passkey neither counts toward the five-attempt limit nor is blocked by it. Its routes have a per-IP
    limit of their own.
12. **Password change or reset** keeps passkeys. The mail lists them beside SSH keys and tokens.
13. **Login page.** A button. No autofill in this release.
14. **Settings.** Up to 20 per account. Adding and removing need a confirmation and mail a notice; renaming needs
    neither. There is no instance-wide switch.
15. **"Revoke tokens and keys"** on `/admin/users/{username}` deletes passkeys too: an admin presses it when an account
    was taken over, and the attacker may have added one.

## Implementation Decisions

### Relying party

- One function turns `server.base_url` into the relying party: ID = the lowercased hostname, allowed origin = scheme,
  host and port. Nothing is taken from the request's `Host`.
- **Unusable:** an IP address, a hostname without a dot (the library refuses it) other than `localhost`, or `http` on a
  host other than `localhost` or `*.localhost`. Passkeys are then off: no
  button, no options issued, every ceremony refused. The server starts and logs one warning.

| `server.base_url`              | What happens                                                                             |
| ------------------------------ | ---------------------------------------------------------------------------------------- |
| Not set                        | `http://localhost:8080`: works on that machine; elsewhere the page is at another address |
| Unusable                       | Off. `/admin/settings` and the settings card give the reason                             |
| Page opened at another address | The button is replaced by a link to the right address, compared in the browser           |
| Hostname changed               | Older passkeys are listed as made for the old hostname and are never offered or accepted |
| Changed back                   | They work again: the rows were never touched                                             |
| Only scheme or port changed    | They keep working                                                                        |

- `/admin/settings` shows a warning when passkeys are off, or when some were made for another hostname, with the count.
- Way back in for everyone, always: password, with TOTP or a backup code if 2FA is on; Google, LDAP or SAML. For an
  operator: `cz-admin reset-2fa` and `password-reset-link`, neither of which uses the relying party.

### Data

Take the next free migration number when writing it (streams 09 and 10 both plan 208).

- `passkeys`: user (cascade), credential ID (unique), public key, signature counter, AAGUID, transports, backup-eligible
  and backed-up flags, relying-party ID, name, created and last-used times.
- `users.passkey_handle`: 32 random bytes, set when the first passkey is added. This is the WebAuthn user handle. It is
  not the user ID, or a second instance on the same hostname would overwrite the first one's passkeys, and never the
  username.
- `passkey_challenges`: SHA-256 of the challenge, purpose, user (null for sign-in), a browser nonce's hash, the
  library's session data, expiry. Used up with `DELETE … RETURNING` before anything else is checked. Expired rows are
  deleted as new ones are added.

### Ceremonies

- A challenge works once, for 5 minutes, for one purpose: `register`, `sign_in`, `second_factor`, `confirm` or
  `password_reset`. All but `sign_in` are bound to a user. A sign-in challenge is bound to the browser by an HttpOnly
  cookie.
- `PasskeyService` owns all of it. Its result names the user and the passkey, and it starts no session itself.
- A signature counter that doesn't advance, when either value is above zero, refuses the attempt and is audited as
  `user.passkey.clone_suspected`. Synced passkeys always report zero.
- An unknown credential, a wrong hostname and a bad signature give the visitor one message; the log says which.

| Route                                       | Who                            | Purpose                                          |
| ------------------------------------------- | ------------------------------ | ------------------------------------------------ |
| `POST /api/v1/auth/passkey/options`         | Anyone                         | Sign-in challenge                                |
| `POST /auth/passkey`                        | Anyone                         | Form post of the answer and `next`; signs in     |
| `POST /api/v1/auth/passkey/2fa-options`     | Holder of `cz_totp_pending`    | Challenge for `/auth/2fa`                        |
| `POST /api/v1/auth/passkey/reset-options`   | Holder of a live reset link    | Challenge for the reset form                     |
| `POST /api/v1/user/passkeys/confirm-options` | Session                       | Challenge for a confirmation                     |
| `POST /api/v1/user/passkeys/options`        | Session, confirmed             | Creation options                                 |
| `POST /api/v1/user/passkeys`                | Session, creation challenge    | Stores the passkey                               |
| `PATCH /api/v1/user/passkeys/{id}`          | Session                        | Renames                                          |
| `POST /api/v1/user/passkeys/{id}/remove`    | Session, confirmed             | Removes. Not `DELETE`: htmx would put the password in the URL |
| `POST /api/v1/admin/users/{username}/remove-passkeys` | Superadmin, confirmed | Removes all                                     |

Tokens can't reach any of these. All keep CSRF. `internal/middleware/setup.go` needs no change: nothing here is
reachable before setup, when no account exists.

### Meeting the other ways in

| Way in                         | With passkeys                                                                                     |
| ------------------------------ | ------------------------------------------------------------------------------------------------- |
| Password, no 2FA               | Unchanged                                                                                         |
| Password, 2FA on               | `/auth/2fa` takes a TOTP code, a backup code or a passkey                                         |
| Google                         | Unchanged. The account may also sign in with a passkey. A pending Google link still completes     |
| LDAP, SAML                     | Unchanged. A passkey sign-in is refused, naming the provider, because it would skip the directory's own check and the LDAP role mapping |
| `POST /api/v1/auth/login`      | Unchanged: still `totp_required`, takes no passkey                                                |
| `cz auth login`                | Protocol unchanged; the approval page takes a passkey as a confirmation                           |
| Personal access tokens, SSH    | Unchanged                                                                                         |
| Backup codes                   | Belong to TOTP. Adding a passkey issues none, and using one spends none                           |
| Rules requiring 2FA            | None exist. A later one should count a passkey sign-in as two factors                             |

A passkey sign-in makes the same checks as a password sign-in, in one shared place: `allow_login` (superadmins and
invited accounts pass), the IP allowlist (global middleware), suspension (`generateJWT`, told only after the passkey
verified), and `startSession`, which audits `login` with `method: passkey`. A 2FA prompt answered with a passkey adds
`second_factor: passkey`.

### Confirming

- `Confirmation` gains `Passkey`, the browser's answer as JSON in a `passkey` field. Forms and JSON bodies carry it like
  `password` and `code`, so `confirmAction` and `confirmGrant` keep their signatures and callers don't change. The JSON
  handlers that build a `Confirmation` themselves (SSH keys, signing keys, webhooks) gain the field.
- With a passkey answer, `Confirm` checks only that and touches no attempt count. A failed one is `ErrReauthFailed`.
- `ConfirmWithPassword` ignores it.
- `Factors` gains `Passkey`: the account has one for the current hostname and passkeys are on. An account without a
  password, 2FA, provider or email is no longer without a way to confirm if it has a passkey.
- The dialog, the OAuth consent page and the device approval page offer **Use a passkey** above the other factors. While
  the account is locked, that button stays.
- Turning 2FA off accepts a passkey instead of the password and code.

### Adding one

- **Add a passkey** → "Confirm it's you" → the browser's own prompt → the passkey appears in the list, named after the
  browser and system, ready to rename.
- Safari may refuse the browser prompt when too long has passed since the click. The page then shows a **Continue**
  button that starts it again with the same challenge.
- Credentials already registered are excluded, so one device isn't added twice.

### Admin, CLI and notices

- `/admin/users/{username}` shows the number of passkeys, not their names. "Remove passkeys" appears when there are any.
- Audit: `user.passkey.add`, `user.passkey.remove`, `user.passkey.clone_suspected`, `admin.user.passkeys_remove` (also
  from `cz-admin`, with no actor ID).
- Mail on add, on remove, and when an admin removes them. The password change and reset mails list passkeys.
- A suspended account keeps its passkeys and can't use them.
- The account export leaves passkeys out, like other credentials.

### An existing bug, fixed here

`POST /settings/security/setup` replaces the stored TOTP secret even when 2FA is on, with no confirmation. A stolen
session can break the owner's authenticator, leaving only backup codes. It must refuse while 2FA is on, in the store's
`UPDATE` as well as the handler.

### Shared with other streams

- `internal/service/reauth_service.go` and `internal/handler/reauth.go`: a new field and factor, no signature change
  (09, 10 and 12 call them).
- `internal/handler/auth_page_handler.go`: the `allow_login` check moves into a shared helper (11).
- `users` gains `passkey_handle`. No new column holds a username (09).
- `admin_users.templ` and the audit actions (12). "Revoke tokens and keys" also deletes passkeys (12, 11).

## Mocks

`login.html`, `totp_verify.html`, `reset_password.html`, `account_settings.html`, `identity-dialog.js`,
`admin_user.html` and `admin_settings.html`. The Mock state button lists the states.

## Slicing

| Ticket | Slice                                                                 | Blocked by |
| ------ | --------------------------------------------------------------------- | ---------- |
| 01     | TOTP setup can't replace a live secret                                | None       |
| 02     | Relying party, tables, library, `PasskeyService`, software authenticator | None    |
| 03     | Settings: add, rename, remove                                         | 02         |
| 04     | Passwordless sign-in                                                  | 03         |
| 05     | The 2FA prompt and password reset                                     | 03         |
| 06     | "Confirm it's you", and turning 2FA off                               | 03         |
| 07     | Admin actions, `/admin/settings` warning, `cz-admin`                  | 03         |
| 08     | Docs, glossary, ADR, browser end-to-end                               | 01–07      |

## Testing Decisions

- A software authenticator in `internal/testutil` creates and signs real credentials, so every test runs the library's
  own verification. It can lie: wrong origin, hostname, challenge, user handle or counter, or no user verification.
- Each lie is refused. Each purpose is tried with every other purpose's challenge, and each answer is sent twice, once
  concurrently.
- Router tests for each way in: suspended, `allow_login` off (plain, invited and superadmin), LDAP- and SAML-linked,
  2FA on, `next` kept, during a lockout, after the hostname changes and changes back.
- `ConfirmWithPassword` refuses a valid passkey answer.
- Browser: Chromium's virtual authenticator adds a passkey, signs in, answers 2FA, confirms a deletion and removes it.
  Pages are checked in light and dark at 1440, 820 and 390.

## Out of Scope

- Browser autofill of passkeys on the login page
- 2FA with a passkey as the only second factor, and backup codes without TOTP
- Older security keys that can't store a passkey or verify the user
- Attestation, and allowing only certain authenticator models
- One passkey across several hostnames (related origins)
- Updating the name shown in a password manager after a username rename
- Passkeys in `cz` itself or in the JSON login
