# Git notes and .gitattributes

Created: 2027-01-01
Category: enhancement
Status: done

Stream 16 of v0.15.0 ([roadmap](../../docs/roadmap/README.md)). Docs to read first: [code-browser](../../docs/code-browser.md), [private-branches](../../docs/private-branches.md), [git-transport](../../docs/git-transport.md).

| Branch              | Worktree                       | PR title                                               |
| ------------------- | ------------------------------ | ------------------------------------------------------ |
| `feat/git-metadata` | `.worktrees/feat+git-metadata` | `feat(code): show git notes and honour .gitattributes` |

## Problem Statement

- A team that writes `git notes` sees them in `git log` and nowhere in Cloudzilla.
- A lock file or generated client fills a commit or pull request diff, and nothing in the repository can say so.
- The language bar counts generated code and misnames files, for example `.h` files of a C++ project as C.

## Solution

The commit page shows the commit's note. A new package reads `.gitattributes` from a commit's tree. Diffs collapse the files it marks, with a label, and language stats leave out or rename the files it names.

## Answered Questions

The maintainer agreed to all four on 2027-01-01.

1. **Which commit's `.gitattributes` does a pull request use?** The merge base, which the diff starts from, so a pull request can't mark its own files.
2. **What does a reviewer see for a `-diff` text file?** A collapsed file with a badge, which opens to the real diff.
3. **What about notes on private commits?** The page hides them. The docs say that a fetch of the notes ref still has them.
4. **Where does the note go?** In a card of its own.

## Implementation Decisions

### Notes

- Only `refs/notes/commits` is read, at its tip, and only on the commit page.
- The commit is resolved through the `RefView` first. A hidden commit answers 404 before any note is read, so the page says nothing about it.
- The lookup follows Git's fan-out folders (`ab/cd/…`) by the commit's SHA. It never lists the notes tree.
- A tree object over 8 MiB is not read, and the page shows no note. Git itself splits large notes trees into folders.
- At most 64 KiB is read. A longer note is cut at a line and says so. A note with a NUL byte shows "This note is binary."
- The text is plain and escaped: no Markdown, links or mentions.
- The card says that the note came after the commit and that the signature doesn't cover it. Otherwise a forged `Reviewed-by:` beside a Verified badge would look signed.
- A note that can't be read is logged, and the page renders without it.

### Reading `.gitattributes`

- A new package, `internal/gitattributes`, parses and matches. go-git's own package can't be used on pushed content: `dist/ linguist-generated` and a line of `""` both make it panic, and one invalid line drops the rest of the file (checked at v5.19.4).
- It follows Git's rules: a deeper file wins over a shallower one, a later line over an earlier one. It knows `-attr`, `!attr`, `attr=value`, quoted patterns, the built-in `binary` macro and `[attr]` macros of the root file. A pattern that ends in `/` matches nothing, as in Git.
- It keeps only rules that set `diff`, `linguist-generated`, `linguist-vendored` or `linguist-language`, directly or through a macro.
- It reads the files of a commit's tree only, never `info/attributes` or a symlink.
- Limits: 512 KiB a file, 2,048 bytes a line (Git's limit), 10,000 kept rules and 50,000 kept attributes a commit, and 20 million steps for a diff or 200 million for a language count. A step is about one byte compared. A file, line or rule past its limit is ignored. Past the steps, attributes are ignored altogether, so a file is shown rather than hidden.

### Diffs

- `service.FileDiff` gains `Generated bool`, `DiffOff bool` and `Language string`. `DiffOff` is `-diff` or `binary` on a file that is text. `IsBinary` keeps its meaning.
- The attributes come from:

  | Diff                                                                   | Commit                         |
  | ---------------------------------------------------------------------- | ------------------------------ |
  | Pull request Files tab, all its ranges, compare page, New pull request | The merge base                 |
  | Commit page                                                            | The commit itself, as it lands |

- A file is matched by its new path, and a deleted file by its old one.
- Only the folders above the changed files are read, so the cost follows the diff and not the repository.
- A marked file is collapsed with a **Generated** or **Diff off** badge. The badge replaces "Large diff". Its lines stay in the page, its counts stay in the totals, and comments on its lines work.
- On the Files tab a marked file with an unresolved thread starts open.
- `linguist-vendored` changes nothing in a diff.
- `linguist-language` picks the highlighter for a diff. An unknown name falls back to the file name.
- `.patch`, `.diff`, merges, code owners, secret scanning and push rules ignore attributes. They must see every change, and a patch has to apply.
- The commit and comparison JSON gain `generated` on a file. `binary` keeps its meaning.

### Language stats

- The stats use the attributes of the commit they count, which is the default branch's tip.
- `linguist-generated` and `linguist-vendored` leave a file out. `-linguist-vendored` counts a file in `vendor/` or another folder that is left out today.
- `linguist-language` takes a name from the languages Cloudzilla counts or has a colour for, in any case. Another name is ignored, so pushed text never reaches the page.
- The cache is keyed by commit, so a change to `.gitattributes` is a new entry. The stored main language is recomputed by the push, as today.
- After the upgrade, the repository page is right at once. A repository card keeps the old main language until the next push.

### Schema

No migration, configuration key or route.

## Testing Decisions

- `internal/gitattributes`: a table of patterns whose expected values come from `git check-attr`, and a fuzz test.
- Service tests: a pull request that adds `* -diff` or `* linguist-generated` marks nothing in its own diff. Nested files, renames and deletes. Attributes past each limit.
- Notes: fan-out at 0, 1 and 2 levels, a note that is binary, too long or markup, and a commit on a private branch that answers as a missing one.
- Languages: each attribute, `-linguist-vendored`, an unknown language, and a new commit that changes only `.gitattributes`.
- A benchmark of a language count on 100,000 files, before and after.
- Pages and mocks in light and dark at 1440, 820 and 390.

## Out of Scope

- Writing notes on the web, other notes refs, and notes in the commit list, `.patch` or the API
- Notes in imports and mirrors, which copy branches and tags only
- `linguist-documentation`, `linguist-detectable`, `diff=<driver>`, `textconv`, `merge` and `text`/`eol`
- Attributes in code search, code navigation and contributor line counts

## Further Notes

- Stream 18 moves the diff templates into a shared file card. This stream keeps its state on `FileDiff` and its template edits small, so either can merge first.
