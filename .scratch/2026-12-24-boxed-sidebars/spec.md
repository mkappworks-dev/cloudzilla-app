# Every sidebar uses the pull request page's cards

Created: 2026-12-24
Category: enhancement
Status: ready-for-agent

Docs: [mockups](../../mockups/README.md), [list-pattern](../../docs/list-pattern.md), [code-browser](../../docs/code-browser.md), [ui-overhaul-class-map](../../docs/ui-overhaul-class-map.md).

Mocks: `sidebars.html` holds the rules and links to every page. The mocks are approved and already on this branch.

## Problem Statement

The pull request page, Overview and the profiles draw their sidebars as bordered cards. Every other page still draws loose headings on the page background, in several widths, gaps and heading styles, so moving between pages feels like moving between products.

The repository's Code page repeats the owner and name the top bar already shows. Its folder, file and blame pages each start with a different title, so the branch picker and path jump when a file is opened.

## Solution

Every sidebar is built from four cards: titled, grouped, buttons and navigation. The Code page loses its title row and starts at the branch picker; folder, file and blame pages put the path beside that picker, at the same spot. People in a sidebar sit in one row of avatars.

## User Stories

1. As a reader, I want every sidebar drawn the same way, so that I know where to look on any page.
2. As a contributor, I want an issue's or discussion's details in one card and its buttons in another, so that I do not mistake a fact for an action.
3. As a repository visitor, I want the files at the top of the Code page, so that I do not scroll past a repeated title.
4. As a repository visitor, I want Watch, Star and Fork in one line above About, and above the files on a phone, so that they are always easy to reach.
5. As someone reading code, I want the branch picker and path to stay put when I open a folder or file.
6. As a reader, I want people side by side with a "+N" button, so that a long list does not push the rest down.
7. As a keyboard or screen reader user, I want every page to keep one `h1`, and every avatar to have a name.

## Implementation Decisions

- **Cards.** Titled: one subject with its own content or link, rows edge to edge. Grouped: short facts under one another, divided by lines. Buttons: no title, always last, delete with a red edge. Navigation: on the left, from `lg` (`md` on notifications). No card sits inside another.
- **Headings** are 12px, medium weight, full-strength text.
- **Widths.** 280px on the right and 224px for navigation on the left. The repository and Overview keep 320px and file lists keep 260px. The column gap is `gap-8` and cards are `gap-4` apart.
- **Small screens keep their controls**: section pickers, strips and drawers do not change.
- Issues, discussions and pull requests share one look, so the `cards bool` parameter of `SidebarHeadingClass` and `SidebarGroupClass` goes away.
- **Code page.** The visible title goes and the `h1` stays for screen readers. The description and "Forked from" move into About, whose star and fork counts go. The Archived and Mirror badges go with the title, because the banner above says the same. Below `lg` the description also shows above the summary strip.
- **Watch, Star and Fork** are one row, drawn once: above About from `lg`, above the files below it. They are not merged into Insights, whose rows are links to pages.
- **Sidebar order on the Code page:** Watch/Star/Fork, About, Insights, Releases, Languages, Contributors, Activity heatmap.
- **Path.** The breadcrumb starts at the repository name, without the owner. The file card's header shows lines and size instead of repeating the path.
- **People.** Six avatars, then a "+N" chip from `static/sidebar-folds.js`. A person alone keeps their name, and so do assignees, who wrap in a row. Reviewers stay one per line, because each has a status. Organizations on a profile stay one per line, because a letter in a square says little. This narrows the "People on a row" rule of list-pattern.md to lists, so ticket 07 updates that section.

## Testing Decisions

Test rendered pages through the router and components: what is present for a reader, a writer and a signed-out visitor, not class strings. Check each page against its mock in light and dark at 1440, 820 and 390.

## Out of Scope

- The rows of the repository's pull request, issue, discussion, milestone and Actions lists, which have [their own spec](../2026-12-24-repo-list-rows/spec.md).
- Opening a file without a full page load in the app. The mocks do it so that they are easier to click through.
- The project board's card dialog.
