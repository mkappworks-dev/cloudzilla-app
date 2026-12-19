# "1 tags", "1 forks"

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 12 re-score (audit.md, "Wave 12 re-score"): Codex finding 24 and Claude shard 1 finding 6 (`repo`, `w11-nojs-header`, `release`).

## Problem

Counts beside branches, tags and forks are not inflected, so a repository reads "5 branches · 1 tags".

## Scope

- Use `components.Count` (or the existing plural helper) for every repository count

## Acceptance criteria

- [ ] One reads singular everywhere these counts render
- [ ] Mock and real match
