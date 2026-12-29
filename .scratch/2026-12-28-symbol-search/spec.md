# Symbol search: find functions and types by part of their name

Created: 2026-12-28
Category: enhancement
Status: ready-for-agent

Roadmap stream 41. Docs to read first: [code-navigation](../../docs/code-navigation.md),
[private-branches](../../docs/private-branches.md), [ADR 0021](../../docs/adr/0021-code-navigation-matches-names-from-a-parser.md).

| Branch               | Worktree                        | PR title                                                       |
| -------------------- | ------------------------------- | -------------------------------------------------------------- |
| `feat/symbol-search` | `.worktrees/feat+symbol-search` | `feat(code): search functions and types by part of their name` |

**(Q1)** to **(Q10)** refer to the decisions at the end.

## Problem Statement

- Find symbol suggests names from the files on screen only. Whoever remembers part of a name, such as `parseConf`, finds
  nothing unless it is on the page already.
- The field exists only where code is on screen, so in a repository just opened the reader first has to open some file.

## Solution

Find symbol also suggests every definition in the repository whose name matches what was typed, at the commit being
read. The repository's front page and its folders have the field too.

## User Stories

1. As a reader, I want to type part of a name and find the function or type, wherever it is in the repository.
2. As a reviewer, I want that to include names the pull request adds.
3. As someone opening a repository, I want to go from its front page to a function.
4. As someone without access to a private branch, I get suggestions that never hint that it exists.
5. As an administrator, I want this unable to slow the server or the database, and off wherever code navigation is off.

## Implementation Decisions

### What matches (Q3, Q4)

- Definitions of every kind the index stores. A name that is only used isn't suggested; typed in full it can still be
  looked up, as today.
- **Any part**, ignoring case: `parseconf` and `configfile` find `parseConfigFile`.
- **Starts of words**, in order, ignoring case: `pCF` and `parFile` find `parseConfigFile`, `mu_lo` finds `mutex_lock`.
  A word starts at an upper-case letter after a lower-case one, at the last upper-case letter before a lower-case one
  (`hs` finds `HTTPServer`), after `_` or `$`, and at a digit after a letter.
- **Order:** the exact name; names that start with the text; a part that begins at a word; any other part; starts of
  words. Within each: functions and types before constants and variables, fields and declarations last; then the open
  file's folder; then the shorter name; then the alphabet.
- One row for each name and group of languages that share names, with its kind and file. A name defined in several places
  says how many.
- Every language is searched, also from a file in another one.

### Asking (Q2, Q7, Q9)

- One service method takes a `RefView`, a commit SHA, the text and the open path. It returns up to 20 names, whether
  there are more, and the scope and reason that `Lookup` has.
- `GET /{owner}/{repo}/symbols/{sha}/search?q=&path=` renders the rows as a fragment. `{sha}` is a route parameter the
  private-branch test already knows.
- It asks from two characters on, 150 ms after the last key, and drops the answer to an older text. The text is at most
  200 bytes; one that can't be part of a name gives nothing and no query.
- 120 searches a minute per person, by address when signed out, apart from the 60 lookups. Asking again while a commit is
  read has the same separate budget as a lookup's.
- The first search in a commit starts its build under the rules a lookup has: one build per repository, the bounded
  queue, and for signed-out visitors only the tip of a visible branch or tag or a side of an open pull request.
- **While reading**, the answer holds the matches in files read so far. The row somebody selected stays selected when
  more arrive.
- **Too large, busy, not allowed to build, failed:** the open folder only, and the note says why.

### Storage (Q10)

- A column on `symbol_files` holds the distinct names a file defines. So a row still belongs to a repository and a
  file's content; `Forget`, the daily cleanup, the backup's exclusion and stream 39's removal of a deleted pull request's
  files all cover the names without a change.
- Migration 220. `symbols.Version` goes up, so rows without names count as missing and are read again.
- No Postgres extension and no new index: a search reads the names of one repository. Ticket 02 measures the exact query
  and keeps the numbers.
- The text never reaches the database: a search reads the repository's names and matches them in Go (ticket 02). A search
  has a time limit of its own and gives up with the error state. At most four run at once on the server.
