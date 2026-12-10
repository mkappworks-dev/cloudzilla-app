# 03: Palette front end, pages, recents and the header search button

Created: 2026-12-10
Category: enhancement
Status: ready-for-agent

Spec: [spec.md](../spec.md) (Modes, Scope, Navigation only, One search box, Keys, Recents, Front end)

**What to build:** the ⌘K palette rebuilt on `static/command-palette.js`, with the client-only parts working end to end: scope chip, `>` pages, recents, the keys, and the header search field turned into the palette's opener. The server modes in 04 and 05 plug into it.

**Blocked by:** None (can start immediately).

- [ ] The inline script leaves `command.templ`; the palette is a native `<dialog>` with a combobox input and `aria-activedescendant`, loaded through `assets.URL`
- [ ] Rows are found at use time, so rows swapped in later work with the keys
- [ ] Scope from the page (repository, owner or none) shown as a chip; Backspace on an empty field widens; Tab on a
      repository, user or org row narrows to it; Tab on Issues, Pull requests, Your issues or Your pull requests switches
      to `#`, on a repository's Code to `/`; on any other row Tab does nothing and focus stays in the field
- [ ] A "Pages" group of navigation only (no creation items) plus Toggle theme; repository tabs follow the subnav's
      gates; `>` lists only this group
- [ ] The header search field becomes a button styled like it, with the `⌘K` / `Ctrl K` hint inside, hidden below
      `md`; clicking it, `/` outside a text field, and ⌘/Ctrl+K open the palette
- [ ] With a query, the first row is the query itself ("Search all of Cloudzilla" → `/search?q=`), highlighted, so
      Enter searches for the typed value; ↓ moves into results; not in `/` or `>` modes
- [ ] An exact match (repository `owner/name`, user or org name, `#number`; case-insensitive; never pages or files)
      starts highlighted instead of the query row; recomputed on every edit, overridden by an arrow key
- [ ] The `/search` page keeps its own field and suggestion dropdown; the header no longer uses `topnavSearch`
- [ ] Recents: last 8 repositories, issues and pull requests visited, in `localStorage` keyed by user id; none when signed out; cleared on sign-out; storage failures ignored
- [ ] ↑/↓ wrap, Enter opens, ⌘/Ctrl+Enter opens in a new tab, Esc closes; state resets on open, not on `close` (Chrome can fire `close` after a quick reopen)
- [ ] Browser check of each key and the scope chip in light and dark, at 1440 and phone width
- [ ] `mockups/COVERAGE.md` no longer lists the command palette as unmocked
