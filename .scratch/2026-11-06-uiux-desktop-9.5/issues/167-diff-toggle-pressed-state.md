# Diff toggles: pressed state is a faint grey shift

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 12 re-score (audit.md, "Wave 12 re-score"): Codex finding 51 and Claude shard 6 finding 7 (`w12-commit-split`, `w12-pull-files-wrap`, `pull-files-expanders`).

## Problem

Unified/Split, Wrap lines and Expand all mark their pressed state with a small background change that is hard to see, especially in dark, and differs between widths.

## Scope

- One pressed style for every diff toggle: stronger fill plus a check or inset outline, the same at every width

## Acceptance criteria

- [ ] Pressed and unpressed are distinguishable at 3:1 in both themes
- [ ] `aria-pressed` matches; mock and real match
