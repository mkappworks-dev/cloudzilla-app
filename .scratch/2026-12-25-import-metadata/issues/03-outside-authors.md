# 03: Outside names: storage, display and comparisons

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: —

Spec: [../spec.md](../spec.md) (Outside authors, Reviews (verdicts))

## What to build

- `imported_authors` and the nullable `imported_author_id` columns.
- One view type for a person that every author line renders, replacing bare `AuthorName` strings where imported rows can appear.
- Plain-text `@names` in imported text.
- Same-person comparisons, `author:` and participants that tell outside people apart.
- Approval and requested-changes queries that skip imported rows.

## Files

- `internal/store/`: issue, pull, comment, review, line comment, event, release and search stores
- `internal/view/components/`, `internal/view/fragments/`, `internal/view/pages/`
- `internal/handler/render_helpers.go`
- `internal/db/migrations/`

## Acceptance criteria

- [ ] An outside `alice` never links to, or shows the avatar of, the local `alice`, on every page that names an author
- [ ] Two outside people on one thread get no shared Author badge and count as two participants
- [ ] `author:alice` finds only the local account's work
- [ ] An imported approval doesn't satisfy branch protection, and an imported request for changes doesn't block, in the merge box, the merge itself and the list badge
- [ ] JSON responses carry the outside name and host beside the ghost author
