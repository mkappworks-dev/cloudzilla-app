# Repository home on phones: tree twice, Clone alone, clipped table

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 14 re-score (audit.md, "Wave 14 re-score"): Codex findings 24, 33 and 34; Claude shard 1 (finding 15), shard 6 (20) and shard 7 (12). States `w12-tree-files-open`, `w12-blob-files-open`, `repo`, `tree`, `home` at 390.

## Problem

With Files open at the root the tree and the table list the same entries, so a phone reader scrolls the listing twice. Clone wraps onto its own line under Go to file and Add file. The dashboard repositories table clips the Language column ("Pythor").

## Scope

- Opening Files on a phone replaces the listing instead of stacking above it, or Files is hidden where the table already lists the directory
- Clone joins the Add file row
- The dashboard table drops or wraps Language below `sm`

## Acceptance criteria

- [ ] At 390 the directory is listed once and no column is clipped
- [ ] Mock and real match in both themes
