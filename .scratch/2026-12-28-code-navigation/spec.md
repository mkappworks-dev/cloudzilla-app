# Code navigation: go to definition and find references

Created: 2026-12-28
Category: enhancement
Status: done

Roadmap stream [14](../../docs/roadmap/streams/14-code-navigation.md). Docs to read first:
[code-browser](../../docs/code-browser.md), [private-branches](../../docs/private-branches.md),
[pr-merge](../../docs/pr-merge.md) (diff views), [htmx-patterns](../../docs/htmx-patterns.md) (Boxes Under a Button).

| Branch                 | Worktree                          | PR title                                                                                     |
| ---------------------- | --------------------------------- | -------------------------------------------------------------------------------------------- |
| `feat/code-navigation` | `.worktrees/feat+code-navigation` | `feat(code): go to definition and find references in the code browser and pull request diffs` |

**(Q1)** to **(Q14)** refer to the decisions at the end.

## Problem Statement

- Reading a call in the browser says nothing about what it calls. The reader searches for the name by hand.
- Code search covers the default branch only, so it can't answer for a pull request, which is where the question comes
  up most.

## Solution

Click a name in code to open a box with its definition and every reference, for any commit the viewer may open and for
both sides of a diff. A parser matches names, so an ambiguous name lists several candidates, best guess first. Nothing
has to be set up in a repository.

## User Stories

1. As a reader, I want to click a name and see where it is defined and used.
2. As a reviewer, I want that on added and on removed lines, without losing my place or an unsent comment.
3. As a keyboard, screen-reader or phone user, I want to look up a name without having to hit it with a pointer.
4. As someone without access to a private branch, I get answers that never hint that it exists.
5. As an administrator, I want this unable to exhaust the server, and a switch to turn it off.
6. As a maintainer of a later stream (web IDE, MCP server, AI assist), I want one service call for a lookup.

## Implementation Decisions

### Terms

For `GLOSSARY.md`:

- **Symbol**: a name in source code that a definition gives a meaning to, such as a function, type or constant.
- **Definition** / **Reference**: a place that introduces a Symbol / a place that uses it.
- **Symbol index**: the names found in a Repository's files, stored per file content.

### Finding names (Q1, Q2, Q5, Q13)

- A new package wraps `gotreesitter` v0.59.0 (MIT, pure Go). Nothing else imports the library. Import only the twelve
  standalone grammar packages, never `grammars`, which pulls in every grammar including GPL ones.
- Languages: Go, Templ, JavaScript (with JSX), TypeScript (with TSX), Python, Java, C#, C, C++, Rust, Ruby and PHP. Each
  has a query that says what a definition is and its kind, and a fixture test.
- A name is an identifier in the syntax tree, so comments and strings don't count. A file with syntax errors still gives
  what the parser recovers.
- Names match exactly and by case, within a family: Go and Templ; JavaScript and TypeScript; C and C++; every other
  language alone. A `.h` file counts as C.
- A name whose meaning ends inside a function or block (a variable, a parameter, an import alias) stays out of the index.
  A click on one answers from the open file alone: its definition, and its uses in that scope.
- Skipped: files over 512 KiB, binary files, LFS pointers, and anything in the language bar's `excludedDirs`.
- Every parse has a 500 ms limit and a memory budget. A file that passes either is stored as skipped, so it is not tried
  again on each lookup. A panic in the parser is recovered and also counts as skipped.

### The index (Q3, Q6, Q12, Q14)

- Stored per repository, file content (blob hash) and language, with the version of our rules, so commits share what
  they have in common and a changed rule rebuilds by itself. Never shared between repositories.
- Migration 217 at the time of writing; 216 is stream 38's. Rows go with their repository.
- Positions are stored, not text. The shown lines are read from Git when answering.
- The table layout is chosen in ticket 03 by measuring on a large repository. Must hold: looking up a name costs in
  proportion to the files that hold it, not to the repository.
- Building starts on the first lookup in a commit, never on a push or a page view. It reads only files whose content is
  not stored yet.
- Two builds run at a time on the server, one per repository. Waiting builds are bounded; past the bound a lookup
  answers as for a repository that is too large and says the server is busy.
- Data that no lookup needed for 30 days is removed daily.
- `cz-admin backup` leaves the rows out, because they can be rebuilt.

### Answering (Q3, Q6, Q7, Q9, Q13)

- One service method takes a `RefView`, a commit SHA and either a position (path, line, column) or a name. It returns
  definitions, references, and whether the answer is complete, still being read, or limited to a folder, with the
  reason.
- **Order of definitions:** same file, same folder, then the rest; within each by path and line. Where a language tells
  us that a click is a call or a type, matching kinds come first.
- **Limits:** 20 definitions and 200 references, grouped by file, with "Showing the first 200" and a link to code search
  for the name.
- **While reading:** the open file's matches come back at once and the box asks again until the answer is complete.
- **Too large:** above 50,000 supported files, only the open file and its folder are searched, and the box says so.
- **Signed-out visitors** can start a build only for the tip of a branch or tag they see, or for a side of an open pull
  request's diff. On any other commit they get the stored answer if it is complete, else the folder's.
