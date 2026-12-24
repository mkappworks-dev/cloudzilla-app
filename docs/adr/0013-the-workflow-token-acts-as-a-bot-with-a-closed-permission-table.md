# 13. The Workflow token acts as a bot, held to a closed permission table

Status: accepted, 2026-12-24

## Context

A Job's Steps need to call the Cloudzilla API: comment on a pull request, push a tag, upload a package. Until now the
only credential of a Job was the runner's own (`czj_`), which posts the Job's log and artifacts and which no Step sees.
Authors stored a personal access token as a secret instead. That token is a person's, outlives the Job and is readable
by every writer. Third-party actions, environments and code scanning come later and will build on whatever this token
may do.

## Decision

Each claimed Job gets a second token, the Workflow token (`czw_`), valid only while the Job is `running`.

- **Identity.** It acts as a built-in user, `cloudzilla-actions`, that holds no role anywhere. Access comes from a grant
  in the request context, for the Job's own repository only. It never manages or owns, so branch protection applies in
  full, whoever started the Run.
- **Permissions.** The Workflow's `permissions` name what it may do; with no key it reads `contents` and `packages`. The
  set is worked out when the Job is created, by starting from what the file asks for and applying ceilings that can only
  lower it. A fork pull request's Run has a ceiling of `read`.
- **Routes.** One table says which permission admits which API route. It is closed by default: a route nobody listed
  refuses the token, and a test fails until someone decides.
- **No self-extension.** The token cannot change files under `.cloudzilla/workflows/`, by push or by merge, cannot turn
  on auto-merge, and starts no Runs except by `workflow_dispatch` on a branch or tag.
- **Handing over.** A Step gets it only by naming it in an expression. It is in no environment by default.

## Considered options

- **Acting as the user who started the Run** needs no new account, but a writer's workflow code would hold an
  administrator's bypass whenever an administrator starts it, and the history would say that a person did it.
- **Giving Steps the runner's token** would let workflow code forge its own log and write caches that the server's scope
  rules refuse.
- **Reusing token scopes** (`repo:write`) was rejected because one scope covers code, releases and Runs together.

## Consequences

A later stream adds a permission as one row of the table and a restriction as one more ceiling. A reusable workflow gets
its caller's set as a ceiling, so a called file cannot raise its own access. The container registry does not take the
token yet; images still need a personal access token in a secret.
