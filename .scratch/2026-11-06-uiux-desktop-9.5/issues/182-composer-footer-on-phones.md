# Comment footer hint wraps a word per line on phones

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 13 re-score (audit.md, "Wave 13 re-score"): Codex finding 30; Claude shards 1 (finding 8) and 6 (finding 4). States `issue`, `issue-closed`, `w13-issue-metadata-open` at 390.

## Problem

The composer footer keeps "Markdown supported · drop files to attach" beside the Reopen and Comment buttons, so at 390 the hint is a column of single words.

## Scope

- Below `sm` the hint takes its own row above the buttons (as the no-JavaScript layout already does)

## Acceptance criteria

- [ ] At 390 the hint reads in one or two lines in both themes
- [ ] Mock and real match
