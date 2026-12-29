# File outline: the open file's functions, types and headings

Created: 2026-12-28
Category: enhancement
Status: ready-for-agent

Roadmap stream 40. Docs to read first: [code-navigation](../../docs/code-navigation.md),
[code-browser](../../docs/code-browser.md), [private-branches](../../docs/private-branches.md),
[htmx-patterns](../../docs/htmx-patterns.md) (Boxes Under a Button), ADR 0021.

| Branch              | Worktree                       | PR title                                                     |
| ------------------- | ------------------------------ | ------------------------------------------------------------ |
| `feat/file-outline` | `.worktrees/feat+file-outline` | `feat(code): outline of the open file's functions and types` |

**(Q1)** to **(Q12)** refer to the decisions at the end.

## Problem Statement

- A long file in the browser gives no overview. The reader scrolls, or has to know a name to look it up.
- A long Markdown file has headings that can be linked to, but the page doesn't list them.

## Solution

An outline beside the code lists what the file defines, or a Markdown file's headings. A click goes there, and while
the reader scrolls the outline marks where they are.

## User Stories

1. As a reader, I want to see what a file contains and go to a part of it.
2. As a reader of a long document, I want its headings in one list.
3. As a keyboard, screen-reader or phone user, I want the same list without a pointer or a wide screen.
4. As someone without access to a private branch, I get answers that never hint that it exists.
5. As an administrator, I want the switches that turn code navigation off to turn this off for code too.

## Implementation Decisions

### What it lists (Q3, Q4, Q6)

- Functions, methods, classes, structs, interfaces, traits, enums, types, constants, macros, modules, declarations and
  variables outside functions. Fields, parameters, type parameters and import aliases are left out.
- Named functions and types defined inside a function are listed under it, or one level up when that function has no
  name, so a script wrapped in `(function () { … })()` has a full outline. Local variables stay out.
- Always in the order of the file. A definition inside a type is indented under it. A method that stands outside its
  type (Go, Rust, C++) is indented under the type's name; where the type or another of its methods isn't right above,
  the name comes first as a plain heading that isn't a link.
- At most 1,000 entries, and the outline says when it stops there.
- A Markdown file lists its headings, indented by level from the highest one present. They are read from the rendered
  page in the browser, so the server does nothing for them. In the Code tab a click switches to Preview.

### Reading a file (Q5)

- `internal/symbols` gets its own function for the outline. What `Parse` yields stays the same, so `symbols.Version`
  isn't raised and nothing is stored again.
- Nothing is parsed for the page itself. The outline is a second request, sent only when it is open, and the parse is not
  stored: it took 0.7 ms for the median file of this repository, 3.5 ms at the 95th percentile and 22 ms at most.
- The parser's limits for hostile files apply unchanged.
- It parses through `analyse`, so it shares the server's one budget of parses with index builds and lookups, and doesn't
  depend on a cache of parsed names. It never asks for a parse while holding a slot of that budget, which would deadlock.
- One outline is parsed or queued for that budget at a time on the whole server, so a lookup has at most one outline
  ahead of it. Up to 8 more wait their turn before it, and any after that are told the server is busy. A slow 512 KiB
  file can take the whole budget for about a second, so a rate limit alone would let one person hold up every lookup.
- Waiting ends with the request, so a reader who leaves the page gives up the place. It ends after 10 seconds too, with
  the same message, because the server gives up on a response after 15.
- `GET /{owner}/{repo}/outline/{sha}?path=` answers with an HTML fragment. It takes a `RefView` and asks `EnabledFor`
  first; a hidden commit, a missing one, a missing file and a switched-off repository all answer `404`.
- It has a limit of its own, 60 a minute per person, by address when signed out, so that opening files doesn't use up the
  symbol lookups.
- A file's content never changes at a commit, but who may see it does, so the answer isn't cached by shared caches.

### The page (Q1, Q2, Q7, Q8, Q9)

- The file page only. Blame, diffs, gists and wikis have none.
- **From 1280px** a 260px column to the right of the code that stays in view like the Files tree. **From 1024px to
  1279px** a box under the button, and **below 1024px** a bottom sheet, both the existing Popdown.
- Closed until someone opens it. The column's state is kept in the cookie `cz_outline` for the whole site, and the
  server renders the column from it, so the page doesn't jump. The box and the sheet always start closed.
