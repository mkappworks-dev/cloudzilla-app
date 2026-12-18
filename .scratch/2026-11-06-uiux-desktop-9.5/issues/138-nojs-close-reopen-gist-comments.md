# Close, Reopen and gist comments without JavaScript

Created: 2026-12-18
Category: bug
Status: done

From the last comment on ticket 02 of
[mobile-search-and-nojs-forms](../../2026-12-18-mobile-search-and-nojs-forms/issues/02-csrf-field-without-javascript.md)
(#417): three controls still need JavaScript.

## Problem

- The issue composer's **Close issue** opens a `<dialog>` by script, so with JavaScript off it does nothing.
- **Reopen issue** is an `hx-patch` button, so it does nothing either.
- The **gist comment** form is `hx-post` only, so it submits as a GET and saves nothing.

## Scope

- Follow #417: the server-rendered `CSRFField` and a non-htmx post that answers `303` to an anchor.
- `POST /api/repos/{owner}/{repo}/issues/{number}/state` (form `state`, `reason`), answering `303` to `#event-<id>`
  for the new timeline event (`#comments` when the state was already set). `IssueService.SetStateWithEvent` returns the
  event's ID. Timeline events gain `id="event-<id>"`.
- The composer's buttons submit the composer form with `formaction` to that endpoint, inside `<noscript>`: Close comes
  with a reason select (As completed, As not planned), Reopen alone. The script-only buttons carry `js-only`, which a
  `<noscript>` style in the layout hides, so with JavaScript on nothing changes.
- The gist composer gets `method="post"` and `action`; `CreateGistComment` answers a plain form post with `303` to
  `/gists/{id}#comment-<id>`. The htmx path is unchanged.
- A typed comment is not posted by Close or Reopen, as with JavaScript on.
- Mocks: `issue_detail.html` and `issue_detail_closed.html` carry the same `<noscript>` markup.

## Acceptance criteria

- [x] With JavaScript off on a throwaway server: Close as not planned, Close as completed, Reopen and a gist comment
      each answer `303` and land on their anchor; before the change none of them did anything
- [x] With JavaScript on, the issue page (open and closed) and the gist page look the same before and after at 1440,
      820 and 390 in both themes, and Close (dialog), Reopen and a gist comment still work through htmx
- [x] Router test for the state endpoint (303 and anchor, reason stored, outsider refused, bad reason 400) and the gist
      form post (303 and anchor, htmx path unchanged)
- [x] Docs: `docs/api-reference.md`, `docs/access-control.md`

## Comments

2026-12-18 (triage): ready-for-agent.

**Claude, 2026-12-18.** With JavaScript off on a throwaway server (seeded `cz-admin seed --users 12 --orgs 2 --repos
10`), on origin/main none of the four posted anything: Close and Reopen sent no request and the gist comment submitted
as a GET (`?body=…`). Now each answers `303` and lands on its anchor:

| Flow                    | Before                  | After                                         |
| ----------------------- | ----------------------- | --------------------------------------------- |
| Close as not planned    | no request, still open  | `303` → `#event-32`, closed, `not_planned`    |
| Reopen                  | no request, stays closed | `303` → `#event-33`, open                     |
| Close as completed      | no request, still open  | `303` → `#event-34`, closed, `completed`      |
| Gist comment            | GET `?body=…`, not saved | `303` → `#comment-3`, saved                   |

With JavaScript on, Close through the dialog, Reopen and a gist comment still send their htmx requests (`PATCH` and
`POST`) before and after. The open issue, closed issue and gist pages at 1440, 820 and 390 in both themes match
origin/main pixel for pixel, except the footer's build label (`-dirty`).

The reason select is `components.Select` in a fixed-width wrapper (`w-36`: a `w-fit` wrapper around the full-width
select collapsed to its chevron), and the composer's action row wraps, so at 390 the no-JavaScript select and Close move under the hint with no
horizontal overflow; real and mock match at 1440, 820 and 390. With JavaScript on the row never wraps, and the pages
above still match origin/main pixel for pixel.
