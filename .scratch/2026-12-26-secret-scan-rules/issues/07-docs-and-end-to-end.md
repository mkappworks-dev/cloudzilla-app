# 07: Docs, glossary and end-to-end

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: 01, 02, 03, 04, 05, 06

Spec: [../spec.md](../spec.md) (Testing Decisions)

## What to build

- Rewrite `docs/secret-scanning.md` for modes, paths, custom rules and re-checks. Update `docs/configuration.md` and `GLOSSARY.md`.
- Remove the "ahead of the app" note from `mockups/COVERAGE.md`.
- Native git over HTTP and SSH against a throwaway server: `block`, `alert`, a test path, an enforced rule, a custom rule.

## Files

- `docs/`, `GLOSSARY.md`, `mockups/COVERAGE.md`

## Acceptance criteria

- [ ] Every case above recorded with its real refusal line
- [ ] `npm run fmt:check`, `make lint` and `make test-integration` pass
- [ ] Every ticket and the spec set to `done`
