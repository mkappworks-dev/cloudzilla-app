# New pull request: errors on the wrong field

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 12 re-score (audit.md, "Wave 12 re-score"): Codex finding 43 and Claude shard 4 finding 3 (`pull-new-missing-base`, `pull-new-listing-failed`).

## Problem

A missing base shows its error under "Compare without opening a pull request" while focus and emphasis sit on the valid Head select, and the Base select is not marked invalid. When listing branches fails on the server the page says "Fix the branches above", which the user cannot do.

## Scope

- The missing-base error sits under Base, which gets `aria-invalid` and focus
- A listing failure says the branches could not be loaded and offers Retry

## Acceptance criteria

- [ ] Each error names the field or action that resolves it, in both themes
- [ ] Mock and real match
