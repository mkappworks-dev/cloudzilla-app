# Review dialog intro and blank verdict; back-to-back diff expanders

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 14 re-score (audit.md, "Wave 14 re-score"): Codex findings 20 and 21; Claude shard 4 (findings 26 and 27) and shard 6 (35). States `review-dialog-open`, `pull-files-review-menu`, `w12-review-dialog-rejected`, `pull-files-expanders`, `pull-files-expanded-viewport`.

## Problem

The review dialog opens with "Start a review from a line comment on the Files tab to hold comments until you submit…", self-referential on the Files tab, and Submit review looks ready with a blank summary until the rejection says "A comment needs a summary." One gap of about 53 lines shows two expander rows back to back ("20 more lines below", "20 more lines above"), which reads as two gaps.

## Scope

- A short intro that says what to do here ("Add a summary and choose a verdict")
- Say before submitting that a Comment verdict needs a summary; the error says what to do
- One expander row per gap with up, down and expand-all

## Acceptance criteria

- [ ] The dialog explains the summary rule before submit
- [ ] Each gap has one expander row
- [ ] Mock and real match in both themes
