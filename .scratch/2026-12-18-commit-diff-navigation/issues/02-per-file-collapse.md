# Per-file collapse with large files collapsed

Created: 2026-12-18
Category: enhancement
Status: ready-for-agent

Spec: [../spec.md](../spec.md). Waits for `feat/phone-layouts` (changes `diff_table.templ`).

## Scope

- `fragments.CommitFileDiff(f, id, collapsed)`: `<details class="diff-file" id=…>` with `open` unless collapsed; the
  header (caret, path as `DiffFileHeader` shows it, `+n −n` or "binary") is the `<summary>`. A collapsed-by-default
  file adds "Large diff · N lines" to the header.
- `view.LargeDiffLines = 400` and `view.CollapseByDefault(f service.FileDiff) bool` (more than 400 added + deleted;
  never binary or empty). Unit-tested at 400 and 401.
- A toolbar above the diffs on the commit page with Collapse all / Expand all (one button whose label follows the
  state; hidden without JavaScript).
- A jump to `#diff-N` (outline click, `hashchange`, page load with a hash) opens that `<details>` first.
- The commit page wraps the grid in `id="diff-root"` for tickets 03 and 04.
- Docs and the mock.

## Acceptance criteria

- [ ] A 401-line file renders collapsed with "Large diff · 401 lines"; a 400-line file renders open
- [ ] Clicking a header collapses and expands it, with and without JavaScript
- [ ] Collapse all / Expand all switches every file; the label follows
- [ ] Opening `…/commit/<sha>#diff-3` where file 3 is collapsed shows it expanded
- [ ] The edit and edit-preview diffs are unchanged
- [ ] Verified on mock and real page at 1440, 820 and 390, light and dark
