# Blame: author and date gone at 390

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 12 re-score (audit.md, "Wave 12 re-score"): Codex finding 5 and Claude shard 1 finding 3 (`blame` at 390, both themes).

## Problem

Ticket 144 gave the code the phone width, but the attribution column now shows only a hash. Who changed a line and when are the reason to open blame.

## Scope

- Below `sm` each run of lines gets a full-width header with author, relative date, hash and subject above the lines

## Acceptance criteria

- [ ] At 390 each blame run names its author and date
- [ ] 820 and 1440 unchanged
- [ ] Mock and real match in both themes
