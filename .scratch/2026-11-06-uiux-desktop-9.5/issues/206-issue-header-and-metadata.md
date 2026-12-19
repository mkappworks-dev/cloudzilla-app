# Issue header on phones; metadata empty-value wording

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 14 re-score (audit.md, "Wave 14 re-score"): Codex findings 51–53; Claude shard 1 (finding 39), shard 3 (37), shard 6 (25 and 27) and shard 7 (28 and 29). States `issue`, `issue-closed`, `w11-nojs-issue`, `w13-issue-metadata-open`, `w13-new-issue-metadata-open`, `issue-edit-open`.

## Problem

At 390 "#1" wraps onto its own line at heading size, then Edit and the state pill each take a row. Metadata empty values are worded five ways: "No one assigned", "None yet", "No priority", "No milestone", "No linked PRs yet." The edited issue title has no required marker and it is unclear whether the body's Save changes saves it.

## Scope

- Keep the number with the last title word, or move it to the meta line on phones
- One empty-value pattern across the metadata
- Title and body edit save together and the title is marked required

## Acceptance criteria

- [ ] At 390 the number never sits alone on a line
- [ ] Empty metadata reads one way
- [ ] Mock and real match in both themes
