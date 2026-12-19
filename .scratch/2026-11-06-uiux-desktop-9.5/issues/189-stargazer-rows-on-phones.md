# Stargazer handles break at the hyphen

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 13 re-score (audit.md, "Wave 13 re-score"): Codex finding 16 and Claude shard 1 finding 8 (`stargazers`, `stars`, `w11-stars-empty-search` at 390).

## Problem

At 390 handles like `felix-eriksen` wrap at the hyphen beside clipped bios, and the stars empty state splits Clear search across lines.

## Scope

- Handles never break (`whitespace-nowrap`, truncate the bio instead); Clear search stays on one line

## Acceptance criteria

- [ ] At 390 every handle is on one line in both themes
- [ ] Mock and real match
