# 12: Docs, glossary, ADR and end-to-end checks

Created: 2026-12-26
Category: enhancement
Status: done
Blocked by: 02 to 11

Spec: [../spec.md](../spec.md) (all)

## What to build

`docs/sso.md` (its "SAML group mapping is not supported" included), `access-control.md`, `organizations.md`, `configuration.md`, `api-reference.md`, `username-rename.md`, the CLAUDE.md doc list, `GLOSSARY.md`, an ADR on never linking by email, and the roadmap page. Setup steps for Entra and Okta.

## Files

`docs/`, `GLOSSARY.md`, `CLAUDE.md`

## Acceptance criteria

- [x] A real SCIM client in Docker creates, renames, groups and suspends a person, with its requests kept as fixtures
- [x] The docs name the risk of a stolen token
- [x] Stream 11's criteria are ticked and its Status is `done`
- [x] Lint, unit and integration tests and `npm run fmt:check` pass
