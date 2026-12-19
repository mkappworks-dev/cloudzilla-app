# List filters fill the first phone screen

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 13 re-score (audit.md, "Wave 13 re-score"): Codex finding 29 and Claude shard 1 finding 8 (`issues`, `issues-closed`, `pulls`, `my-pulls`, `issues-label-menu` at 390).

## Problem

At 390 six or seven filter buttons wrap into three rows above the first result, with Sort alone on the last row.

## Scope

- Below `sm` the filter menus collapse into one "Filters" button with the active count, next to Sort

## Acceptance criteria

- [ ] At 390 the first list row is visible without scrolling in both themes
- [ ] Active filters stay visible as chips; mock and real match
