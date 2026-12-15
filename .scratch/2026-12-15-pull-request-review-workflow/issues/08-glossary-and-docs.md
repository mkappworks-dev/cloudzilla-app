# 08: Glossary and final doc pass

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent
Blocked by: 03, 04, 06, 07

Spec: [../spec.md](../spec.md) (Docs and vocabulary)

## What to build

- `GLOSSARY.md` "Code review": **Conflict resolution** and **Compare** as defined in the spec, with the terms it
  avoids ("conflict editor", "diff view").
- Read the docs each earlier ticket touched end to end: `docs/pr-merge.md` (the "no in-browser conflict editor" claim
  must be gone everywhere, the "Not offered" list for forks still true), `docs/api-reference.md`,
  `docs/code-browser.md`, `mockups/COVERAGE.md`.
- Run `npm run fmt`; set this spec's `Status: done` once every ticket is.

## Acceptance criteria

- [ ] `grep -rn "no in-browser conflict" docs internal` finds nothing
- [ ] Glossary terms used as defined in the spec, tickets and docs
- [ ] `npm run fmt:check` passes
