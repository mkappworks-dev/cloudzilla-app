# 18. No account depends on a passkey

Status: accepted, 2026-12-26

## Context

A browser ties a passkey to a hostname, and Cloudzilla takes that hostname from `server.base_url`. Operators change that
setting: they move from `localhost` to a domain, rename the server, or mistype it. Every passkey then stops working at
once, for everybody, superadmins included. Nothing on the server can move a passkey to another hostname.

## Decision

- **A passkey is always an extra way.** Adding one never turns the two-factor prompt on, never removes the password and
  never becomes the only thing that signs an account in.
- **Only TOTP asks for a second factor.** With TOTP on, a passkey is accepted in place of the code, and the code keeps
  working.
- **A passkey for another hostname counts as no passkey.** It stays stored and listed, and works again if the hostname
  comes back.
- **A base URL that can't have passkeys turns them off.** The server starts, warns in the log and on the admin settings
  page, and every other sign-in is unchanged.

## Considered options

- **Adding a passkey turns two-factor on.** After a hostname change, those users would be asked for a factor that no
  longer exists, and only `cz-admin` could let them in.
- **Accounts with only a passkey.** The same lockout, with no password to fall back on.
- **A setting for the relying-party ID**, separate from the base URL. One more value to get wrong, and browsers accept
  only the page's own hostname or a parent of it anyway.
- **Refusing to start on an unusable base URL.** Instances on a plain IP address or http work today, and would break on
  upgrade for a feature they don't use.

## Consequences

A user who adds a passkey but not TOTP is still protected by the password alone on that way in. An account made by a
provider that is later turned off, on an instance without email, can confirm changes with its passkey and with nothing
else; such an account had no way to confirm at all before. An instance that wants phishing-resistant sign-in only can't
enforce it: that needs a policy of its own, and an answer for the hostname change.
