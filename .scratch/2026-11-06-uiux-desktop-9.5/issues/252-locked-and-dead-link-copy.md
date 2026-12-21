# Locked dialog and dead links: what is locked, whom to ask

Created: 2026-12-22
Category: bug
Status: ready-for-agent

From the wave 15 re-score (audit.md, "Wave 15 re-score"): Codex findings 48 and 49; Claude shard 3 (33) and shard 8
(24). States `w14-admin-mode-locked`, `admin-mode-identity-error`, `forgot-password`, `reset-password`, `verify-email`,
`invite`.

## Problem

"Confirming is locked" and "Wait until it opens again" do not say what is locked, and the time has no day. Forgot
password names an administrator; the three dead-link pages say "Ask an administrator of this instance" when no contact
is set.

## Scope

- The title names the lock ("Too many attempts") with a relative wait and the time
- Dead-link pages reuse the forgot-password contact, with what to ask for

## Acceptance criteria

- [ ] The lock says what, why and until when
- [ ] All four pages name the same contact
- [ ] Mock and real match in both themes
