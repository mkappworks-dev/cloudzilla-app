# 01: Workflow token: bot user, grants and the permission table

Created: 2026-12-24
Category: enhancement
Status: done
Blocked by: —

Spec: [../spec.md](../spec.md) (Workflow token, `permissions` table)

## What to build

- Migration `186_actions_bot_user.sql` (re-check the number): the `cloudzilla-actions` user on the pattern of
  `089_ghost_user.sql`, with `actions_bot_user_id()` and the same delete guard; `workflow_jobs.workflow_token_hash` and
  `workflow_jobs.permissions` jsonb. Reserve the name in `owner_name.go`. Extend `notGhost` in the stores to skip the
  bot wherever it skips the ghost.
- `internal/jobgrant`: the grant in the request context (Job, repository, whether this route admits a write).
  `RepoService.CanRead`, `CanWrite`, `CanManage`, `WouldManage` and `IsOwner` consult it.
- `CIRunnerService.VerifyWorkflowToken`: hash lookup among `running` Jobs. A fork Run's grant is capped at `read` and
  needs the pull request author's `CanRead`.
- `internal/middleware`: accept `czw_` in `Auth`, `OptionalAuth` and git Basic auth; the permission table beside
  `acceptedScopes`, closed by default; a rate-limit subject per Job. A bad token is refused, never anonymous.
- git and LFS over HTTP: fetch with `contents: read`, push with `contents: write`. `PushVet` refuses a bot push that
  changes `.cloudzilla/workflows/`.
- Reviews: only `comment` from the bot. No notifications or email to the bot.
- The token is minted in ticket 07; tests here insert the hash.

## Files

- `internal/db/migrations/`, `internal/jobgrant/` (new), `internal/store/user_store.go`, `workflow_run_store.go`
- `internal/service/repo_service_access.go`, `ci_runner_service.go`, `push_vet.go`, `notification_service.go`
- `internal/middleware/auth.go`, `scope.go`, `api_rate_limit.go`, `internal/handler/git_http.go`, `pull_review_handler.go`
- `docs/access-control.md`

## Acceptance criteria

- [x] Every registered `/api` route is in the table or refused (test over the router)
- [x] Each permission at `none`, `read` and `write` through the real router; branch-moving pull request routes need both names
- [x] Another private repository is `404`; a finished Job's token is `401`; `CanManage` routes are refused
- [x] A protected branch refuses the bot; a push that changes a Workflow file is refused; a plain push works
- [x] A fork Job's token never writes, and stops reading a private base its author can no longer read
- [x] The bot is missing from user counts, search and name lookups, cannot sign in and cannot be deleted
- [x] `docs/access-control.md` updated
