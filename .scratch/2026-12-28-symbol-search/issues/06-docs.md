# 06: Docs, roadmap and measurements

Created: 2026-12-28
Category: enhancement
Status: ready-for-agent
Blocked by: 05

Spec: [../spec.md](../spec.md)

## What to build

- `docs/code-navigation.md`, `api-reference.md`, `private-branches.md`, `GLOSSARY.md` if a term is new.
- `docs/roadmap/streams/41-symbol-search.md`: criteria ticked, Status `done`.
- The large-repository numbers for the PR, with what an upgrade costs: `symbols.Version` goes up, so each repository is
  read again on its first lookup. Measure time and memory for that.

## Acceptance criteria

- [ ] `npm run fmt:check` passes
- [ ] The live check covers light and dark at 1440, 820 and 390
