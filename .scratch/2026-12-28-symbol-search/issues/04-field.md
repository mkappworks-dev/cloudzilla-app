# 04: The field on the code pages

Created: 2026-12-28
Category: enhancement
Status: ready-for-agent
Blocked by: 03

Spec: [../spec.md](../spec.md)

## What to build

- `symbols.js` asks for the repository's names and draws the second group, its notes and "more".
- Cmd-Enter and Ctrl-Enter; the selected row stays selected when rows arrive.

Stream 40 (`feat/file-outline`) regroups the buttons in `blob.templ`'s header and takes the shortcut `o`. Leave the button
where that stream puts it.

## Acceptance criteria

- [ ] Works on a file, blame, a commit, a comparison (with a fork too) and a pull request's files
- [ ] An answer to an older text is never shown
- [ ] Works by keyboard alone and with a screen reader
