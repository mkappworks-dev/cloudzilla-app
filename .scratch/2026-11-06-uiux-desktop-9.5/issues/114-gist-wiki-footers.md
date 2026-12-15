# Gist and wiki form footers do not match New repository's footer

Created: 2026-12-15
Category: bug
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/wave-9-form-and-table-polish` | `.worktrees/fix+wave-9-form-and-table-polish` | — | polish (wave 9 review follow-ups) | XS | — |

## Problem

Ticket 103 aligned the creation forms with New repository's footer
(`internal/view/pages/repo_new.templ:85`: `flex items-center gap-3 pt-2 border-t border-border`), and
`docs/ui-overhaul-class-map.md` now states the convention. Two forms still differ:

1. Gist new and edit (`gist_new.templ:82`, `gist_edit.templ:87`) use `pt-5`, so the space between the footer border and
   the buttons is 12px larger than New repository's.
2. Wiki new and edit (`wiki_new.templ:66`, `wiki_edit.templ:70`) use `flex items-center gap-3 pt-1` with no top
   border.

## Scope

Use the convention's classes on all four footers, and update `mockups/gist_new.html`, `gist_edit.html`,
`wiki_new.html` and `wiki_edit.html` to match.

## Acceptance criteria

- [x] All four footers match `repo_new.templ:85`
- [x] The mocks match; checked at 1440 in light and dark, with screenshots in the PR

## Verification

Seeded throwaway server: `/gists/new`, a gist's edit page, and a wiki's new and edit pages, both themes, compared with
`/new`.

## Comments

2026-12-15 (wave 9 post-merge review): opened from the read-only review of the merged wave 9 PRs.

2026-12-15 (implementation): all four footers now use `flex items-center gap-3 pt-2 border-t border-border`, as do their
mocks. Computed padding, border and gap match `/repos/new` on a seeded server at 1440, light and dark.
