# 03: Caches card in repository settings

Created: 2026-12-24
Category: enhancement
Status: done
Blocked by: 02

Spec: [../spec.md](../spec.md) (Dependency cache, UI)

## What to build

- A **Caches** card under Settings, CI/CD: use against the cap, and the 50 most recently used caches with key, branch or
  pull request, size and last use. Delete on each, Delete all, both with a confirmation. An empty state, and a line when
  caching is off for the Instance.
- Delete is a `CanManage` form post that swaps the card, like the secrets card.
- The standing mock changes in the same commit.

## Files

- `internal/view/fragments/ci_caches.templ` (new), `internal/view/pages/ci_settings.templ`, view models
- `internal/handler/`, `internal/router/router.go`
- `mockups/repo_settings_ci.html`, `mockups/COVERAGE.md`

## Acceptance criteria

- [x] A repository admin sees use and caches; a writer gets `403`; another repository's cache id is `404`
- [x] Delete and Delete all remove rows and objects
- [x] Router page check for the filled, empty and off states
- [x] Mock and real page checked in light and dark at 1440, 820 and 390
