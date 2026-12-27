# 06: Lists, search and references

Created: 2026-12-27
Category: enhancement
Status: ready-for-agent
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

- [ ] Every query on `pull_requests` that answers a viewer uses the rule, or its exemption is written down
- [ ] Totals and pages agree with the rows shown
- [ ] A hidden card is blanked, and can't be moved by someone who can't see it
