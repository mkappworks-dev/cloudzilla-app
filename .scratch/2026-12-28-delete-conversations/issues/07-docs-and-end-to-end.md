# 07: Docs and the marker test

Created: 2026-12-28
Category: enhancement
Status: ready-for-agent
Blocked by: 05, 06

Spec: [../spec.md](../spec.md)

## What to build

- A new `docs/deleting.md`, the CLAUDE.md list, the glossary, and the docs the spec names.
- "Not supported" sections, `docs/api-reference.md` (`410`), `docs/webhooks.md`, `docs/configuration.md` (`gc`).
- The marker test over the database, every route, search, feed, export and storage.
- The stream page set to `done`.

## Files

- `docs/`, `GLOSSARY.md`, `CLAUDE.md`, `mockups/`

## Acceptance criteria

- [ ] The marker is found nowhere
- [ ] Real pages checked in light and dark at 1440, 820 and 390
- [ ] Lint, race, integration and format checks pass
