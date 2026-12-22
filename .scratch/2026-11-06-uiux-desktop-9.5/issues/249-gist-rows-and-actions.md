# Gists: rows without file names, Delete on its own line, viewer's tabs

Created: 2026-12-22
Category: bug
Status: done

From the wave 15 re-score (audit.md, "Wave 15 re-score"): Codex findings 36, 37 and 84; Claude shard 2 (28, 29 and 31),
shard 6 (30) and shard 8 (1). States `gists`, `gist`, `w11-nojs-gist`, `w15-gist-other-owner`, `edit-gist`, `new-gist`.

## Problem

Two rows both read "Quick flush helper" and differ only by hash. At 390 Delete wraps alone under a stray divider.
Another person's gist opens under the viewer's own account and tabs; the page names its owner only in the meta line. The
code field has no visible label.

## Scope

- Rows show the first file name
- Edit and Delete share a row or a menu at 390
- The header and tabs follow the gist's owner
- A visible Contents label per file

## Acceptance criteria

- [x] Two gists with one description can be told apart
- [x] Another person's gist does not show the viewer as context
- [x] Mock and real match in both themes

## Comments

Claude (2026-12-22): rows on `/gists` and the profile's Gists tab show the first file, and the filter matches it. Another person's gist shows
its owner in the switcher and in the crumbs, which lead to their gists. The strip under the header was already Explore's
tabs, not the viewer's, and stays: a person's own tabs are drawn on their profile page, not in the header.
