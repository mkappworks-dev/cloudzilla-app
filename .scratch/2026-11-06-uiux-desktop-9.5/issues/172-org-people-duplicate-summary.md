# Org People repeats every member

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 12 re-score (audit.md, "Wave 12 re-score"): Codex finding 63 and Claude shard 3 finding 8 (`org-people`, `w12-org-people-search`, `w12-org-people-search-empty`, `w12-org-people-owners`).

## Problem

The People tab shows the member list and, beside or below it, the overview's avatar summary of the same members, which stays unfiltered beside "No members match."

## Scope

- The avatar summary renders on the Overview tab only

## Acceptance criteria

- [ ] The People tab lists members once and nothing contradicts a filter
- [ ] Mock and real match in both themes
