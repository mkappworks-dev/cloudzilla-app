# GitHub-style ⌘K command palette

Created: 2026-12-10
Category: enhancement
Status: ready-for-agent

## Problem

⌘K filters a hardcoded list of links (`components.CommandPalette`). Finding a repo, issue or file means leaving the
palette for the topnav field or a list page.

## Decisions

### Modes

A leading character picks the mode. The rest of the field is the query.

| Prefix | Shows                                                      | Source             |
| ------ | ---------------------------------------------------------- | ------------------ |
| none   | recents, pages; from 2 chars also repos, issues, people    | browser + server   |
| `>`    | pages                                                      | in the page        |
| `#`    | issues and pull requests; `#42` matches the number         | server             |
| `@`    | users and organizations                                    | server             |
| `/`    | files in the current repository (repository scope only)    | browser, one fetch |

With nothing typed in repository scope, the palette and `#` also list the repository's latest open issues and pull
requests, between Recent and Pages.

### Scope

- The scope comes from the page: repository, owner, or none. It shows as a chip before the field.
- Backspace on an empty field widens it: repository → owner → everywhere.
- Tab searches inside the highlighted row: a repository or owner becomes the scope; Issues or Pull requests (a
  repository's tabs, or "Your issues" and "Your pull requests" everywhere) switch to `#`; a repository's Code switches
  to `/`. On any other row Tab does nothing and focus stays in the field.
- A scope narrows issues and pull requests, with or without `#`, to that repository or owner. Repositories, users and
  organizations are always searched everywhere.

### Navigation only

The palette goes places; it never creates anything, as on GitHub. Creating lives in the `+` menu. Its "Pages" group
lists Home, Explore, Notifications, your profile, repositories, pull requests, issues and settings, and on a repository
page that repository's tabs (only those the subnav shows). Toggle theme stays, as the one action.

### One search box

The header's search field and the palette are one thing. The field becomes a button styled like it, reading "Search
or jump to…" with the `⌘K` hint inside (`Ctrl K` off Apple platforms, from `navigator.platform`); clicking it, `/`
outside a text field, and ⌘/Ctrl+K all open the palette. Hidden below `md`, like the field was.

- With a query (minus any `#`/`@` prefix), the first row is the query itself, labelled "Search all of Cloudzilla" and
  linking to `/search?q=`. It starts highlighted, so Enter searches for what was typed; ↓ moves into the results. Not
  shown in `/` and `>` modes, where the first result starts highlighted.
- Exception: when the query is exactly a row's name, that row starts highlighted so Enter jumps. Exact means,
  case-insensitively, a repository's `owner/name`, a user or organization name, or an issue or pull request number
  (`#351`). Pages and files never count as exact. The rule reapplies after every edit; an arrow key overrides it until
  the next edit.
- The `/search` page keeps its own field and its suggestion dropdown (`topnav-search.js`, `/search/suggest`); only the
  header stops using them. `/` opens the palette there too.

### Keys

↑/↓ move and wrap, Enter opens, ⌘/Ctrl+Enter opens in a new tab, Esc closes.

### Server

- `GET /search/palette?q=&mode=&owner=&repo=` returns an HTML fragment. It goes through `SearchService`, so
  `readableBy` and `issueVisibleTo` apply, and the scope filter is added in SQL.
- `GET /search/palette/files?owner=&repo=` returns the default branch's paths as JSON (`CodeService.ListAllFiles`, capped
  at 2000) after the same `CanRead` check as the repository page. The list says when it is truncated.
- Both send `Cache-Control: private, no-store` and are charged to the `search` rate-limit resource. Requests are
  debounced 150 ms and a newer one replaces the one in flight. A `429` shows a line in the palette.
- A scope the viewer cannot read answers `404`, the same as one that does not exist.
- User rows render the username and avatar only (`SearchUsers` also loads the email).

### Recents

- The last 8 repositories, issues and pull requests visited, in `localStorage`, keyed by user id. No table.
- Signed-out visitors get none. Signing out clears them.
- Cost accepted: a title stays listed after access is revoked, until it drops off. Opening it still answers `404`.

### Front end

The inline script in `command.templ` moves to `static/command-palette.js`. It must pick up rows swapped in after load,
which the current one cannot. The input becomes a combobox with `aria-activedescendant`, like the topnav field.

### Switcher filter

The topbar's account/org and repository dropdowns get a filter field at the top, like GitHub's.

- Opening a dropdown focuses the field. Typing filters by substring, case-insensitive; ↑/↓ move, Enter opens, Esc
  clears the field and then closes.
- The page already loads the full lists (`base.UserOrgs`, `base.RepoSwitcher`); only the render is capped at 8. Every
  entry is rendered with the rest hidden, so filtering runs in the browser with no request. An empty field shows the
  first 8, as today.
- Matches show up to 8, then a "View all N matches" link. For repositories it carries the query to the owner's
  repositories tab (`?tab=repositories&q=`, which a user profile already filters by; an org profile must do the same).
  `/organizations` has no filter, so that link stays plain.
- No match shows "No repositories match" / "No organizations match".
- The field shows only when the list holds more than 8 entries; a short list stays as it is.
- Cost accepted: an owner with thousands of repositories renders them all into every repository page. Cap the
  rendered list at 500 and fall back to the "View all" link past that.

### Create menu

A `+ ▾` button in the top bar, left of the notifications bell, shown to signed-in users only. It opens a dropdown of
what can be created where you are, like GitHub's.

- **On a repository page**, a "This repository" group comes first, each item gated as the page itself gates it:

  | Item             | Route                                  | Shown when               |
  | ---------------- | -------------------------------------- | ------------------------ |
  | New issue        | `/{owner}/{repo}/issues/new`           | issues on                |
  | New pull request | `/{owner}/{repo}/pulls/new`            | not a mirror                   |
  | New discussion   | `/{owner}/{repo}/discussions/new`      | `CanWrite`, discussions on |
  | New file         | `/{owner}/{repo}/new/{default branch}` | `CanWrite`, not a mirror or archived |
  | New release      | `/{owner}/{repo}/releases/new`         | `CanWrite`, not a mirror or archived |
  | New milestone    | `/{owner}/{repo}/milestones/new`       | `CanWrite`, issues on    |
  | New wiki page    | `/{owner}/{repo}/wiki/new`             | `CanWrite`, wiki on      |

- **On an organization's pages** where the viewer may create repositories there: "New repository in {org}"
  (`/repos/new?owner={org}`, which already preselects the owner).
- **Always**, after a separator: New repository, Import repository, New gist, New organization.
- The gate hides a link; the target page still checks on its own.

## Out of scope

Code-content search inside the palette, server-side recents, user-defined shortcuts, files on a non-default ref.

## Testing

- Store: scoped issue and pull search, number match, a private repository and a private issue hidden from a stranger.
- Handler: `404` for an unreadable scope on both routes; rate-limit classification.
- Browser: each mode, scope widening, keys, light and dark at 1440 and phone width.

## Mock

[mock.html](./mock.html). The mockups change in the same PR as the palette.
