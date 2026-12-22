# Branches and tags: cut ages, unnamed pull request, tags out of reach

Created: 2026-12-22
Category: bug
Status: done

From the wave 15 re-score (audit.md, "Wave 15 re-score"): Codex findings 13, 14, 64 and 65; Claude shard 1 (17), shard 4
(35), shard 7 (38) and shard 8 (21). States `refs`, `w11-refs-branch-context`, `w12-refs-tags`,
`w15-tags-with-releases`, `refs-delete-branch-dialog`.

## Problem

At 390 message, author and age share one cut line that ends "· 3…". Delete is a bare trash icon beside History. The
delete dialog counts "1 open pull request" without naming it. Search covers branches only and tags start under every
branch.

## Scope

- The age is never cut; only the message is
- Delete moves behind a labelled menu at 390
- The dialog names and links the pull requests it affects
- A jump to Tags and a tag filter

## Acceptance criteria

- [x] At 390 every row shows a whole age
- [x] The delete dialog links each affected pull request
- [x] Mock and real match in both themes

## Comments

Claude (2026-12-22): only the message is cut. Below `md` Delete sits in a "More" menu, with History, because the row is too narrow for both.
The dialog links each open pull request; one in a repository the viewer cannot read is counted but not named. The page
opens with jumps to Branches and Tags, and `tq` filters the tags without dropping the branch search.
