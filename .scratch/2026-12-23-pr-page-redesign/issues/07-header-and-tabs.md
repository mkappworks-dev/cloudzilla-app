# Pull request header, status line and sticky tabs

Created: 2026-12-23
Category: enhancement
Status: ready-for-agent
Blocked by: 02

Spec: [../spec.md](../spec.md).

## What to build

Every pull request tab has the same header at the same height: title, a sentence saying who wants to merge what, then
one status line with Stack, CI and Blocked. The tabs sit in a box and stay on screen while the page scrolls, and all
five fit on a phone.

## Scope

- `pull_chrome.templ`: replace the Stack row and the blocker strip with the status line. A lone CI status joins the
  line above.
- **Stack 2 of 3** is a button that opens the list of members, on every tab. **Blocked** names the only blocker and
  links to the merge box or Checks; with several it reads “Blocked: Conflicts with main +2” and opens the list, naming
  one that must be fixed before one that only waits. Red when something must be fixed, plain when only waiting. A
  draft with nothing else wrong has none.
- Box the tabs with the new icons. Below `xl` the icons and line counts go; below `sm` only names stay (“Files” for
  “Files changed”); the row scrolls if it still doesn't fit.
- The tab row sticks to the top. Anchors (`#thread-`, `#comment-`) and sticky file headers must clear it.
- The menus work without JavaScript, or their links are reachable elsewhere on the page.

## Acceptance criteria

- [ ] The header is the same height on all five tabs of one pull request
- [ ] At 390px all five tabs are visible without scrolling
- [ ] Following a thread or comment link leaves its first line below the sticky tabs
- [ ] The order and the naming of blockers have component tests; `docs/pr-merge.md` (blocker strip) and
      `docs/stacked-prs.md` (Pages) are updated
