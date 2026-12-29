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
- `shell.js` also loads the app's `static/select-enhance.js` (served by `server.js` at `/assets/select-enhance.js`), so
  a `<select data-select-menu>` opens the same listbox as `components.Select` in the app. It loads `scroll-strip.js`,
  `meta-sep.js`, `copy.js` and `popover-fit.js` the same way.
- `profile.html` and the discussion pages load the app's `static/sidebar-folds.js`, which cuts a `data-fold` list and
  adds "Show N more" or a "+N" chip.
- `code-nav.js` makes `repo.html`, `tree.html`, `blob.html` and `blame.html` browsable: it lists the files, reads
  `?path=` and swaps the page without a reload.
- `symbol-box.js` draws the box of a clicked name on `blob.html`, `blame.html`, `commit.html`, `compare.html` and
  `pr_files.html`, and the Find symbol field, which `repo.html` and `tree.html` have too. `?symbols=<state>` opens
  either in one state.
- `outline.js` draws the outline of `blob.html` from the sample's own lines. `?outline=<state>` opens it in one state.
- `wide-page.js` lets `blob.html` use the whole window from 1500px, `?wide=1`.
- `contact-box.js` draws the recovery contact box of the forgot-password, dead-link and invitation pages.
- `pull-header.js` draws the Stack and Blocked buttons of the pull request pages.
- `private-branches.js` draws the Private marks, the Invite list dialog and the dialogs that make a branch private or
  visible. `?as=admin|invited` changes who looks at it.
- `pull-comment.js` draws their "Add comment" button and the box it opens. Load it after `markdown-editor.js`.
- `pull-review.js` draws "Review changes" on every pull request page, and the review box where a page has none. Load it
  after `pull-comment.js`.
- `pull-files.js` draws the file list and tree of `pr_files.html` and filters them.
- `pull-since.js` draws its diff since the last review, `#show=changed`. Load it before `pull-files.js`.
- `pull-compare.js` draws its commit ranges, `#from=<sha>&to=<sha>`, and their menu. Load it between those two.
- `pull-threads.js` adds the extra unresolved conversations of `pr_files.html`, `#unresolved=N`.
- `avatar-stack.js` draws `components.AvatarStack`: call `czAvatarStack(names, noun, showNoun)` in a page built by
  script, or write `<span data-avatar-stack="Reviewer" data-names="yuki,ada"></span>` in a static row.
- `markdown-editor.js` and `comment-editor.js` stand in for the real editor components; `saved-replies.js` opens the
  saved-replies menu in every editor toolbar, with sample replies.
- `markdown-toolbar.js` draws the formatting tools of every editor, including the pages that write their editor inline
  (an empty `<div data-md-toolbar></div>`), and loads the app's `static/markdown-toolbar.js` for the More menu.
- `repo-import.js` draws the import form's switches and every state of its status page.
- `imported-author.js` turns the author into someone from the source of an import, `?author=outside|offered|claimed`, on
  `issues.html`, `issue_detail.html`, `pulls.html`, `pr.html`, `discussions.html`, `discussion_detail.html`,
  `releases.html` and `release_detail.html`.
- `deletion.js` draws Delete, Request deletion and their dialogs on `issue_detail.html`, `pr.html`,
  `discussion_detail.html`, the issue and pull request lists and `settings.html`.
- `mock-states.js`, loaded before `shell.js`, adds the import states or the author states to the page's Mock state
  button.
- `list-filter.js`, loaded by `shell.js`, gives every filter bar (`#list-filter-search` and its menus) the phone layout
  of `components.ListFilterBar`: the menus but Sort fold into one Filters disclosure. Mocks write the desktop row.

## Keeping a mock honest

A mock mirrors the `.templ` named in [`index.html`](./index.html). When a page changes, change its mock in the same PR;
copy classes from the templ rather than inventing them. Pages and states that exist in the app but have no mock are
tracked in [`COVERAGE.md`](./COVERAGE.md).

Mocks are static: interactions are plain inline JS, with no htmx or Alpine, and sample data stands in for Go template
expressions.
