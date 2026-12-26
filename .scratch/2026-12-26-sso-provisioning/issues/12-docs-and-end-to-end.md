# 12: Docs, glossary, ADR and end-to-end checks

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: 02 to 11

Spec: [../spec.md](../spec.md) (all)

## What to build

`docs/sso.md` (its "SAML group mapping is not supported" included), `access-control.md`, `organizations.md`, `configuration.md`, `api-reference.md`, `username-rename.md`, the CLAUDE.md doc list, `GLOSSARY.md`, an ADR on never linking by email, and the roadmap page. Setup steps for Entra and Okta.

## Files

`docs/`, `GLOSSARY.md`, `CLAUDE.md`

## Acceptance criteria

- [ ] A real SCIM client in Docker creates, renames, groups and suspends a person, with its requests kept as fixtures
- [ ] The docs name the risk of a stolen token
- [ ] Stream 11's criteria are ticked and its Status is `done`
- [ ] Lint, unit and integration tests and `npm run fmt:check` pass
