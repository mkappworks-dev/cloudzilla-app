# Command palette: recents still contradict the scope

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 14 re-score (audit.md, "Wave 14 re-score"): Codex finding 31; Claude shard 4 (finding 14) and shard 7 (27). States `command-palette`, `w14-command-palette-typed`.

## Problem

With the scope chip on `acme-labs/silent-quill` and "Search this repository…" as the prompt, the first section is "Recent across Cloudzilla" with other repositories. With "iss" typed, the highlighted row searches all of Cloudzilla while Issues is repository-scoped. Ticket 188 relabelled the section but the scope still reads two ways.

## Scope

- In repository scope, recents from this repository come first or the section is hidden
- The default typed action searches the scope the chip names

## Acceptance criteria

- [ ] Nothing in the palette contradicts the scope chip
- [ ] Mock and real match in both themes
