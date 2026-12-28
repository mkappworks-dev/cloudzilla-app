# 02: Find names in a file

Created: 2026-12-28
Category: enhancement
Status: ready-for-agent
Blocked by: None

Spec: [../spec.md](../spec.md) (Finding names)

## What to build

- A package that turns a path and its content into definitions (name, kind, position) and references (name, position),
  or "skipped" with a reason. It alone imports `gotreesitter`.
- The identifier at a line and column, for a click.
- Definition queries for the twelve languages, and a version number that changes with them.
- Time and memory limits, and recovery from a panic.

## Acceptance criteria

- [ ] A fixture per language covers its functions, methods, types, constants and fields
- [ ] Names in comments and strings are absent
- [ ] A hostile-input test over every grammar stays within the limits
- [ ] Only the twelve grammars are linked; the binary's growth is noted for the PR
