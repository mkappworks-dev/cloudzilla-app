# Sign-in recovery: forgot password, invalid links, register

Created: 2026-12-14
Category: enhancement
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/admin-and-auth-polish` | `.worktrees/fix+admin-and-auth-polish` | — | polish (wave 7 findings) | S | Edge +0.2, Content +0.1 |

## Problem

1. Forgot password names an administrator with no contact; the admin warning confirms none is set (`forgot-password`, `admin-settings`; Codex).
2. Invite and finish-sign-up say the link is no longer valid with no reason and tiny secondary links; verify-email gives reasons but only "Sign in" while reset-password offers "Request a new link" (`invite`, `finish-sign-up`, `verify-email`; both).
3. Register's password rule ("At least 8 characters") is replaced by "Password is required" on error, has no username rule, and lacks the Google option login has; Register, Sign up and Create account vary (`register-invalid`; both).

Shot names refer to the wave 7 capture (spec.md, Comments, 2026-12-14).

## Scope

- Tell a signed-out user who to ask and show the configured contact when there is one.
- Give each invalid-link page its reasons and the right next step, including Resend verification email when signed in.
- Keep the rule beside the error, add the username rule, one verb, and the Google option on both pages.

## Acceptance criteria

- [x] Each item in Scope done
- [x] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 7 re-score): opened by ticket 22.

2026-12-14 (implemented): the forgot-password page already showed the configured contact, so the change is the case
without one: it now says the instance has published no contact and to ask the person who invited you, with the
administrators' names as before (a signed-out user cannot message them from Cloudzilla, which the copy admits). Invite
and finish-sign-up list the reasons a link dies and a button for the next step ("Sign in", "Request a new link"). The
invite page words the reasons as possibilities, identical for every case, because
`TestPageInvite_UnusableInvitation_HidesEmail` forbids saying which one applies (it would confirm that an address has an
account).
Verify-email's expired and invalid pages say what to do for the viewer's state and, signed in with outgoing email
available (`VerifyEmailData.CanResend`), show Resend verification email as a plain POST to the settings route, which
redirects back to settings. Register keeps the password rule beside the error by dropping `data-field-hint` (the
stylesheet hides a hint once its field has an error), adds a username rule hint, and both sign-up cards end with the
Google option the sign-in card has. "Create account" is the one verb: the header button said "Register" and the sign-in
card's link "Create one"; the email-first button stays "Continue" because it does not create the account yet.
