# Code navigation

Click a name in code to see where it is defined and used. Or type part of a name to find it. Both answer for the commit
on screen. Decision and alternatives: [ADR 0021](./adr/0021-code-navigation-matches-names-from-a-parser.md).

## What it answers

Names are matched by a parser, not by a compiler. It knows a function from a variable, and a name's scope inside a file.
So a local variable or a parameter is answered from its own function. Every other name matches by its spelling across
the files of the same language group, so two types with a `Get` method are two definitions. The likeliest comes first: a
definition of the kind the use asks for (a call wants something callable). Then come the open file, its folder, and the
rest.

| Languages                            | Files                                                        |
| ------------------------------------ | ------------------------------------------------------------ |
| Go and Templ, together               | `.go`, `.templ`                                              |
| JavaScript and TypeScript, together  | `.js`, `.jsx`, `.mjs`, `.cjs`, `.ts`, `.mts`, `.cts`, `.tsx` |
| C and C++, together                  | `.c`, `.h`, `.cpp`, `.cc`, `.cxx`, `.hpp`, `.hh`, `.hxx`     |
| Python, Java, C#, Rust, Ruby and PHP | `.py`, `.pyi`, `.java`, `.cs`, `.rs`, `.rb`, `.php`          |

An answer holds up to 20 definitions and 200 references.

## On the pages

