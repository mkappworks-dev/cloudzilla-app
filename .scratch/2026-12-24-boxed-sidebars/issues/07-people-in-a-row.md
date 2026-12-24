# People in a sidebar sit in one row

Created: 2026-12-24
Category: enhancement
Status: ready-for-agent
Blocked by: 01, 05

Spec: [../spec.md](../spec.md). Mocks: `discussion_detail.html?size=many`, `org_profile.html`, `repo.html`, `release_detail.html`, `issue_detail.html`.

## What to build

Share the pull request page's participants row (`participantsGroup` in `pull_sidebar.templ`) with discussion participants, an organization's People (`org.templ`) and the Code page's contributors. Release contributors and assignees keep names.

## Acceptance criteria

- [ ] At most six avatars show, then "+N", which opens and closes the rest
- [ ] An organization's "+N" opens its People tab
- [ ] Every avatar has a tooltip and an accessible name, and the ghost is not a link
- [ ] Two or more assignees sit in a row with their names and wrap
- [ ] `docs/list-pattern.md` says which rule applies in a sidebar
- [ ] Matches its mocks in light and dark at 1440, 820 and 390, with no sideways scroll
