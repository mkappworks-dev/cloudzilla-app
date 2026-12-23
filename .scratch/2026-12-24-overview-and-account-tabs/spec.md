# Overview and account tabs show what to act on

Created: 2026-12-24
Category: enhancement
Status: done

Docs: [organizations](../../docs/organizations.md), [list-pattern](../../docs/list-pattern.md), [mockups](../../mockups/README.md).

Mocks: `home.html`, `my_repositories.html`, `stars.html`, `gists.html`, `my_pulls.html`, `my_issues.html`, `attention.html`, `activity.html`, `organizations.html`.

## Problem Statement

Overview repeats the Repositories tab and spends its first row on totals, so it does not say what needs doing. The account tabs draw 1350px-wide rows with everything bunched at the left: numbers do not line up, nearly every repository row carries a "Public" badge, and each tab has its own filter bar. Organizations says little beyond a name and a member count. Overview also has bugs: a signed-out visitor sees "Needs your attention", the list is uncapped, and the private and public counts change with the filter.

## Solution

Overview opens on the four things waiting for the viewer, each a tab with its own short list, then branches they pushed without opening a pull request, then the commit heatmap. Recent repositories and activity sit beside them. Every account tab lines its facts up in columns on a desktop and stacks them on a phone.

## User Stories

1. As a signed-in user, I want Overview to show reviews, my pull requests, assigned issues and mentions with counts, so that I know what to do next.
2. As a contributor, I want to see branches I pushed that have no pull request, so that I do not forget to open one.
3. As a signed-in user, I want recent repositories and activity beside my work, so that I can jump back in.
4. As a new user, I want first steps instead of empty boxes.
5. As a visitor, I want the public repositories and nothing personal.
6. As a repository owner, I want language, open pull requests, stars and last update in columns, so that I can compare repositories.
7. As someone offered a repository transfer, I want a button beside New repository, so that it does not push the list down.
8. As a gist author, I want a preview of the code, so that I can tell gists apart.
9. As a pull request author, I want one badge that says what each pull request waits on.
10. As an assignee, I want priority and milestone due date in the issue list.
11. As a reviewer, I want items that have waited three days or more set apart.
12. As a reader of the activity feed, I want events grouped by day with titles.
13. As an organization member, I want each organization's recent repositories, counts and my teams on one page.
14. As an organization member, I want counts to cover only repositories I can read, so that the page never reveals a private one.

## Implementation Decisions

- The shared repository, pull request and issue rows stay as they are for Search, Explore, topics, profiles and the repository lists. The account tabs get rows of their own.
- Overview's tabs link to the full lists; which tab is open is client state, kept in the URL hash.
- A branch counts as "without a pull request" when the viewer pushed it in the last 14 days, it still exists, is not the default branch, is ahead of it, and no pull request in any state has it as head. At most three are shown, newest first, and the section is absent when there are none.
- The status badge picks the first that applies: Draft, Conflicts, Changes requested, Checks failed, Checks running (approved, checks unfinished), Approved, Awaiting review. Merged and closed keep their state badge.
- The badge says "Approved", never "Ready to merge": branch rules decide that, and a cross-repository list does not load them.
- `cz-admin seed` gives the superadmin something on every tab, with times spread over two weeks.
- An attention item names the author of the issue or pull request ("opened by"), because who asked is not recorded for every kind.
- Merged and closed events record the title from now on. Older events keep showing only the number.
- "Start from a template" leaves Overview: its link has never preselected the template.

## Testing Decisions

Test through the handler and router for data rules (visibility, caps, branch detection) and through rendered components for the badge order and empty states.

## Out of Scope

- Preselecting a template on New repository.
- Recording who asked for each attention item.
- Paging inside Overview's lists.
