# Unknown search type falls back silently

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 12 re-score (audit.md, "Wave 12 re-score"): Codex finding 65 and Claude shard 4 finding 5 (`search-unknown-type`).

## Problem

An unsupported `type=` shows "Showing all results" with no word that the type was ignored.

## Scope

- A notice names the ignored type and lists the valid ones

## Acceptance criteria

- [ ] The page says the type was not recognised
- [ ] Mock and real match in both themes
