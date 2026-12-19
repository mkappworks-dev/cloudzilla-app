# Recovery pages offer email the instance cannot send

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 13 re-score (audit.md, "Wave 13 re-score"): Codex finding 8 and Claude shard 2 finding 1 (`forgot-password`, `reset-password`, `verify-email`, `finish-sign-up`, `verify-email-signed-in`).

## Problem

Forgot password says this instance cannot send email, yet the invalid-link pages offer "Request a new link" and "Not getting the email?". The three invalid-link pages also use different titles, eyebrows and button weights.

## Scope

- When mail is off, the invalid-link and verify pages say to ask an administrator for a new link instead of offering email
- One invalid-link layout and wording shared by reset, verify and finish sign-up

## Acceptance criteria

- [ ] No page offers email when the instance cannot send it
- [ ] The three invalid-link pages match; mock and real match in both themes
