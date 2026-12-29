# UI mockups

Static HTML mocks of the shipped UI, served by a zero-dependency Node server. They use the app's own design tokens and
Tailwind v4 classes, so a class that works here works in a `.templ` file.

```sh
make mockups            # http://localhost:4000, PORT=4100 make mockups to change it
node mockups/server.js  # same, without the Tailwind CLI check
```

Start at [`index.html`](./index.html), which lists every mock with the route it mirrors. Pages are reachable without the
extension: `/pr`, `/blob`, `/settings`.

## How it fits together

- `server.js` serves this folder and compiles `/assets/tailwind.css` on demand with the Tailwind v4 standalone CLI
  (`bin/tailwindcss`; a linked worktree falls back to the main checkout's, or set `TAILWIND=`). It rebuilds when any
  mock or `tailwind/input.css` changes.
- `input.css` imports `tailwind/input.css`, so the tokens, `@theme` and custom utilities are the app's, not a copy.
- `shell.js` renders the header, repo or account subnav, footer and theme toggle that `layout.templ` renders, and wires
  the dropdowns. Mount it with `<div id="cz-header" data-repo-tab="issues"></div>`; the options are in the file's header
  comment.
- `shell.js` also loads the app's own scripts from `static/` where one works unchanged, such as `select-enhance.js`, so
  a `<select data-select-menu>` opens the same listbox as `components.Select`.
- `mock-states.js`, loaded before `shell.js`, adds states to a page's Mock state button. States are also reachable by
  `?…=` or `#…=`; [`COVERAGE.md`](./COVERAGE.md) lists them.
- Every other script draws one component, named after it, on the pages that load it.
- **Load order.** `pull-comment.js` goes after `markdown-editor.js`, `pull-review.js` after `pull-comment.js`, and
  `pull-since.js`, `pull-compare.js` and `pull-files.js` in that order.
- `list-filter.js`, loaded by `shell.js`, gives every filter bar (`#list-filter-search` and its menus) the phone layout
  of `components.ListFilterBar`. Write the desktop row in the mock.
- For avatars, call `czAvatarStack(names, noun, showNoun)` in a page built by script, or write
  `<span data-avatar-stack="Reviewer" data-names="yuki,ada"></span>` in a static row. For formatting tools, write an
  empty `<div data-md-toolbar></div>`.

## Keeping a mock honest

A mock mirrors the `.templ` named in [`index.html`](./index.html). When a page changes, change its mock in the same PR;
copy classes from the templ rather than inventing them. Pages and states that exist in the app but have no mock are
tracked in [`COVERAGE.md`](./COVERAGE.md).

Mocks are static: interactions are plain inline JS, with no htmx or Alpine, and sample data stands in for Go template
expressions.