- The parser already leaves out names over 200 bytes. A file's stored names are cut at 256 KiB.

### Private branches

- `SeesCommit` on every request, then only names from files in that commit's listing. Rows outside it aren't counted,
  suggested, or reflected in "more".
- A hidden commit answers exactly as a missing one does. Progress counts the commit's own files.

### The pages (Q5, Q6, Q8)

- The field's list has two groups: names on screen, as today, and **In this repository**. A name on screen isn't repeated until
  it is typed in full: the one on screen can be a local variable.
- On a diff the repository's side is the new commit, or the old one where there is no new side. For a comparison with a
  fork, that is the fork's own route.
- **Enter** or a click opens the symbol box for the name. **Cmd-Enter**, **Ctrl-Enter** and the same clicks go to the first
  definition.
- Escape in the box closes it, as today.
- **Front page and folders** get the Find symbol button and `s`. They have no names on screen, so the empty field says to
  type two letters. The button isn't shown in an empty repository.
- Mocks: `repo.html`, `tree.html`, and the field's states in `symbol-box.js`.

## Testing Decisions

- Matching and order as a table test in `internal/symbols`, with Unicode names, `_`, `$` and digits.
- Service, on real repositories: two commits with a renamed function, partial answers during a build, too large, cleanup,
  turning it off.
- Private branches: a name only on a hidden branch gives no row, no count and no "more"; the route in
  `TestPrivateBranch_NoRouteLeaksIt`.
- Text made of `%`, `_`, `\` and `.*`, and the longest text, against a repository of 50,000 files.
- Live check in light and dark at 1440, 820 and 390.
- In the PR: added size, build time, memory and search time on 50,000 Linux files and on Kubernetes.

## Out of Scope

- The main search across repositories. It needs every repository read in the background, and is stream
  [42](../../docs/roadmap/streams/42-main-symbol-search.md), under Later.
- A JSON API and `cz` commands
- More languages
- Suggesting names that are only used

## Further Notes

Measured on 2026-12-28 with PostgreSQL 18 in Docker on the development machine, three parsers.

| Repository               | Files read | Full read | `symbol_files` today |
| ------------------------ | ---------- | --------- | -------------------- |
| Cloudzilla               | 2,775      | 1.7 s     | 13 MB                |
| Kubernetes               | 13,620     | 8.5 s     | 36 MB                |
| Linux, first 50,000 files | 49,963     | 40 s      | 392 MB               |

The names defined in the Linux and Kubernetes files take 80 to 90 MB together, original and lower case both stored.
Finding the files that hold a text:

| Query                                      | Linux         | Kubernetes |
| ------------------------------------------ | ------------- | ---------- |
| Part of a name, on lower-case names        | 80 to 130 ms  | 10 ms      |
| Part of a name, `ILIKE` on original names  | 550 ms        | not run    |
| Starts of words, as a regular expression   | 400 ms        | 20 ms      |
| Starts of words, with a `pg_trgm` index    | 270 ms        | 220 ms     |

A `pg_trgm` index took 34 MB. It made a part of a name about 16 ms, and starts of words hardly faster, so it isn't worth
an extension that operators must be allowed to create.

## Decisions

Answered by the user on 2026-12-28.

| #   | Question            | Decision                                                                       |
| --- | ------------------- | ------------------------------------------------------------------------------ |
| Q1  | First version       | Inside one repository. The main search is a later stream, no release yet       |
| Q2  | Which code          | The commit on screen                                                           |
| Q3  | Matching            | Any part, ignoring case, and the starts of words                               |
| Q4  | What is found       | Definitions; fields last among equal matches                                   |
| Q5  | Where               | Also on the repository's front page and folder pages                           |
| Q6  | Choosing one        | Enter opens the box, Cmd-Enter or Ctrl-Enter goes to the first definition       |
| Q7  | While reading       | Show the matches so far                                                        |
| Q8  | Order of groups     | Names on screen first, then up to 20 from the repository                       |
| Q9  | Visitors and limits | Same build rule as a lookup; 120 searches a minute; from two characters        |
| Q10 | Storage             | A column beside code navigation's data, no Postgres extension                  |
