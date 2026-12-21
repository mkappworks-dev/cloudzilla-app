# Organizations list includes the personal account; bare initials for people

Created: 2026-12-22
Category: bug
Status: ready-for-agent

From the wave 15 re-score (audit.md, "Wave 15 re-score"): Codex findings 38 and 82; Claude shard 1 (5), shard 2 (13 and
33), shard 4 (4), shard 6 (26) and shard 7 (1 and 2). States `organizations`, `w15-org-row-menu`, `profile`,
`discussions`, `project-board`, `w12-repo-pulls-markers`, `w13-pull-metadata-open`.

## Problem

"Your organizations" lists the personal account first. Groups of people show as initials only: two "A" circles on one
card, "Z S Z" on a discussion, "F" beside a pull request with no word for reviewer. Many carry accessible names, but
nothing visible, and touch has no hover.

## Scope

- The personal account leaves the organizations group
- Single people show a handle where there is room; groups open a list of names
- A list row says what its avatar means ("Reviewer")

## Acceptance criteria

- [ ] Two people with the same initial can be told apart by touch
- [ ] Mock and real match in both themes
