# 02: Outline of a file

Created: 2026-12-28
Category: enhancement
Status: ready-for-agent
Blocked by: 01, and the merge of `fix/code-navigation-memory`

Spec: [../spec.md](../spec.md) (What it lists, Reading a file)

## What to build

- `internal/symbols`: a function that turns a path and its content into ordered entries with name, kind, line, depth and
  the owning type's name, and says whether part of the file was skipped.
- A method on `SymbolService` that takes a `RefView`, a commit and a path.

## Acceptance criteria

- [ ] A fixture per language covers nesting, methods outside their type and left-out kinds
- [ ] A script wrapped in an unnamed function lists its functions
- [ ] The stored index is byte for byte what it was, and `symbols.Version` is unchanged
- [ ] The hostile inputs stay within the limits
