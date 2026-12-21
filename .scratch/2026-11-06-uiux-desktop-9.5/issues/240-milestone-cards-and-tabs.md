# Milestones: dimmed closed cards, wrapped counts on phones

Created: 2026-12-22
Category: bug
Status: ready-for-agent

From the wave 15 re-score (audit.md, "Wave 15 re-score"): Codex findings 18, 71 and 72; Claude shard 1 (34), shard 2
(37), shard 4 (22 and 23) and shard 8 (11 and 12). States `repo-milestones-closed`, `repo-milestones`, `milestones`,
`milestone`, `w15-milestone-complete`, `w15-milestones-row-menu`.

## Problem

A closed milestone gets `opacity-70` over the whole card, including "3 open", which nearly vanishes in dark. At 390 "0 /
open" breaks across lines, and Issues, Pull requests, Open and Closed read as four peers with counts under their labels.

## Scope

- Dim only the title of a closed card; open work keeps normal contrast
- Each count stays with its noun
- Kind and state are separate rows at 390

## Acceptance criteria

- [ ] In dark, a closed card's open count meets 4.5:1
- [ ] At 390 no count wraps away from its label
- [ ] Mock and real match in both themes
