# Drafts counted two ways; Checks filter with no row status

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 14 re-score (audit.md, "Wave 14 re-score"): Codex findings 16 and 17; Claude shard 5 (finding 9) and shard 7 (2). States `w12-repo-pulls-markers`, `w12-my-pulls-markers`, `my-pulls`, `w11-repo-pulls-checks-menu`, `w11-my-pulls-ci-failing`.

## Problem

The repository list keeps drafts under a Draft tab and leaves them out of Open; the account list counts a draft inside Open with a badge. The Checks filter offers Passing, Failing and Pending, but rows show no check status and pull requests with no checks match none of the choices.

## Scope

- Drafts are counted the same way on both lists
- Each row shows its check state with a word or accessible name
- The Checks menu offers "No checks"

## Acceptance criteria

- [ ] A draft counts the same on the repository and account lists
- [ ] Every row with checks shows their state
- [ ] Mock and real match in both themes
