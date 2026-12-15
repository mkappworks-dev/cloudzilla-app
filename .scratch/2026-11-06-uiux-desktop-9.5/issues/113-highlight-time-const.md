# The markdown highlight time limit became a variable without need

Created: 2026-12-15
Category: refactor
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/wave-9-pull-create` | `.worktrees/fix+wave-9-pull-create` | — | polish (wave 9 review follow-ups) | XS | — |

## Problem

#395 changed `highlightBytes` and `highlightTime` in `internal/markdown/markdown.go:80-81` from constants to variables
so that `export_test.go` can shrink the byte limit. Only `highlightBytes` is overridden, so `highlightTime` is
needlessly mutable.

## Scope

Make `highlightTime` a constant again. Leave `highlightBytes` as a variable, since the test needs it.

## Acceptance criteria

- [x] `highlightTime` is a `const`; `go test ./internal/markdown/` passes

## Verification

`go test ./internal/markdown/`.

## Comments

2026-12-15 (wave 9 post-merge review): opened from the read-only review of the merged wave 9 PRs.

2026-12-15 (wave 9 pull create): done. `highlightTime` is a `const` again; `highlightBytes` stays a variable for the test.
