# Sign-in recovery: forgot password, invalid links, register

Created: 2026-12-14
Category: enhancement
Status: needs-triage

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

- [ ] Each item in Scope done
- [ ] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 7 re-score): opened by ticket 22.
