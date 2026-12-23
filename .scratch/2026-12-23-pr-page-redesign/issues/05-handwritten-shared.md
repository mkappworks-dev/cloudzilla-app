# Hand-written buttons and badges: shared components and fragments

Created: 2026-12-23
Category: enhancement
Status: ready-for-agent
Blocked by: 03, 04

Spec: [../spec.md](../spec.md).

## What to build

The pieces that appear on many pages (list rows, sidebars, comments, dialogs) use the new button and badge styles.

## Scope

- Across `internal/view` 153 outlined buttons in 73 files have no fill, and 109 badges in 51 files write their own
  classes. This batch is `components/` and `fragments/`; ticket 06 is `pages/`. Each file is opened once, for both.
- Use the shared component where the markup allows it, else its classes.
- Outdated is grey, and Changed since you viewed and its dot in the file list are blue.

## Acceptance criteria

- [ ] No outlined button in the two folders has a transparent fill, and no badge there has its own colours, apart from
      repository labels
- [ ] Tests that name an old class are updated
- [ ] Issue, pull request, repository and discussion lists match their mocks
