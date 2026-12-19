# Discussion answer repeated four times; inline reply parent unclear

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 14 re-score (audit.md, "Wave 14 re-score"): Codex findings 56 and 57; Claude shard 3 (finding 36) and shard 6 (6). States `discussion-answers`, `w11-discussion-reply-to`, `w11-discussion-thread`.

## Problem

One accepted reply carries the banner, an "Answer" badge, "Marked as answer" and "Unmark answer"; the banner does not link to it and at 390 Unmark wraps alone. The inline reply box sits under one person's reply but is prefilled with another's mention, and it is a bare textarea unlike the main composer.

## Scope

- Show the answer state once beside Unmark; the banner links to the answer
- The inline composer names the reply it answers and uses the shared composer

## Acceptance criteria

- [ ] The answer is stated once and linked
- [ ] The inline reply names its parent
- [ ] Mock and real match in both themes
