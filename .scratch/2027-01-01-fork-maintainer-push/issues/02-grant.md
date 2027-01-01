# The switch and who holds the grant

Created: 2027-01-01
Category: enhancement
Status: ready-for-agent
Blocked by: —

Part of [the spec](../spec.md).

Migration `224`, the store and `HeadGrantService`, which answers for a user, a fork and a branch.

## Acceptance criteria

- [ ] `maintainer_edits_by` on `pull_requests`; NULL is off
- [ ] Every condition under "When the grant holds" has a test that fails without it
- [ ] A failed lookup refuses
- [ ] Closing, merging and a transfer of either repository turn it off in the same statement or transaction
- [ ] Turning on needs `CanManage` on the fork without admin mode; off needs the author or that
- [ ] Timeline events and audit entries
