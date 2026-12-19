# Re-authentication lockout leaves the button live

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 13 re-score (audit.md, "Wave 13 re-score"): Codex finding 3 and Claude shard 3 finding 7 (`admin-mode-identity-error`, `w12-admin-invite-link-created`).

## Problem

After too many wrong passwords the dialog says to try again in 15 minutes, but the submit button stays enabled with full emphasis and no time is shown. The copy also mentions a second factor the dialog does not offer.

## Scope

- While locked, disable the submit, show the time it unlocks ("Try again at 07:42"), and keep Cancel
- Mention a second factor only when the account has one

## Acceptance criteria

- [ ] A locked dialog cannot be submitted and says when it unlocks
- [ ] Mock and real match in both themes
