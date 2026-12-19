# Typed delete shows no mismatch; invite dialogs

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 14 re-score (audit.md, "Wave 14 re-score"): Codex findings 78 and 79; Claude shard 5 (finding 13), shard 6 (37) and shard 7 (24). States `admin-user-delete-typed`, `w12-admin-invite-org-role`, `w11-admin-invite-dialog`, `w11-admin-create-dialog`.

## Problem

Typing "sofia-haddad" where "zoe-okafor" is required greys Delete with no message. Organization in the invite dialog is free text, so a typo fails only on submit, and Invite user and New user read as two ways to do the same thing.

## Scope

- The typed field says "Doesn't match zoe-okafor" once it has text
- Organization is a picker
- Each onboarding button says what it creates (an invite link, an account with a password)

## Acceptance criteria

- [ ] A mismatch is stated, not only shown by a disabled button
- [ ] Mock and real match in both themes
