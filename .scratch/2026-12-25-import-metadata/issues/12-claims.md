# 12: Offers, claims and undo

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: 08, 09

Spec: [../spec.md](../spec.md) (Claims)

## What to build

- Match public addresses to verified local ones, without storing them, and offer the token's own account to the importer.
- Claim, dismiss and undo in one transaction over every table with `imported_author_id`, with audit rows.
- Account deletion that returns claimed items to the outside name, and the claims in the account export.

## Files

- New `internal/service/imported_author_service.go`, `internal/store/imported_author_store.go`
- `internal/store/user_store_delete.go`, `internal/service/export_service.go`, `internal/model/audit_labels.go`

## Acceptance criteria

- [ ] An unverified address, a commit address and a suspended account match nothing
- [ ] An offer in an unreadable private repository is neither shown nor accepted, and answers 404
- [ ] Only the account an offer was made to can accept it
- [ ] Undo restores the ghost and the outside name everywhere
- [ ] A claimer with their own review on the pull request keeps it
- [ ] The address is in no table and no log
