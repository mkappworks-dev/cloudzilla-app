# File editors: which uploads replace files, where the commit goes

Created: 2026-12-22
Category: enhancement
Status: ready-for-agent

From the wave 15 re-score (audit.md, "Wave 15 re-score"): Codex findings 15 and 16; Claude shard 4 (33). States
`new-file-upload`, `w11-upload-files`, `new-file`, `edit-file`.

## Problem

Upload warns that existing files are replaced but the queue does not say which. "Committing to main" heads the page
before the choice between main and a new branch.

## Scope

- The queue marks files that already exist in the chosen folder
- The heading says what the edit is based on; the target shows by the commit button

## Acceptance criteria

- [ ] An upload that overwrites a file says so before the commit
- [ ] Mock and real match in both themes
