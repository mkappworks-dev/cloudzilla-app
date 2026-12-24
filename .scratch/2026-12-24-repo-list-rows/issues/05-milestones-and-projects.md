# Milestones and projects become rows

Created: 2026-12-24
Category: enhancement
Status: ready-for-agent

Spec: [../spec.md](../spec.md). Mocks: `milestones.html`, `project.html`.

## What to build

Replace `milestoneCard` in `pages/milestones.templ` with rows in one card per tab, and give `pages/projects.templ` the same layout. Both share one progress cell: the bar with its counts below. The card is not `overflow-hidden`, because the last row's menu opens past its edge.

## Acceptance criteria

- [ ] Milestones show progress and due date in columns, "Overdue" in red above the date, and "Ready to close" beside the title
- [ ] The Closed tab shows the close date
- [ ] A milestone or project with nothing in it says so instead of drawing an empty bar
- [ ] A project's progress still names its last column ("2 of 8 in Done")
- [ ] Every menu item works, on the last row too, and a reader sees no menu
- [ ] Both tabs, their arrow keys, the project filter and the empty messages work as before
- [ ] Matches its mocks in light and dark at 1440, 820 and 390, with no sideways scroll
