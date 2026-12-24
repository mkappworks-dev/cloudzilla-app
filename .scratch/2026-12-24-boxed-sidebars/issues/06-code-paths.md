# The path keeps its place on folder, file and blame pages

Created: 2026-12-24
Category: enhancement
Status: ready-for-agent
Blocked by: 05

Spec: [../spec.md](../spec.md). Mocks: `tree.html`, `blob.html`, `blob.html?state=lfs`, `blob.html?state=markdown`, `blame.html`.

## What to build

In `tree.templ`, `blob.templ` and `blame.templ`, move the breadcrumb into the toolbar beside the branch picker, starting at the repository name. The file card's header shows lines and size instead of the path.

## Acceptance criteria

- [ ] From `lg` the branch picker is at the same spot on the Code, folder, file and blame pages
- [ ] The three pages build the path the same way, and its last part is the `h1`'s current item
- [ ] A long path wraps without pushing the buttons off the page
- [ ] Git LFS, binary and Markdown files still show their own header controls
- [ ] Switching branch keeps the path
- [ ] Matches its mocks in light and dark at 1440, 820 and 390, with no sideways scroll
