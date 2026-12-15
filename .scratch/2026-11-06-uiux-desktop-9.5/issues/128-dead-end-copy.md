# Sign-in dead ends say "ask an administrator" without saying who or what to do

Created: 2026-12-15
Category: bug
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/wave-10-content-and-forms` | `.worktrees/fix+wave-10-content-and-forms` | — | polish (wave 10 findings) | S | Content +0.1 |

## Problem

`verify-email-signed-in` says to ask an administrator to mark the address verified, while its button goes to email settings, where the user can request a new link themselves (Claude). `invite` and `finish-sign-up` still offer Create account beside "no longer valid" with no contact shown, though forgot-password shows one (Claude, Codex). `login-wrong-password`: "Invalid credentials" on the password field only; wording and scope could say "Email or password is incorrect" (Codex).

Shot names refer to the wave 10 capture; the screenshots are not kept in the repository.

## Scope

- Verify-email copy matches the action: "Send a new link" first, administrator second.
- Show the configured contact on invite and finish-sign-up dead ends, as forgot-password does.
- Login's error is form-level, in plain words.

## Files

`verify_email.templ`, `invite.templ`, `signup.templ`, `login.templ`.

## Acceptance criteria

- [x] The states named above are fixed in light and dark at 1440
- [x] The matching page in `mockups/` changes in the same PR when the layout or copy does

## Verification

Seeded throwaway server, the named states at 1440 in light and dark, checked against the shot names above.

## Comments

2026-12-15 (wave 10 re-score): opened by ticket 22.

2026-12-15 (implementation): verify-email says "Send a new link" first and the administrator second (without SMTP it says the instance cannot send email); the dead invitation and finish-sign-up pages show the recovery contact box the forgot-password page uses; a wrong email or password is one form-level alert, "Email or password is incorrect.". The header's Create account button on those pages is left alone. Checked on a seeded throwaway server at 1440 in light and dark.
