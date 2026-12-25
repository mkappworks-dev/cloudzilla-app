# 03: Applying a file

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: 02

Spec: [../spec.md](../spec.md) (Preview, then apply; People and teams that don't exist here)

## What to build

- A store method that writes the whole plan in one transaction, reusing the stores' SQL through a shared `*sql.Tx`.
- Label update, which does not exist yet.
- Restrictions written from the plan and not from the length of the list. `replaceAllowances` derives
  `restrict_pushes` and `restrict_merges` from `len(list) > 0`, so an import that drops the last name would open the
  branch. The forms keep today's behaviour.
- After the commit: `afterEnvironmentChange` for held runs, and the `repo.settings.import` audit event.

## Files

- `internal/store/repo_settings_store.go`, `branch_protection_store.go`, `label_store.go`, `ci_environment_store.go`
- `internal/service/repo_settings_file_service.go`, `internal/model/audit_log.go`

## Acceptance criteria

- [ ] Export, import into an empty repository, export again gives the same file
- [ ] A failure in the last section leaves every section as it was
- [ ] A stale digest applies nothing
- [ ] With only unknown names in a list, a push and a merge are refused and a deployment waits
- [ ] A changed label keeps its issues; a changed environment keeps its secrets
- [ ] Removal happens only with the option on, and only in sections the file has
- [ ] The audit event has counts and removed names, and no file content
