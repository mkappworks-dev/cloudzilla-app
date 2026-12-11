# 30: Branch protection: resolved threads, signed commits, CODEOWNERS and push lists

Created: 2026-12-11
Category: enhancement
Status: needs-triage

Spec: [spec.md](../spec.md) (Stream 5: scale and forge depth)

Type: gap · Effort: M-L · Evidence: verified in code

## Evidence

- The whole rule set is `030_create_branch_protections.sql` plus `108` (`require_pull_request`); `internal/model/branch_protection.go:48-56`
- CODEOWNERS only suggests reviewers (`pull_service.go:638-666`); `CheckMerge` never consults it
- PR-review-threads spec, Out of scope: unresolved threads blocking merge; security spec, Out of scope: requiring signed commits; `checkPush` (`branch_protection_service.go:89-101`) has no allowlist or bypass

## User impact

Threads (#356) and signature checks exist, but teams can't enforce them, and multi-team orgs can't require code-owner review or restrict who pushes.

## What to build

- [ ] Each rule its own flag and merge-box blocker: resolved threads, signed commits, code-owner approval
- [ ] Push and merge allowlists (users and teams) with an admin bypass toggle
- [ ] May split per rule at triage; depends on the stale-approvals ticket for review semantics
