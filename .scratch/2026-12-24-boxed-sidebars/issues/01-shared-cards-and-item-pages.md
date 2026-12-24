# Issue, discussion and milestone pages use sidebar cards

Created: 2026-12-24
Category: enhancement
Status: ready-for-agent
Blocked by: none

Spec: [../spec.md](../spec.md). Mocks: `issue_detail.html`, `issue_detail_closed.html`, `discussion_detail.html`, `discussion_detail_locked.html`, `milestone_detail.html`.

## What to build

Put the four cards in one shared place in `internal/view/components`, then use them on `issue_detail.templ`, `discussion_detail.templ` and `milestone_detail.templ`. The assignee, label, milestone and linked-item groups are shared with the pull request page (`sidebar.templ`, `fragments/milestone_sidebar.templ`, `fragments/linked_issues_sidebar.templ`), so they lose their choice between two looks.

## Acceptance criteria

- [ ] Issue and discussion details sit in one grouped card, and subscribe, pin, lock and delete in a button card below it
- [ ] Milestone shows a Progress card, then dates, then buttons
- [ ] `SidebarHeadingClass` and `SidebarGroupClass` take no argument
- [ ] The pull request sidebar renders as before
- [ ] Pickers open over the card without being clipped, and still work after an HTMX swap
- [ ] A reader without write access sees no empty button card
- [ ] Matches its mocks in light and dark at 1440, 820 and 390, with no sideways scroll
