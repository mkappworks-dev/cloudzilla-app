# Pulse captions, contributors at 390, operator-only advisory copy

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 14 re-score (audit.md, "Wave 14 re-score"): Codex findings 41 and 42; Claude shard 1 (findings 13, 20 and 22), shard 4 (25) and shard 5 (2 and 24). States `pulse`, `pulse-zero-lines` at 820, `contributors-zero-lines` at 390, `dependencies`, `repo-dependencies`.

## Problem

At 820 Pulse cuts "Pull requests opened per wee" and "peak (", and mixes 30-day and all-time windows. At 390 contributors keep a green "+50" without its "Lines" heading. The advisory notice tells every viewer to run `cz-admin advisories sync`.

## Scope

- Captions wrap at 820 and every card names its window
- Line totals keep a label at 390
- Viewers without server access get a plain "advisory data is not set up" notice; the command shows to site admins only

## Acceptance criteria

- [ ] No caption is clipped at 820
- [ ] Only site admins see the command
- [ ] Mock and real match in both themes
