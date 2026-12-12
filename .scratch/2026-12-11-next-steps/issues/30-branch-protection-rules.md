# 30: Branch protection: resolved threads, signed commits, CODEOWNERS and push lists

Created: 2026-12-11
Category: enhancement
Status: done

Spec: [spec.md](../spec.md) (Stream 5: scale and forge depth)

Type: gap · Effort: M-L · Evidence: verified in code

## Evidence

- The whole rule set is `030_create_branch_protections.sql` plus `108` (`require_pull_request`); `internal/model/branch_protection.go:48-56`
- CODEOWNERS only suggests reviewers (`pull_service.go:638-666`); `CheckMerge` never consults it
- PR-review-threads spec, Out of scope: unresolved threads blocking merge; security spec, Out of scope: requiring signed commits; `checkPush` (`branch_protection_service.go:89-101`) has no allowlist or bypass

## User impact

Threads (#356) and signature checks exist, but teams can't enforce them, and multi-team orgs can't require code-owner review or restrict who pushes.

## What to build

- [x] Each rule its own flag and merge-box blocker: resolved threads, signed commits, code-owner approval
- [x] Push and merge allowlists (users and teams) with an admin bypass toggle
- [x] May split per rule at triage; depends on the stale-approvals ticket for review semantics

## Design (triage, 2026-12-12)

Ticket 03 (stale approvals, `ignore_stale_approvals`) is on main, so approvals here use the same `approvalCommit` rule.

- **Columns** on `branch_protections`: `require_resolved_threads`, `require_signed_commits`,
  `require_code_owner_review`, `allow_admin_bypass` (all `BOOLEAN NOT NULL DEFAULT FALSE`).
- **Allowlists**: one table `branch_protection_allowances(id, protection_id → CASCADE, kind 'push'|'merge', user_id
  NULL, team_id NULL)`, exactly one of user/team set, unique per (protection, kind, user|team). An empty list means
  "anyone with write access" (today's behaviour); a non-empty list restricts the action to listed users and members of
  listed teams.
- **Push** (`git push`, web commits, branch delete): refused when a push list exists and the pusher is not on it.
  `require_pull_request` still refuses direct pushes for everyone, as today. Signed commits: every new commit in the push
  range must have status `verified`; the error names the first unsigned SHA.
- **Merge**: refused when a merge list exists and the merger is not on it. Each rule adds its own merge-box blocker and
  its own sentinel error: unresolved review threads, a commit in the PR that is not `verified`, and a changed file whose
  CODEOWNERS owners (users or team members) have not approved (approvals counted with `approvalCommit`). A server-made
  merge or squash commit is instance-signed; with no instance key, only a fast-forward merge passes the signed rule, and
  the blocker says so.
- **Admin bypass**: when on, a repo admin (`CanManage`) skips every rule of that branch on push and merge, and the use is
  recorded through `adminmode`/the audit log like other overrides. Off by default: rules bind admins too.
- **UI**: the branch-protection form gains the four toggles and two people/team pickers; `mockups/` updated.
- **Out of scope**: bypass lists per rule, required deployments, linear history.
