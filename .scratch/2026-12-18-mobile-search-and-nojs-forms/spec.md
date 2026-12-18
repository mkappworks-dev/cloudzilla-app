# Mobile search hints and forms without JavaScript

Created: 2026-12-18
Category: bug
Status: ready-for-agent

Parent: the two leftovers of [issue-and-discussion-authoring](../2026-12-15-issue-and-discussion-authoring/spec.md)
(#414), found in its tablet/mobile and no-JavaScript checks. Docs to read first:
[htmx-patterns](../../docs/htmx-patterns.md), [list-pattern](../../docs/list-pattern.md),
[access-control](../../docs/access-control.md) (the CSRF section).

| Branch | Worktree | PR title |
| --- | --- | --- |
| `fix/search-placeholder-and-nojs-csrf` | this T3 worktree | `fix(ui): fit search hints on mobile and post forms without JavaScript` |

One PR, one commit per ticket.

## Problem Statement

- **Search hints are cut off on phones.** `components.ListFilterBar` takes the full row at 390px (about 318px of text
  after the icon and padding), but every list's placeholder is 50–65 characters. The closed issue tab shows
  "…is:closed close:" and hides `not_planned`, the one qualifier the hint exists to teach. The same happens on the
  issue, pull request, account, notification and discussion lists.
- **No form posts with JavaScript off.** CSRF is a double-submit cookie. The token reaches a plain `<form>` only
  through the layout script (`injectCSRF` in `layout.templ`), so with scripts off every `method="post"` form answers
  403 "CSRF token mismatch". #414 made the thread Reply form reachable without Alpine; it still cannot post.

## Solution

1. **Shorter hints.** Every `ListFilterBar` placeholder fits the field at 390px. One pattern: `Search, e.g. <two
   qualifiers>`. The free-text search stays named first; the qualifier list lives in `docs/list-pattern.md`, not in the
   hint.
2. **Server-rendered CSRF field.** The CSRF middleware puts the request's token in the context;
   `components.CSRFField()` renders `<input type="hidden" name="csrf_token">` from it; every server-rendered
   `method="post"` form includes it as its first child. `injectCSRF` stays for forms built in the browser and skips a
   form that already has the field, as it does today.

## Decisions (settled by default on 2026-12-18; reopen any that is wrong)

- **Shorten, don't swap.** A placeholder cannot change with CSS, and swapping it by script adds JS for a hint. One
  short string for every width.
- **The token in HTML is the same value as the cookie.** Double-submit stays the model: a page already exposes the
  cookie to its own scripts, and the field is only readable same-origin. No page that renders a form is publicly
  cached (check `Cache-Control` on the pages touched; fix any that are).
- **First request.** The middleware generates the token before the handler runs, so a first-visit page renders the
  same token as the cookie it sets.
- **Out of scope**: forms with `hx-post` and no `method="post"` (htmx sends the header), except the issue and pull
  request comment composer, which gains a plain-form path; JSON APIs, the registry, git transport.
