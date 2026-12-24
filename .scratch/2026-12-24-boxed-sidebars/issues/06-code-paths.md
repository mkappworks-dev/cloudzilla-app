# The path keeps its place on folder, file and blame pages

Created: 2026-12-24
Category: enhancement
Status: done
Blocked by: 05

Spec: [../spec.md](../spec.md). Mocks: `tree.html`, `blob.html`, `blob.html?state=lfs`, `blob.html?state=markdown`, `blame.html`.

## What to build

In `tree.templ`, `blob.templ` and `blame.templ`, move the breadcrumb into the toolbar beside the branch picker, starting at the repository name. The file card's header shows lines and size instead of the path.

## Acceptance criteria

- [x] From `lg` the branch picker is at the same spot on the Code, folder, file and blame pages
- [x] The three pages build the path the same way, and its last part is the `h1`'s current item
- [x] A long path wraps without pushing the buttons off the page
- [x] Git LFS, binary and Markdown files still show their own header controls
- [x] Switching branch keeps the path
- [x] Matches its mocks in light and dark at 1440, 820 and 390, with no sideways scroll
