# 43. Security: security policy and advisories

| Field      | Value                                                                       |
| ---------- | --------------------------------------------------------------------------- |
| Status     | `ready-for-agent`                                                           |
| Blocked by | —                                                                           |
| Release    | v0.17.0                                                                     |
| Effort     | L                                                                           |
| Branch     | `feat/security-advisories`                                                  |
| Worktree   | `.worktrees/feat+security-advisories`                                       |
| PR title   | `feat(security): security policy, private reports and published advisories` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- Show a repository's `SECURITY.md` as its security policy.
- Let people report a vulnerability to the maintainers in private.
- Let maintainers draft an advisory, work on it in private and publish it.

## Read first

- `docs/secret-scanning.md` (the Security tab and who sees it)
- `docs/private-branches.md`
- `docs/contributions.md`
- `docs/dependency-advisories.md`
- `docs/deleting.md`
- `docs/notifications.md` and `docs/webhooks.md`

## Watch for

- To decide: who sees a report. Its reporter and the repository's administrators do; say whether writers and invited
  people do too.
- No list, count, search, feed, notification, email, webhook or API route may leak an unpublished report or advisory.
  For anyone else, its address answers like a missing one. Extend the route walk in
  `internal/router/private_leak_test.go` to cover it.
- The Security tab needs write access today. Readers must reach the policy and published advisories there without seeing
  secret alerts or their count.
- The fix can be prepared on a private branch. A reporter has to be on its Invite list to see it, and merging shows the
  commits to everyone who can read the target branch. Plan the order of merging, releasing and publishing.
- Reports are a new create path, so they call `ContributionService`: bans and limits apply. To decide: which level
  covers them, because a repository that limits who opens issues may still want reports from everyone.
- In the glossary, an Advisory is a record from the offline feed, shown for dependencies. Name the new record so that
  the two can't be confused. To decide: whether a published one also warns repositories on the instance that depend on
  the package. A feed sync replaces an ecosystem's rows, so it must not remove a maintainer's advisory.
- A new table that names an issue, pull request or discussion goes into `DeletionStore.Purge`.

## Acceptance criteria

- [ ] A spec at `.scratch/<date>-security-advisories/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] In the same PR, this page deleted and its row in the [roadmap](../README.md) marked `done (#PR)`