It works on a file, blame, a commit, a [comparison](./pr-merge.md#the-compare-page) and a pull request's Files tab, with
its expanded lines. `components.SymbolBox` is the box and `static/symbols.js` finds the word under the pointer, so names
carry no markup and the pages don't grow.

- **Click** opens the box. **Cmd-click or Ctrl-click** goes to the first definition, and opens the box when there is
  none. Selecting text opens nothing.
- **A result marks where it leads**: the line keeps a tint, and the name in it is highlighted. The line comes from the
  address, so it is marked after a reload and in a shared link too. The name is passed through `localStorage`, once.
- **`s`** or **Find symbol** opens a field that [searches by part of a name](#searching-by-part-of-a-name). The
  repository's front page and its folders have it too.
- **In a diff**, a removed line asks about the old commit and every other line about the new one (`FileDiff.OldCommit`
  and `NewCommit`). A result on a line of this diff scrolls there and opens a collapsed file. Any other opens in a new
  tab, so an unsent comment stays. Names work on lines an expander added too.
- **A comparison with a fork** asks the fork's own route for the fork's side, because the base repository doesn't have
  those commits.
- **On a file or blame page** a result keeps the branch in the address, unless the branch has moved since.

`GET /{owner}/{repo}/symbols/{sha}` answers with the box's content. It takes `path`, `line` and `col` (UTF-16 units), or
a `name`. `204` means there is no name there. `413` means the file is over the limit of 512 KiB, which the box says. A
person gets 60 lookups a minute. Asking again while the commit is read has its own limit of 120.
[What one person can use](#what-one-person-can-use) has the limits on parsing.

## Searching by part of a name

The field shows matching names on screen first, then up to 20 names that the commit's files define. A name that is on
screen isn't repeated until it is typed in full, because the one on screen can be a local variable. **Enter** opens the
box for a name. **Cmd-Enter, Ctrl-Enter** and the same clicks go to its first definition.

- **What matches**: any part of a name (`configfile` finds `parseConfigFile`), or the starts of its words in order
  (`pCF`, `parFile`; `mu_lo` finds `mutex_lock`). Upper and lower case are the same. A letter whose lower case has
  another length in UTF-8, such as `İ`, matches only itself.
- **Order**: the whole name, its start, the start of a word, any other part, the starts of words. Within each, functions
  and types come before constants and variables, and fields and declarations are last; then the open folder and shorter
  names.
- **Every language is searched**, and a name has one row for each group in the table above. Choosing it looks the name
  up from the file in that row. So the language and the first definition are right, also while the commit is being read.
- **Names that are only used** aren't suggested. Typed in full, any name can still be looked up.

`GET /{owner}/{repo}/symbols/{sha}/search` answers with the rows. It takes `q`, 2 to 200 bytes of letters, digits and
`_$@#?!`, and `path`, the open file or a folder with `/` at its end. `204` means that `q` can't be part of a name. The
limits are 120 searches a minute, four at once on the server and 5 seconds each, after which the answer is `503`.

A search reads the stored names of the whole repository and matches them in Go (`symbols.Search`), so nothing that
somebody types reaches the database. On 13,600 files of Kubernetes it takes about 40 ms, and on 66,000 files of Linux
about half a second. `symbols.js` has the same rules, for the names on screen and to mark the letters that matched:
change them together.

## Outline of a file

The file page lists what the open file defines, in the order of the file. Fields, parameters, import aliases and
variables inside functions are left out. Definitions inside a type are indented under it. A method that stands outside
its type, as in Go, Rust and C++, goes under the type's name. That name is repeated as plain text where the type isn't
right above.

- **`o`** or **Outline** opens and closes it: a column from 1280px, a box under the button from 1024px, a sheet below
  that. The cookie `cz_outline` keeps the column's state, and the server renders the column from it.
- **A click** goes to the line and puts it in the address. Scrolling only moves the mark in the list.
- **A Markdown file** lists its headings. `static/code-outline.js` reads them from the rendered page, so this works with
  code navigation off too.

`GET /{owner}/{repo}/outline/{sha}?path=` answers with the list, and the page asks for it only while the outline is
open. The file is parsed each time and nothing is stored (`symbols.OutlineOf`). A file of this repository takes 1 ms at
the median and about 20 ms at most. An answer stops at 1,000 names. A person gets 60 outlines a minute.

Outlines take turns before they ask for a parse, so a lookup waits for one of them at most. Eight more can wait. After
that, or after 10 seconds, the answer is `503` and the outline says that the server is busy.

## Reading a commit

Nothing is read on a push. The first lookup or search at a commit lists its files, and stores in `symbol_files` the
names of each file that isn't there yet. A row belongs to a file's content, not to a commit, so the next commit only
reads what changed.

A build that takes longer than 400 ms goes on in the background. The box answers from the open file, and a search from
the files read so far. Both ask again until the rest is there. `code_navigation.concurrent_builds` commits are read at
once, one per repository, and 20 more can wait. One person has five of them at most, running and waiting, and somebody
with none running goes first.

The box and the field say so when they cover only the open file and its folder:

| Reason                | When                                                                                                        |
| --------------------- | ----------------------------------------------------------------------------------------------------------- |
| Too large             | The commit has more than `code_navigation.max_files` files in these languages                               |
| Server is busy        | 20 commits are waiting already                                                                              |
| Your other commits    | Five commits that the same person asked about aren't read yet                                               |
| Signed in people only | Nobody is signed in, and the commit isn't a visible branch's or tag's tip or a side of an open pull request |
| Couldn't be read      | The build failed. It is tried again after 30 seconds                                                        |

Changing what the parser yields for a file means raising `symbols.Version`, which makes every stored file count as
missing.

## Private branches

`Outline` asks its `RefView` whether the commit is visible before it reads the file. `symbol_files` says nothing about
who may see a file. `SymbolService.Lookup` and `Search` take a [`RefView`](./private-branches.md#refview) and ask it on
every request whether the commit is visible. They drop each result whose content isn't in that commit. A search drops it
before it counts or ranks anything. The number of files left to read counts that commit's files only. So a name on a
hidden branch never shows elsewhere. A branch that becomes private or visible after it was read needs no new index.

## Untrusted files

Only `internal/symbols` uses the parser. It runs in this process, so each file has limits: 512 KiB of source, 500 ms and
64 MiB of parser memory. A file over a limit, or one that makes the parser panic, is stored as skipped and not tried
again. A file's list of defined names ends at 256 KiB. A lookup also limits the paths, folders and depth it reads from a
commit.

## Memory

- **Two files are parsed at once in the whole server** (`symbols.MaxParses`), on any number of CPUs, and a file over 64
  KiB is parsed alone. Reads, lookups and anything else that calls the package share this. Eight hostile files at once
  add about 200 MB.
- **A file is only charged for itself.** The parser counts memory that other files left in its pools, so a file over 64
  KiB starts without them. A smaller one that stops at the memory limit is parsed once more, alone, before it is
  skipped.
- **A read holds little of the repository**: an object cache of 8 MiB, and at most 200 files or 1 MiB of names before
  they are stored.
- **A search keeps 4,096 names at most**, and reads the stored ones a row at a time.
- **A minute after the last parse** the parser's pools are emptied and the memory goes back to the system. The grammars
  that were used stay loaded, up to about 80 MB for all of them.

## What one person can use

A person is an account, or for somebody signed out an IPv4 address or an IPv6 /64, as for the limits on requests. The
limits are kept in memory, so each instance has its own (`symbolShares`).

- **One request of a kind at a time**: a lookup, the reading of a folder, an outline and a search each. The next ones
  wait for it before they enter a queue that everybody shares. Ten can wait, for 5 seconds each. So however many
  requests one person sends, they add four parses to that queue at most.
- **A quarter of the parsing time**: 30 seconds a minute, out of the 60 that each of the two parses has. A file that is
  parsed alone counts twice. Waiting is free. A search only parses when it reads a folder.
- **Reading commits in the background** isn't part of that time. One person has five commits at most, and somebody with
  none being read goes first.

Over a limit the answer is `429` with `Retry-After`, and the page says that the limit for one person is reached. A click
takes 0.4 to 0.9 ms of parsing at the median, and 23 to 37 ms for the slowest file in a hundred. So 60 a minute stay far
below it.

**The open file is parsed on every click, and nothing is cached.** A click on a stored file takes 14 to 70 ms. Of that,
parsing is 1 ms in a small file and 10 to 19 ms in one of 58 to 146 KB. A cache would save that and nothing else.

## Upkeep

- **Unused rows** go after `code_navigation.keep_days` days without a lookup, in a daily cleanup. It runs when code
  navigation is off too.
- **Backups** leave the rows out ([deployment](./deployment.md#backup-and-restore)).

## Turning it off

It is on when all three are on. When it is off, the pages show nothing of it and the route answers `404`.

| Switch                                     | Who changes it                       | When turned off                                                             |
| ------------------------------------------ | ------------------------------------ | --------------------------------------------------------------------------- |
| `code_navigation.enabled` in configuration | Whoever runs the server, restarts it | Off everywhere. The two switches below are locked                           |
| Admin settings → Instance settings         | Superadmins                          | Off everywhere, and reads that are running stop. Stored names expire        |
| Repository settings → Access               | Whoever manages the repository       | Off in this repository. Its reads stop and its names are deleted (`Forget`) |

Repository JSON shows the repository's switch as `allow_code_navigation`, and a `PATCH` of the repository changes it
([API reference](./api-reference.md#repositories)). No token scope admits that request, so `cz` can't send it.

`SymbolService.Lookup`, `Search` and `Outline` don't check the switches: a caller asks `EnabledFor` first. Comparing
with a fork needs it on in both repositories.

## Not supported

- Types: which of two methods with the same name a call reaches, or what an interface's method is implemented by
- SCIP or LSIF indexes from CI
- Going into a dependency or another repository, and searching several repositories for a name
- Kotlin, Swift, Shell, SQL, HTML and CSS, and code inside comments, Markdown, gists, wikis and the editor
- Documentation on hover, a JSON API and `cz` commands
