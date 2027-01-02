# 02: Read .gitattributes from a commit

Created: 2027-01-01
Category: enhancement
Status: done
Blocked by: None

Spec: [../spec.md](../spec.md) (Reading `.gitattributes`)

## What to build

- `internal/gitattributes`: parser, macros, matcher and limits.
- A reader in `internal/service` that loads the files above a path from a tree, each folder once.

## Files

- `internal/gitattributes/`, `internal/service/attributes.go`

## Acceptance criteria

- [x] Agrees with `git check-attr` on the pattern table
- [x] No input panics, and an invalid line drops only itself
- [x] Each limit holds, and past it the files are shown
