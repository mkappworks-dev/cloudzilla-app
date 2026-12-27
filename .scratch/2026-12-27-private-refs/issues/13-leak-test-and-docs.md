# 13: Leak test, docs and end to end

Created: 2026-12-27
Category: enhancement
Status: done
Blocked by: 03, 04, 05, 06, 07, 08, 09, 10, 11, 12

Spec: [../spec.md](../spec.md) (Testing; Every read path)

## What to build

- The leak test over every route, and its positive twin.
- `docs/private-branches.md` with the rule, the `RefView` interface for later streams and the table of read paths; links
  from CLAUDE.md and the affected docs.
- The seed gets a private branch. The stream page is ticked and set to `done`.

## Files

- `internal/router/`, `internal/seed/`
- `docs/`, `CLAUDE.md`, `mockups/COVERAGE.md`

## Acceptance criteria

- [x] The leak test covers every route for the three viewers, and fails for a route it doesn't know
- [x] Turning off any one check makes it fail
- [x] Native git and `cz` run end to end against a throwaway server
- [x] Lint, unit and integration tests and `npm run fmt:check` pass
