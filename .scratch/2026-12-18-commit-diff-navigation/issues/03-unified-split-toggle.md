# Unified / split toggle on commits

Created: 2026-12-18
Category: enhancement
Status: ready-for-agent
Blocked by: 02

Spec: [../spec.md](../spec.md). Waits for `feat/phone-layouts` (changes `diff_table.templ` and the diff CSS).

## Scope

- Move `prSplitRows`, `prSplitCellData`, `prSplitRow` and the plain split cell into `components` (`DiffSplitRows`,
  `DiffSplitTable`); `pr_files.templ` calls them, with its output byte-identical (prove with a render compare).
- `CommitFileDiff` renders `.diff-unified` and `.diff-split` bodies; an added or deleted file's split body is one column.
- The toolbar's Unified | Split group (Files tab markup, `max-md:hidden`), stored in `localStorage` `cz:diff-view`
  and applied before the diffs paint; the Files tab reads and writes the same key.
- Docs and the mock.

## Acceptance criteria

- [ ] Split shows deletions left and additions right; an added file stays one column
- [ ] The choice survives a reload and carries from a commit to a pull request's Files tab
- [ ] Below 768px the group is hidden and the diff is unified
- [ ] The Files tab's split HTML is byte-identical before and after the move
- [ ] Verified on mock and real page at 1440, 820 and 390, light and dark
