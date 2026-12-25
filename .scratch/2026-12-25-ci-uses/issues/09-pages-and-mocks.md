# 09: Run page and approval box

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: 06, 08

Spec: [../spec.md](../spec.md) (Pages, Fork Runs)

## What to build

- Called Jobs grouped under their calling Job, in the graph and the list.
- Inner Steps with their action's name.
- The **Actions and workflows** card, and the states fetching, fetch failed and access withdrawn.
- The approval box with every source, its SHA and a mark on those the pull request changes, on the Run page and the
  Checks tab.
- The sources of the held Jobs in the **Review deployment** notice.
- The mocks of both pages, with COVERAGE.

## Files

- `internal/view/pages/actions_run.templ`, `pr_checks.templ`, `internal/view/viewmodels_actions.go`
- `mockups/actions_run.html`, `mockups/pr_checks.html`, `mockups/COVERAGE.md`

## Acceptance criteria

- [ ] A viewer who cannot read a source gets its name as the Workflow file has it, and no link
- [ ] The approval box marks a local action changed by the pull request, also when only its script changed
- [ ] Mock and real page match in light and dark at 1440, 820 and 390
- [ ] Router page checks for each state
