# 03: Route and page

Created: 2026-12-28
Category: enhancement
Status: done
Blocked by: 02, 04

Spec: [../spec.md](../spec.md) (Reading a file, The page, Switches)

## What to build

- `GET /{owner}/{repo}/outline/{sha}` with its limit, and the fragment with every state.
- The button, column, box and sheet on the file page, the cookie, the script and `o` with its line in the `?`
  dialog.
- Headings of Markdown files.

## Acceptance criteria

- [x] `404` for a hidden commit, a missing one and each of the three switches; the parameters are in `fill`
- [x] A lookup waits for one outline at most, however many are asked for; a cancelled request gives up its place
- [x] A Markdown file keeps its outline with code navigation off
- [x] The file page sends no outline request while the outline is closed
- [x] Works by keyboard alone, and the page is unchanged without JavaScript
- [x] Checked in light and dark at 1440, 1280, 820 and 390
