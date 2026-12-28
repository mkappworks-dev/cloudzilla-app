# 06: Lists, search and references

Created: 2026-12-27
Category: enhancement
Status: done
Blocked by: 05

Spec: [../spec.md](../spec.md) (Every read path)

## What to build

- `pullVisibleTo` in the lists, counts, search, palette, suggestions, participants, milestones, boards, card picker,
  bulk actions, `#N` autolinks, linked issues, the issue timeline and the personal lists.

## Files

- `internal/store/pull_store_list.go`, `search_store.go`, `milestone_store.go`, `project_store.go`,
  `issue_store_participants.go`, `issue_event_store.go`
- `internal/service/bulk_service.go`, `attention_service.go`
- `internal/handler/render_helpers.go`, `home_page_handler.go`

## Acceptance criteria

- [x] Every query on `pull_requests` that answers a viewer uses the rule, or its exemption is written down
- [x] Totals and pages agree with the rows shown
- [x] A hidden card is blanked, and can't be moved by someone who can't see it

## Queries that don't use the rule

- `ListOpen`, `ListOpenByHeadBranch`, `ListOpenFromHead` and `GetManyByIDs`: the server's own work, or
  ids that the caller has already filtered.
- `BaseBranches`, `ReviewStates` and `CommitStatusStore.ListStatesByPullIDs`: rule lookups and ids from a filtered list.
- `AssignedAtForUser` and the ids of awaited reviews and mentions: joined to `ListForUser` and `ListByIDs`, which filter.
- `AttachmentStore`'s sweep, `ImportedAuthorStore.Claim` and the milestone setters: nothing is returned.
- `ImportedAuthorStore.threads` leaves out every pull request on a list, because its reader is not a member.
- Notifications and the feed are ticket 09, Runs are ticket 10, exports are ticket 11.

Repository lists take a `RefView`, so admin mode shows everything. Queries across repositories, `#N` links and boards use
`pullVisibleTo`, which has no admin mode, like the private-issue rule.
