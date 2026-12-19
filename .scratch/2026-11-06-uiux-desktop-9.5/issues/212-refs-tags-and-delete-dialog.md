# Tags without dates or releases; phone tag rows; delete branch dialog

Created: 2026-12-19
Category: enhancement
Status: ready-for-agent

From the wave 14 re-score (audit.md, "Wave 14 re-score"): Codex findings 43 and 44; Claude shard 1 (findings 33 and 34), shard 4 (30), shard 6 (21 and 22) and shard 7 (30). States `refs`, `w12-refs-tags`, `w11-refs-branch-context`, `refs-delete-branch-dialog`.

## Problem

Tags show only name and hash: no date, release link or search. At 390 each tag puts History and an unlabelled trash icon on a second line. Branch rows have no Compare. The delete dialog describes consequences generically without naming affected pull requests.

## Scope

- Tags show date and a link to their release
- Tag actions stay on the row at 390 and the delete icon has an accessible name
- Branch rows get Compare
- The delete dialog names how many open pull requests it closes

## Acceptance criteria

- [ ] Tags carry a date and release link
- [ ] The delete dialog names its effect
- [ ] Mock and real match in both themes
