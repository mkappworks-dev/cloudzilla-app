# Personal account opens Overview, and Overview stops looking like the profile

Created: 2026-12-23
Category: enhancement
Status: done

Docs: [organizations](../../docs/organizations.md), [mockups](../../mockups/README.md).

## Problem Statement

The header's account switcher sends "Personal" to `/{username}`, the public profile, not to the pages the account works
from. Overview (`/`) and the profile are both headed with the bare username, so they are hard to tell apart. On a page of
an owner the viewer has no role with, the switcher shows that owner's name but its menu has no row for them.

## Solution

"Personal" opens Overview. Overview is headed "Overview" and links to the profile. The menu starts with a "Viewing" row
when the page belongs to an owner the viewer has no role with. Overview and the profile stay separate pages.

## User Stories

1. As a signed-in user, I want "Personal" to open Overview, so that the switcher takes me back to my own work.
2. As a signed-in user, I want Overview headed "Overview", so that I don't mistake it for my public profile.
3. As a signed-in user, I want a link from Overview to my profile, so that I can see what others see.
4. As a signed-in user, I want "Your profile" to stay in the avatar menu, so that the profile is reachable everywhere.
5. As an organization owner, I want the organization's row to open its profile page, so that I land on its Overview tab.
6. As an organization member, I want the same destination as an owner, so that a link means the same thing to everyone.
7. As a visitor to someone else's repository, I want a row for its owner, so that I can open their profile.
8. As a visitor to a user or organization I have no role with, I want the switcher menu to list the name it shows.
9. As a user on my own or my organization's pages, I want no "Viewing" row, so that no owner is listed twice.
10. As a signed-out visitor, I want the page headed "Repositories" with no profile link, as before.

## Implementation Decisions

- Role never changes a destination: every owner but the viewer links to `/{owner}`.
- The "Viewing" row is derived from data the base page already holds (the owner in context and the viewer's
  memberships). No new query.
- The row sits above the "Account / orgs" label and is not part of the switcher filter.
- `owner / repo` links inside pages keep going to `/{owner}`, also for the viewer's own account.

## Testing Decisions

- Tests assert the rendered links and headings, through the two seams that exist: rendering the base layout and
  rendering the Home page. Prior art: the switcher tests of the layout package and the first-run tests of the pages
  package.

## Out of Scope

- Merging Overview and the profile, or removing the commit heatmap from Overview.
- The switcher on phones, where repository pages hide it.
