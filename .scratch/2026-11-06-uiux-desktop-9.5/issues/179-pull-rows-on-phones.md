# Pull request file paths and commit titles cut short on phones

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 13 re-score (audit.md, "Wave 13 re-score"): Codex findings 7 and 23; Claude shards 2 (finding 5) and 4 (finding 1). States `pull-files`, `pull-unresolved-link-viewport`, `w12-pull-files-wrap`, `pull-commits`, `pull-commits-day-groups` at 390.

## Problem

File headers truncate paths from the end (`src/cache_appl…`), losing the file name, and pull request commit rows cut titles to a few words because the hash and two actions keep the right side. The repository history page already moves them to a second line.

## Scope

- File paths truncate from the start so the file name stays (the `threadPathLine` approach)
- Below `sm` pull request commit rows reuse the repository history layout: title on its own line, hash and actions below

## Acceptance criteria

- [ ] At 390 every file header shows its file name and commit titles read in full
- [ ] Mock and real match in both themes
