# 02: Show the totals

Created: 2026-12-26
Category: enhancement
Status: done
Blocked by: 01

Spec: [../spec.md](../spec.md) (Rules; API; Mock)

## What to build

- `ImportKindRow` gets the total; the row text and the bar as in the mock.
- `total` in the `counts` of the API answer.
- `docs/repo-import.md` and `docs/api-reference.md`; `mockups/COVERAGE.md` if a state is added.

## Files

- `internal/view/viewmodels_import.go`, `internal/view/pages/repo_import.templ`, `internal/handler/repo_import_handler.go`, `docs/`, `mockups/repo-import.js`

## Acceptance criteria

- [x] Waiting, active and stopped rows show "N of T" where the total is known, and done rows only N
- [x] The bar never passes 100%, and a total below what was settled is dropped
- [x] An import from before the migration looks as it did
- [x] A screen reader hears "301 of 903 imported"
- [x] The API only gains fields
- [x] Mocks and real pages are checked in light and dark at 1440, 820 and 390
- [x] `npm run fmt:check`, lint, unit and integration tests pass
