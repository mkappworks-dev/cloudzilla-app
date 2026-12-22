# 01: Stack model, joining and the stacks API

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent
Blocked by: —

Spec: [../spec.md](../spec.md) (Model, Joining, Permissions and scopes)

## What to build

- Migration 166 (re-check the number after merging main): `pull_stacks (id, repo_id, created_at)`; on `pull_requests`
  `stack_id` (nullable FK, `ON DELETE SET NULL`), `stack_position`, `stack_base_sha`, `needs_restack`,
  `restack_reason`; unique index on `(stack_id, stack_position)`.
- `model.PullRequest` fields and a `model.Stack` (id, ordered members).
- `StackStore` wired into `Stores`; `StackService` wired into `Services`, the only writer of the stack columns. It
  enforces the invariant: members open and same-repository (`!pr.CrossRepo`), each based on the previous member's head
  branch, at most one Child each. A Stack left with one member is dissolved.
- `PullService.Create` joins the new pull request to its base pull request's Stack (or makes one of the two) when that
  pull request is open, same-repository and has no Child; `stack_base_sha` = the Parent's head.
- `GET /api/repos/:owner/:repo/pulls/:number/stack` (members in order with number, title, state, draft, head, base,
  `needs_restack`, `restack_reason`) and `POST /api/repos/:owner/:repo/stacks` (ordered numbers; create or extend at
  the top; `422` naming the first member that breaks the invariant).
- Scopes: `stacks` added to `repoContentResources` in `internal/middleware/scope.go` and routed to `pullScopes`; `GET`
  with `repo:read`. `scope_test.go` cases.
- Docs: both endpoints in `docs/api-reference.md`; the scope rows in `docs/access-control.md`.

## Acceptance criteria

- [ ] Opening a pull request on another open one's head branch creates a two-member Stack; a third on top extends it
      (service tests)
- [ ] A second pull request on the same Parent, a pull request on a closed Parent and a fork pull request stay out
      (service tests)
- [ ] `POST …/stacks` creates, extends, and refuses a broken chain with `422` naming the member (handler tests)
- [ ] `GET …/stack` returns members in order; a non-member gets `404` (handler test)
- [ ] `pulls:write` and `repo:write` admit `POST …/stacks`; `repo:read` admits the `GET` (scope tests)
