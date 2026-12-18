# Closing a pull request is red, closing an issue is not

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 12 re-score (audit.md, "Wave 12 re-score"): Codex finding 48 and Claude shard 3 finding 3 (`pull-close-dialog`, `issue-close-dialog`).

## Problem

Both dialogs say the item can be reopened, but the pull request dialog confirms with the destructive red button and the issue dialog with the neutral primary one.

## Scope

- Both reversible close confirmations use the same non-destructive style

## Acceptance criteria

- [ ] Pull request and issue close dialogs match in both themes
- [ ] Destructive red stays for irreversible actions only; mock and real match
