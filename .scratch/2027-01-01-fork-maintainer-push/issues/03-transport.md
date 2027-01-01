# Git push and fetch over HTTP and SSH

Created: 2027-01-01
Category: enhancement
Status: ready-for-agent
Blocked by: 02

Part of [the spec](../spec.md).

`gitCanPush`, the SSH handler, `PushVet.Check` and a `RefView` of one branch.

## Acceptance criteria

- [ ] Only an update of the granted branch is accepted; anything else is refused per ref
- [ ] The grant is asked again for the exact ref after the pack arrived
- [ ] A maintainer who cannot read the fork sees one ref, and no other commit, in fetch and push
- [ ] LFS, packages, pages and the API of the fork stay closed
- [ ] Workflow and action files cannot change unless they match the base branch
- [ ] Push refused while another open pull request from the branch has auto-merge on
- [ ] Force pushes work and the audit entry names the old commit
