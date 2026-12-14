# Gist files count one line too many

Created: 2026-12-14
Category: bug
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/wave-9-data-accuracy` | `.worktrees/fix+wave-9-data-accuracy` | — | polish (wave 9 findings) | XS | Content +0.05 |

## Problem

The `main.go` gist file is `package main\n\nfunc main() {}\n`, three lines, and its header says "4 lines · 29 B"
(`gist`). A blob of a repository counts the same way as git: `.gitignore` with two newline-terminated lines says
"2 lines" (`blob`). The gist helper in `internal/view/pages/gist_detail.templ` counts newlines plus one, so any file
ending in a newline is one over.

## Scope

- Count lines like the blob view: a trailing newline doesn't start a line; an empty file is 0 lines; a file without a
  trailing newline still counts its last line.
- A table test for those three cases.

## Acceptance criteria

- [x] A gist file and the same content as a repository blob report the same line count
- [x] No mock change (the mocks' sample counts are already right); the PR says so

## Verification

Open the seeded `a11y fixture` gist; it says "3 lines".

## Comments

2026-12-14 (wave 9 re-score): opened by ticket 22.

2026-12-14 (implemented): `gistFileStats` no longer counts the newline ending the last line; a table test covers empty, trailing-newline and no-trailing-newline content, and a seeded gist's header matches its raw file. No mock change.
