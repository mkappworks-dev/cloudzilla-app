# 02: Invite lists and the read check

Created: 2026-12-27
Category: enhancement
Status: ready-for-agent
Blocked by: None

Spec: [../spec.md](../spec.md) (Terms; Who sees what; Data; The read check; Which commits can be opened)

## What to build

- The migration, models and store.
- `RefAccessService` with `View`, `PublicView`, `FullView`, and `RefView`.
- The commit walk and its cache, shared with `reachableCommit`.
- The glossary terms, and an ADR: private branches stay in the one Git repository behind a required `RefView`, and not
  in a second repository.

## Files

- `internal/db/migrations/`, `internal/model/`, `internal/store/invite_list_store.go`, `stores.go`
- `internal/service/ref_view.go`, `services.go`, `action_source_service.go`
- `GLOSSARY.md`, `docs/adr/`

## Acceptance criteria

- [ ] The zero `RefView` sees nothing, and a failed lookup is an error
- [ ] Table test: signed out, reader, uninvited writer, invited reader, creator, administrator, organization owner,
  superadmin with and without admin mode, deploy key, sleeping invite
- [ ] A commit on both a private and a visible branch is visible; a force-pushed private one is not, except to managers
- [ ] A repository without private branches runs no extra query per ref and no walk
- [ ] Benchmark on 100,000 commits recorded in the commit message
