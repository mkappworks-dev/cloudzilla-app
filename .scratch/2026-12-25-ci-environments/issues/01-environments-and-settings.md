# 01: Environments, their secrets and their settings

Created: 2026-12-25
Category: enhancement
Status: needs-info
Blocked by: None

Spec: [../spec.md](../spec.md) (Environments and their settings, Secrets; questions 2, 3, 6)

## What to build

- Migration (189 today, re-check after every merge of main): `ci_environments`, `ci_environment_reviewers`, and
  `environment_id` on `ci_secrets` with the owner check rewritten to exactly one of three.
- `CIEnvironmentService`: create, edit, delete, list; names unique without case; rules validated (0 to 43,200 minutes,
  6 reviewers, patterns that compile); audit events; `CanManage` in the service, not only the handler.
- Environment secrets through `CISecretService`, with the same sealing, names and limits.
- An **Environments** card in Settings, CI/CD and the editor for one environment, with the warning that an environment
  without rules protects nothing. Mock first.

## Files

- `internal/db/migrations/`, `internal/model/`, `internal/store/ci_environment_store.go`, `ci_secret_store.go`
- `internal/service/ci_environment_service.go`, `ci_secret_service.go`, `internal/model/audit_log.go`
- `internal/handler/ci_environments_handler.go`, `internal/router/router.go`
- `internal/view/pages/ci_settings.templ`, `internal/view/fragments/`, `mockups/repo_settings_ci.html`

## Acceptance criteria

- [ ] Create, edit and delete work for a repository admin and are `403` for a writer and a Workflow token
- [ ] `Production` and `production` are one environment
- [ ] Repository and organization secret lists never show an environment's secrets, and a value is never sent back
- [ ] A reviewer must be able to read the repository, and a team must belong to the owning organization
- [ ] Deleting the last reviewer's account leaves the rule on
- [ ] Mocks and pages checked in light and dark at 1440, 820 and 390
