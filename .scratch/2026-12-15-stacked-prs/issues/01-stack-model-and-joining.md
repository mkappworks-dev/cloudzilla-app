# 01: Stack model, joining and the stacks API

Created: 2026-12-15
Category: enhancement
Status: done
Blocked by: —

Spec: [../spec.md](../spec.md) (Model, Joining, Permissions and scopes)

## What to build

- Migration 176 (re-check the number after merging main): `pull_stacks (id, repo_id, created_at)`; on `pull_requests`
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

- [x] Opening a pull request on another open one's head branch creates a two-member Stack; a third on top extends it
      (service tests)
- [x] A second pull request on the same Parent, a pull request on a closed Parent and a fork pull request stay out
      (service tests)
- [x] `POST …/stacks` creates, extends, and refuses a broken chain with `422` naming the member (handler tests)
- [x] `GET …/stack` returns members in order; a non-member gets `404` (handler test)
- [x] `pulls:write` and `repo:write` admit `POST …/stacks`; `repo:read` admits the `GET` (scope tests)

## Comments

Claude, 2026-12-22: dissolving a Stack left with one member moves to 04 and 05, where members first leave one; nothing
removes a member yet. The position index is a deferrable unique constraint, so those tickets can renumber in one
transaction. `POST …/stacks` also answers `409` when the Stack changed while the request ran.

Open question for 03 and 04: `stack_base_sha` is the Parent's head at joining, as specified. When the Child was
branched from an older Parent commit, that head is not in the Child's history, so the Child doesn't read as out of
date, and a merge that uses it as the merge base would undo the Parent's newer commits. Storing the merge base of the
two branches instead fixes both.
