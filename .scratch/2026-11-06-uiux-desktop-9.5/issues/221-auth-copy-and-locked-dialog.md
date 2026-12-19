# Auth header, dead-link titles and the locked identity dialog

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 14 re-score (audit.md, "Wave 14 re-score"): Codex findings 81–83; Claude shard 3 (findings 32–35), shard 4 (32–34) and shard 7 (25). States `login`, `register`, `login-wrong-password`, `reset-password`, `verify-email`, `finish-sign-up`, `forgot-password`, `verify-email-signed-in`, `w14-admin-mode-locked`.

## Problem

The signed-out header offers Sign in on the sign-in page and Create account on registration. The three dead-link pages share "This link isn't valid" without naming the link, and say "ask the person who runs it" where forgot-password names the administrator; a signed-in admin on verify-email is told to ask an administrator. The locked dialog still reads "Confirm it's you" and asks for a password it will not take, with no other way out.

## Scope

- The header hides the link to the current page
- Dead-link titles name the link ("This reset link isn't valid") and use one admin-contact wording
- An admin on verify-email can verify from the admin page
- The locked dialog is titled for the lock and offers sign out or recovery

## Acceptance criteria

- [ ] No auth page links to itself
- [ ] The three dead-link pages and the locked dialog name their state
- [ ] Mock and real match in both themes
