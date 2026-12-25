# 06: The `environment` input type

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: 01

Spec: [../spec.md](../spec.md) (The `environment` input type)

## What to build

- Accept `type: environment`; refuse `options` on it.
- Pass the repository's environments to `ResolveInputs`, which stays free of the database.
- Draw a dropdown in **Run workflow** and accept the value from the dispatch API.

## Files

- `internal/ci/workflow/inputs.go`, `internal/service/workflow_run_create.go`, `workflow_run_view.go`
- `internal/handler/actions_page_handler.go`, `internal/view/pages/actions.templ`, `mockups/actions.html`

## Acceptance criteria

- [ ] An unknown environment is refused under its field, in the page and the API
- [ ] The stored value has the environment's own spelling
- [ ] A repository without environments gets a message in place of an empty dropdown
- [ ] Mocks and pages checked in light and dark at 1440, 820 and 390