- 60 lookups a minute per person, by address when signed out. Asking again for the same lookup doesn't count.

### Private branches

- The commit goes through the view on every request (`SeesCommit`), then only the files in that commit's tree can
  appear. The stored rows are never listed or counted by themselves. So a branch that becomes private or visible is
  respected on the next click, with nothing to rebuild.
- A hidden commit answers exactly as a missing one does.
- Progress counts only the files of the commit being read.
- The visitor rule looks at refs through the view, so it can't confirm a hidden tip.

### The pages (Q4, Q8, Q10, Q11)

- Where: file, blame, a pull request's Files tab with its expanded lines, commit, and compare. Comments, suggestions,
  gists, wikis, the editor and edit previews stay plain.
- **Pointer:** hovering a name underlines it. A click opens the box under it; Cmd-click or Ctrl-click goes to the first
  definition, or opens the box if there is none. Selecting text never opens it. Names carry no markup of their own: the
  script finds the word under the pointer, so pages don't grow.
- **Box:** the Popdown, a bottom sheet below `lg`. Arrow keys move between rows, Enter opens one, Escape closes and puts
  focus back. Loading, results, still reading, too large, busy, nothing found and error each have a state.
- **Keyboard and phone:** `s`, or a visible "Find symbol" button, opens a field that suggests names from the open file,
  or from the files on screen in a diff. It obeys the shortcut setting and is listed in the `?` dialog.
- **In a diff:** removed lines look in the old commit; added and unchanged lines in the new one. A result whose line is
  on screen in this diff is marked and scrolls to it, expanding a collapsed file. Any other opens the file at that
  commit in a new tab.
- **On a file or blame page** a result opens the file at the commit or branch being read, in the same tab.
- **A compare with a fork's branch** asks the fork's own route for the fork's side, with the fork's own read check,
  because its commits aren't in the base repository.
- **Where a result leads:** the line stays marked and the name in it is highlighted, on files, blame and diffs.
- Without JavaScript the pages are as they were.

### Settings

`code_navigation.enabled` (true), `max_files` (50000), `concurrent_builds` (2), `keep_days` (30). When it is off, the
pages have no trace of it and the routes answer 404.

Two more switches, both on by default: one for the instance in Admin settings, and one per repository beside Issues and
Wiki, which is also in the settings file. It works where all three are on. Turning a repository's off deletes its names.
There is none for organizations, which have no feature switches yet.

## Testing Decisions

- Parser: a fixture per language with its expected definitions and references, and a hostile-input test over every
  grammar that checks time and memory.
- Service, on real repositories: rename across two commits, both sides of a diff, a fork pull request, ambiguous names,
  too large, a build that fails, two lookups at once, cleanup during a build.
- Private branches: a name that exists only on a hidden branch; making a branch private and visible after it was
  indexed; the route in `TestPrivateBranch_NoRouteLeaksIt`.
- Live check in light and dark at 1440, 820 and 390. Building and lookup times on a large repository go in the PR.

## Out of Scope

- SCIP or LSP indexes; type-aware answers; hover documentation
- A JSON API and `cz` commands
- Kotlin, Swift, Shell, SQL, HTML and CSS
- Going to a definition in another repository or a dependency
- A symbol outline of a file, and symbol search across a repository or the instance

## Further Notes

Measured on this repository (4,332 files, 2,814 supported, 26 MB) with one core of the development machine: reading 0.2
s, parsing 1.0 s, collecting names 1.3 s; positions compress to 7 MB before database overhead. The library adds about 12
MB to the 55 MB server binary.

`gotreesitter` is mostly one person's work and before 1.0. The version is pinned and the wrapper is the only user, so it
can be replaced.

## Decisions

Answered by the user on 2026-12-28.

| #   | Question                | Decision                                                                               |
| --- | ----------------------- | -------------------------------------------------------------------------------------- |
| Q1  | Precision               | Parser, by name, several candidates allowed. SCIP can come later                       |
| Q2  | Languages               | The twelve above                                                                       |
| Q3  | Where                   | Any commit the viewer may open, both sides of a diff, fork pull requests included      |
| Q4  | Click                   | Opens a box; Cmd-click or Ctrl-click jumps                                             |
| Q5  | Parser                  | `gotreesitter`                                                                         |
| Q6  | First click             | This file at once, then the rest. Nothing on push or page view                         |
| Q7  | Too large               | The open file and its folder, and the box says so                                      |
| Q8  | Keyboard                | `s` and a Find symbol field                                                            |
| Q9  | Visitors                | Everyone who can read; signed-out visitors can start a build only on tips and open PRs |
| Q10 | Pages                   | File, Files tab, blame, commit, compare                                                |
| Q11 | In a review             | Stay in the diff when the line is there, else a new tab                                |
| Q12 | API                     | None yet                                                                               |
| Q13 | Matching and limits     | As proposed: families, 20 and 200, skipped files, two builds, 60 lookups a minute      |
| Q14 | How long data is kept   | 30 days unused; left out of backups                                                    |
