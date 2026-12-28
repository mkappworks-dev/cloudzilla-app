# 06: Docs, roadmap and measurements

Created: 2026-12-28
Category: enhancement
Status: ready-for-agent
Blocked by: 05

Spec: [../spec.md](../spec.md)

## What to build

- `docs/code-navigation.md`, `api-reference.md`, `private-branches.md`, `GLOSSARY.md` if a term is new.
- `docs/roadmap/streams/41-symbol-search.md`: criteria ticked, Status `done`.
- The large-repository numbers for the PR, measured again after the memory fix, which parses two files at once where the
  spec's times used three. Include time and memory of a first read. Code navigation first ships in v0.14.0, so only a
  server that ran `main` before has rows to read again.

## Acceptance criteria

- [ ] `npm run fmt:check` passes
- [ ] The live check covers light and dark at 1440, 820 and 390
