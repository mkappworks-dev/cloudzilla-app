# 04: Commit page on the shared parts

Created: 2027-01-01
Category: enhancement
Status: done
Blocked by: 02, 03

Spec: [../spec.md](../spec.md)

## What to build

- The commit page uses the shared parts and the new route.
- `CommitFileDiff`, `FileOutline`, `commit-diff.js` and `file-outline.js`'s part for it go away where nothing else uses them.
- The Checks card becomes a button in the header that opens the list.
- The details take two lines: author, date, signature and Download, then hash, parents and checks.
- A long description is cut to five lines, with Show more.

## Acceptance criteria

- [x] Ticks stored under `cz:commit-viewed:<sha>` before this change still show
- [x] Names work on expanded lines
- [x] A link to `#diff-N` opens its file
- [x] Without JavaScript every file is open
- [x] Light and dark at 1440, 820 and 390
