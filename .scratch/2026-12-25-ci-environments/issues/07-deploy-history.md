# 07: Environments and deploy history on the Actions tab

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: 04, 05

Spec: [../spec.md](../spec.md) (Deploy history)

## What to build

- The list and history pages, read from Jobs and reviews, with an index for them.
- The environment and its URL on the Run page's Job graph and sidebar.
- Mocks first, with their rows in `index.html` and `COVERAGE.md`.

## Files

- `internal/store/workflow_run_store.go`, `internal/service/workflow_run_view.go`
- `internal/handler/environments_page_handler.go`, `internal/router/router.go`
- `internal/view/pages/actions_environments.templ`
- `mockups/actions_environments.html`, `mockups/actions_environment.html`

## Acceptance criteria

- [ ] The live commit is the last deployment that succeeded, also after a later failure
- [ ] A deleted environment's history can still be opened
- [ ] A reader sees the history and no rules or secret names; a private repository is `404` to others
- [ ] Mocks and pages checked in light and dark at 1440, 820 and 390