- The Outline button stands beside Find symbol. It is there for the languages of code navigation and for Markdown files
  that have headings. Without JavaScript there is no button and no column.
- **A click** goes to the line, tints it and puts `#L97` or the heading's link in the address, so Back returns. In the
  box and the sheet it also closes them.
- **While scrolling** the entry being read is marked with `aria-current` and kept in view in the list. The address
  doesn't change.
- **Filter:** a field above the list when it has more than 20 entries, as in the outline of a diff. The parents of a
  match stay visible.
- **Keyboard:** `o` opens the outline and moves the focus into it, and closes it again. Arrow keys, Home and End move,
  Enter goes to the line, Escape returns to the code. It obeys the shortcut setting and is listed in the `?` dialog.
- **The file header's buttons** are joined in three groups by what they do: Find symbol, Outline and page width; Blame,
  Raw and Copy; Edit and Delete. They keep their names while there is room and turn into icons with tooltips by the
  header's own width: Find symbol and Outline first, then the rest. Below 640px Blame, Edit and Delete stay in the menu.
  Blame gets a history icon, because it and Edit both drew a pencil.
- **The Files panel's** expand-all and collapse-all icons become a plus and a minus in a square, 14px like the hide icon
  beside them. The old 12px chevrons looked disabled. All three buttons stay separate and stay in the panel.

### Page width (Q11)

- The page stops at 1400px. From a 1500px window up, a button in the file's header lets the file page use the whole
  window, with the site header, Files and the outline moving to the edges with it. Pressing it again goes back.
- The choice is kept in the cookie `cz_wide` for every file page, and the server renders the width from it. Below 1500px
  the button is hidden and the choice has no effect. Without JavaScript there is no button.
- No other page changes, and there is no shortcut.

### What it says when there is no list

| When                               | Text                                                                       |
| ---------------------------------- | -------------------------------------------------------------------------- |
| Being read                         | Reading the file…                                                          |
| Nothing defined                    | Nothing to list. This file defines no functions, types or other names.     |
| Over 512 KiB                       | This file is too large for an outline. The limit is 512 KB.                |
| The parser gave up                 | This file couldn’t be read for an outline.                                 |
| The parser skipped a part          | The list, under "Part of this file couldn’t be read, so names may be missing." |
| Over 1,000 entries                 | The list, under "Showing the first 1,000 names."                           |
| Eight outlines wait already        | The server is busy. Try again                                              |
| The request failed                 | The reason, and Try again                                                  |

### Switches (Q10)

The three switches of code navigation turn off the outline of code: no trace on the page and `404` from the route. A
Markdown file keeps its outline, because its headings cost the server nothing.

## Testing Decisions

- Parser: the outline of the fixture of each language, a wrapped script, methods outside their type, and the hostile
  inputs of `internal/symbols`.
- Route: the three switches, a missing and a hidden commit, `TestPrivateBranch_NoRouteLeaksIt`, too large, nothing
  defined.
- Live check in light and dark at 1440, 1280, 820 and 390. The cost on a large file goes in the PR.

## Out of Scope

- Searching for names across a repository, more languages, storing outlines
- Blame, diffs, gists and wikis
- A JSON API and `cz` commands

## Decisions

Answered by the user on 2026-12-28.

| #   | Question          | Decision                                                                     |
| --- | ----------------- | ---------------------------------------------------------------------------- |
| Q1  | Place             | A column beside the code, a sheet on small screens                           |
| Q2  | Pages             | The file page, with the headings of Markdown files                           |
| Q3  | Kinds             | Everything but fields                                                        |
| Q4  | Inside functions  | Named functions and types too, not local variables                           |
| Q5  | Open at first     | Closed, then remembered                                                      |
| Q6  | Order             | As in the file, methods under their type's name                              |
| Q7  | Width             | Column from 1280, box from 1024, sheet below                                 |
| Q8  | Click and scroll  | A click changes the address; scrolling moves the mark only                   |
| Q9  | Shortcut          | `o`                                                                          |
| Q10 | Switched off      | Markdown keeps its outline                                                   |
| Q11 | Expand the code   | A button for the whole window width, remembered (added later the same day)   |
| Q12 | Header buttons    | Three groups, with names while they fit                                      |
