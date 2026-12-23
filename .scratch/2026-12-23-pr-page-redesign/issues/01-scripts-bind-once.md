# Pull request scripts can run twice

Created: 2026-12-23
Category: enhancement
Status: ready-for-agent

Spec: [../spec.md](../spec.md).

## What to build

Nothing changes on screen. The scripts behind the pull request pages can be loaded, thrown away and loaded again
without leaving listeners behind, so later tickets can replace page content in place.

## Scope

- Window and document listeners today: the description fold in `pull_detail.templ` (3), `revealHash` and `alpine:init`
  in `pr_files.templ`, `diff-line-ranges.js` (5), `diff-threads.js` and `diff-wrap.js` (1 each).
- Each either lives on an element inside `#main-content`, so it goes with the page, or binds once for the document and
  looks its elements up when it runs.
- Move an inline script to a file in `cmd/server/frontend/static/` only where that makes it simpler.
- Add the rule to `docs/htmx-patterns.md`. New scripts in tickets 17, 14 and 19 follow it.

## Acceptance criteria

- [ ] Swapping `#main-content` with itself ten times leaves the same number of window and document listeners as one
      load
- [ ] After a swap these still work once per action: description fold, thread links, dragging over lines, moving
      threads between Unified and Split, line wrap
- [ ] A full page load behaves as before
