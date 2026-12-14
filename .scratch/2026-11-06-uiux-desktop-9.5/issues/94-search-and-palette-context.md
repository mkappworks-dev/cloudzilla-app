# Search, code search and the command palette

Created: 2026-12-14
Category: enhancement
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/counts-labels-and-legends` | `.worktrees/fix+counts-labels-and-legends` | — | polish (wave 7 findings) | S | IA +0.1, Content +0.1 |

## Problem

1. Code search shows a path and a snippet with no line numbers; the language filter is a free-text box (`code-search`; both). The search forms don't say what scope or syntax is supported (`search`).
2. Command palette recents omit the repository, so "#25" is ambiguous, and entries are duplicated between recent and results (`command-palette`; Codex).

Shot names refer to the wave 7 capture (spec.md, Comments, 2026-12-14).

## Scope

- Numbered context lines and a clear file path for each hit; language choices instead of free text; one line of supported syntax.
- Owner and repository as secondary text in palette rows, with deduplication.

## Acceptance criteria

- [x] Each item in Scope done
- [x] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 7 re-score): opened by ticket 22.

2026-12-14 (implemented): decisions, since the ticket left them open.

- Code search: each hit names the repository on a muted line above the file path, and the snippet is numbered from the
  first line the index found it on. The store counts the newlines before the snippet for the page of rows only, so a
  hit whose snippet can't be located shows no numbers rather than wrong ones. The path links to `#L<line>`. Context is
  the snippet's own lines (about 15 words), not a fixed number of lines around the match.
- The language filter is a select of 16 languages mapped to extensions by the existing `langToExt`; an old `?lang=`
  value outside the list stays as an extra option. One line under each search form says what is matched: code search
  needs every word, ignores case and has no quotes or operators; the main search matches each word as a prefix.
- Palette: a recent issue or pull request reads "#25 · owner/repo" (the repository is taken from the link for rows saved
  earlier), and a row listed under Recent is not repeated under the repository's open issues and pull requests.
