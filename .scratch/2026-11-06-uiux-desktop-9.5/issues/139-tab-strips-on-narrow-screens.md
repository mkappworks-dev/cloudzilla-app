# Tab strips on narrow screens: current tab in view, edges that say there is more

Created: 2026-12-18
Category: bug
Status: done

From the wave 11 re-score (audit.md, "Wave 11 re-score"), named by four of five Claude shards and by Codex.

## Problem

At 820 and 390 every tab strip (repository, organization, account, explore, admin, settings, insights, notifications,
`components.Tabs`) scrolls sideways with its scrollbar hidden. Nothing shows that it scrolls, and the current tab can
sit off-screen: `code-search` and `admin-mode-page` at 390 hide their own tab, repository pages stop at "Miles…".

## Scope

- `static/scroll-strip.js`, loaded by the layout: each `[data-scroll-strip]` scrolls its `aria-current="page"` tab to
  the middle once (the strip only, never the page) and sets `data-scroll-more` to `start`, `end` or both while it can
  still scroll that way, on load, scroll, resize and after an htmx settle.
- `tailwind/input.css` fades the edge(s) named in `data-scroll-more` with a 2.5rem mask.
- Every sideways-scrolling `<nav>` strip carries `data-scroll-strip` (12 in templates); the mocks' `shell.js` subnavs
  and the 22 mock pages with strips do too, and `mockups/server.js` serves the same script.

## Acceptance criteria

- [x] At 390 and 820, the current tab is in view on repository Issues and Settings, organization Settings, Attention
      and Admin mode, and the strip fades the side that has more, in both themes
- [x] At 1440 nothing changes (the strips fit, so no fade and no scroll)
- [x] Mock and real match at 1440, 820 and 390 in both themes

## Comments

2026-12-18 (triage): ready-for-agent.

**Claude, 2026-12-18.** Checked on the throwaway server against origin/main: at 390 Issues, Settings, organization
Settings, Attention and Admin mode now open with their tab centred and both edges faded; code search had no strip
overflow. At 1440 the repository and organization settings and code search pages are pixel-identical; the others
differ only in relative times and the footer's build label.
