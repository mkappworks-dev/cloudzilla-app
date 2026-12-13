# VoiceOver pass over repo home, a pull request and an Actions run

Created: 2026-12-13
Category: enhancement
Status: done
Blocked by: 61

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| — | — | — | polish (wave 4 findings) | S | A11y +0.1 |

## Problem

Ticket 61 named icon-only controls, gave CI status icons text and burned the axe allowlist down from 308 entries to 8,
but axe can't tell whether the pages make sense when heard. That needs a person with a screen reader.

## Scope

- With VoiceOver on macOS (Safari), walk repo home, a pull request (Conversation and Files tabs, the merge box and the
  review dialog) and an Actions run page, by rotor and by Tab.
- Record each finding: what was announced, what should have been, and where. Small fixes go in the PR that records the
  pass; anything larger becomes its own ticket.

## Acceptance criteria

- [x] The pass is recorded (findings, or "none") in a PR or a comment here
- [x] Each finding is fixed or has its own ticket

## Comments

2026-12-13 (triage): ready-for-human. Split from ticket 61, whose automated scope is done; an agent can't drive a
screen reader.

2026-12-13 (maintainer): done.
