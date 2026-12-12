# Repository rows, avatar stacks and primary actions look the same everywhere

Created: 2026-12-12
Category: enhancement
Status: needs-triage
Blocked by: —

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/list-rows-and-controls` | `.worktrees/fix+list-rows-and-controls` | — | polish (wave 4 findings) | M | Visual +0.4 |

## Problem

Visual consistency is the main gap left in Visual design (wave 4, Claude):

1. Repository rows use four layouts: account repositories, stars, topic and explore differ in badges, counts, sort
   control (a native select on topic) and date style (`account-repos`, `account-stars`, `topic`, `explore`).
2. Reviewer and assignee avatar stacks are about 12px with overlapping, illegible initials (`pulls`, `account-pulls`,
   `project-detail`).
3. The primary action colour changes between black (Comment, New issue) and green (Submit review, Review changes in the
   diff toolbar), while green also means merge (`pull-conflicts-files`, `review-dialog-conversation`).
4. The create menu reuses the code icon for New repository and the plus for both Import and New gist, and covers the
   page's own New repository button (`create-menu`).
5. Branches and tags misalign the default branch's commits link; the blob header starts with an orphan separator dot;
   Delete sits tight against Edit (`repo-refs`, `repo-blob`).
6. Admin SSO placeholders (`dc=example,dc=com`) read like saved values and the enable toggles have no On/Off text
   (`admin-sso`).

Shot names refer to the wave 4 capture (spec.md, Comments, 2026-12-12).

## Scope

- One repository row component used by account repositories, stars, topic, explore and the profile.
- Avatar stacks at 20px or more, two avatars then a "+N" chip.
- Green only for merge; review controls use the standard primary.
- Distinct create-menu icons; the menu doesn't cover the page's create button.
- The refs and blob header details above fixed; SSO placeholders lighter and toggles labelled.

## Files

- `components/repo_row*`, `components/avatar*.templ`, `components/pr_list_row.templ`, `layout/layout.templ` (create
  menu), `pages/refs.templ`, `pages/blob.templ`, `pages/sso_settings.templ`; matching mocks

## Acceptance criteria

- [ ] Each item in Scope done
- [ ] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-12 (wave 4 re-score): opened by ticket 22.
