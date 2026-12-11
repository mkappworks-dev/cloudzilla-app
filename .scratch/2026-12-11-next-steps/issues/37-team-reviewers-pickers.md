# 37: Team reviewers, and team-only members in pickers

Created: 2026-12-11
Category: enhancement
Status: needs-triage

Spec: [spec.md](../spec.md) (Stream 5: scale and forge depth)

Type: gap · Effort: M · Evidence: verified in docs and schema

## Evidence

- `docs/organizations.md:176-177`: "Assignee, reviewer and mention pickers still list direct collaborators only"
- `148_pull_review_requested.sql` is per-user; CODEOWNERS `@org/team` lines can't become a request

## User impact

Orgs that grant access through teams, the recommended path, can't assign or request review from those members.

## What to build

- [ ] Pickers include members who have access through a team
- [ ] A team can be requested as reviewer, and CODEOWNERS team lines request it
