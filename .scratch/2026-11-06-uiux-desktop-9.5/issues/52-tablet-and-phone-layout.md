# Tablet and phone layout

Created: 2026-12-11
Category: bug
Status: done
Blocked by: —

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/uiux-polish-wave-4` | — | ships with wave 4 | polish (wave 4) | M | Responsive (new axis) |

## Problem

The 9.5 audit covered desktop only. A first pass over all 77 real routes of `tests/a11y/routes.js` and all 105 mocks at
390px (phone) and 820px (tablet), with a horizontal-overflow probe and screenshot review, found:

1. Blob, tree and blame pages keep the 260px file tree beside the content on phones, crushing the code to about 60px.
2. On tablets every repository page's header runs 6 to 12px past the viewport: the owner name wraps and the search box
   keeps its desktop width (87 of 182 tablet checks).
3. The issue and pull request list filter menus open off the left edge of a phone.
4. Pull request, issue, repository and gist list rows wrap their metadata a word at a time on phones.
5. Notification rows cut titles to a word and clip the time.
6. The gist header actions overflow on phones; file stats wrap.
7. The new pull request form's Cancel link overflows; the comparison's commit rows hide the subject.
8. The organization profile header squeezes name, stats and actions into one row.
9. The admin users table breaks usernames and emails at hyphens.
10. Repository home and tree clip the last-commit message mid-word on phones.

## Scope

Fix each with responsive utilities, the same in the standing mocks.

## Acceptance criteria

- [x] No page or mock overflows horizontally at 390 or 820 (0 of 362 checks)
- [x] Each finding above reviewed in screenshots at both widths, light and dark
- [x] Mocks updated

## Comments

2026-12-11 (Claude): shipped. The file tree is hidden below `md`; the header's owner name truncates and the search box
narrows below `lg`; filter menus span the filter bar on phones; list rows wrap their trailing cluster onto its own line;
notification rows drop the update count on phones; the gist actions wrap; the comparison's commit rows hide author and
date on phones; the org header wraps its actions below the name; admin users cells don't wrap; the last-commit message
column is hidden on phones. Tables that scroll inside their card (audit log, admin users) are left scrolling.
