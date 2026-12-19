# Command palette: squeezed prompt, Recent outside the scope

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 13 re-score (audit.md, "Wave 13 re-score"): Codex finding 47 and Claude shard 3 finding 8 (`command-palette`).

## Problem

At 390 the scope badge and ESC keycap cut the prompt to "Search this reposi". The palette says it searches this repository while Recent lists other repositories.

## Scope

- Below `sm` the scope sits on its own line and ESC becomes a close button
- Recent is labelled as recent across Cloudzilla (or filtered to the scope)

## Acceptance criteria

- [ ] At 390 the full prompt is visible
- [ ] Recent never contradicts the scope label; mock and real match in both themes
