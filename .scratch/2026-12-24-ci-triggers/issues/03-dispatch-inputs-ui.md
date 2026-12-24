# workflow_dispatch inputs: the Run workflow form

Created: 2026-12-24
Category: enhancement
Status: done
Blocked by: 02

Spec: [CI triggers](../spec.md).

## Scope

- The Run workflow popover on the Actions tab renders the selected Workflow's inputs: text box, checkbox, select or
  number box, with descriptions and defaults. Changing the Workflow or ref re-fetches the fields as an HTMX fragment.
- A validation error re-renders the popover with each message under its field.
- The Run page lists a dispatched Run's inputs.
- The standing mock in `mockups/` changes in the same commit, with the error state.

## Files

- `internal/view/pages/actions.templ`, a fragment in `internal/view/fragments/`, `internal/view/viewmodels_*.go`
- `internal/handler/actions_handler.go`, `internal/router/router.go`
- `mockups/` (Actions page)

## Acceptance criteria

- [x] A router page check renders each input type and the error state
- [x] Works without the fragment fetch when JavaScript is off (the form still posts)
- [x] Mock and real page checked in light and dark at 1440, 820 and 390
