# Jump to a changed file below lg

Created: 2026-12-18
Category: enhancement
Status: ready-for-agent

Spec: [../spec.md](../spec.md). Touches no diff table or diff CSS.

## Scope

- `components.FileOutline` (`internal/view/components/file_outline.templ`) and `static/file-outline.js`: below `lg`
  the summary reads "Jump to a changed file" with the count; from `lg` it still reads "Files changed".
- Below `lg`, with JavaScript, the outline is `sticky top-0` (z above the diffs, the card's background and a small shadow),
  so it stays reachable while the diffs scroll. Gated by `data-js` on the `<nav>`, set by the script.
- Once the reader has scrolled into the diffs, the closed summary shows the current file's path (the entry the script
  already marks `aria-current="location"`), truncated from the left as in the list.
- Open below `lg`, the list scrolls inside a panel capped at `60dvh`; choosing an entry closes the outline and jumps.
- Without JavaScript nothing changes: open, not sticky, above the diffs.
- `docs/code-browser.md` (Commit outline) and the mock (`mockups/commit.html`).

## Acceptance criteria

- [ ] At 390 and 820 the summary reads "Jump to a changed file" with the count; at 1440 the column reads "Files
      changed" as before
- [ ] At 390, scrolled into the third diff, the closed outline is at the top of the viewport and names that file
- [ ] Choosing an entry at 390 closes the outline and the target diff's header is visible below it
- [ ] Without JavaScript the outline renders open and not sticky
- [ ] A test renders the outline and asserts both labels and the current-path slot
- [ ] Verified on mock and real page at 1440, 820 and 390, light and dark
