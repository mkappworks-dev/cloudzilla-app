# 01: Tag rules, enforced

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: None

Spec: [../spec.md](../spec.md) (Tag rules, Every server-side path, Refusals, Data; Q1, Q2)

## What to build

- Migration, model and store for `tag_protections` and `tag_protection_allowances`.
- `TagProtectionService`: create, move and delete checks, admin bypass, audit.
- The check in `PushVet.Check`, in `CreateTag`, `DeleteTag` and `ReleaseService.Create`.

## Files

- `internal/db/migrations/`, `internal/model/`, `internal/store/stores.go`
- `internal/service/push_vet.go`, `branch_protection_rules.go` (shared allowance lookup), `release_service.go`
- `internal/handler/ref_handler.go`, `release_handler.go`

## Acceptance criteria

- [ ] Creating, moving and deleting a protected tag is refused over HTTP, SSH, the web and the API, and the ref stays
- [ ] A Release that would create a protected tag is refused; one on an existing tag is not
- [ ] A deploy key and a Workflow token behave as the spec says, with and without the Workflow checkbox
- [ ] An emptied list stays closed
- [ ] A bypass is audited only when a rule had refused
- [ ] An import and a mirror sync write protected tags
