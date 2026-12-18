# Stars empty state

Created: 2026-12-18
Category: enhancement
Status: done

From the wave 11 re-score (audit.md, "Wave 11 re-score"): Codex finding 31 and a Claude shard (`w11-stars-search`,
`w11-stars-empty-search`, `stars`).

## Problem

A user with no stars sees "No starred repositories." with or without a search, so a search reads as a miss, and the
page offers no way on.

## Scope

- With no stars at all: "You haven’t starred any repositories yet." and an "Explore repositories" link to `/explore`;
  with a search typed: "…yet, so there is nothing to search." The no-match state for a user who has stars is
  unchanged.
- `mockups/stars.html` uses the same copy; router tests cover both strings and the link.

## Acceptance criteria

- [x] `/stars` and `/stars?q=…` for a user with no stars show the two strings and the Explore link, in both themes
- [x] A search that misses among existing stars still says "No starred repositories match “…”." with Clear search

## Comments

2026-12-18 (triage): ready-for-agent.

**Claude, 2026-12-18.** Checked at 1440 and 390 on the throwaway server; `TestAccountStars_*` pass.
