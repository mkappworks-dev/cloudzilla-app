# 08: Secrets, permissions, caches and environments of a called Workflow

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: 07

Spec: [../spec.md](../spec.md) (Secrets in a called Workflow, Permissions, caches and environments of a called Workflow)

## What to build

- The secret mapping, stored on the Job and applied on the server at claim, and `inherit` within one owner.
- The calling Job's permissions as a ceiling, with a failed Run when a file asks for more.
- A cache namespace for a Workflow of another owner, on the server, and its source on the Caches card.
- `environment` refused in a Workflow of another owner. The gate reads the called Workflow's inputs.
- `uses` on a Job stops failing the parse.

## Files

- `internal/service/ci_runner_service.go`, `ci_secret_service.go`, `ci_cache_service.go`, `workflow_token_service.go`
- `internal/view/pages/ci_settings.templ`, `mockups/repo_settings_ci.html`

## Acceptance criteria

- [ ] The claim's `secrets` hold exactly the mapped names, at one level and at two
- [ ] `inherit` for another owner fails the Run; a fork Run gets no secrets either way
- [ ] An unmapped `secrets.GITHUB_TOKEN` is the Workflow token though the repository stores one of that name
- [ ] The server masks an unmapped repository secret in a called Job's log
- [ ] Asking for more permissions fails before any Job starts, and not on a fork Run
- [ ] A called Workflow of another owner neither restores nor overwrites the caller's key, whatever the runner sends
- [ ] It cannot name an environment, nor can a Workflow it calls; one of the same owner waits for the environment's
  approval
- [ ] A tag anywhere in the chain to a Job with an environment fails the Run
- [ ] Environment secrets reach a called Job without a mapping, and an unmapped repository secret of any name does not
