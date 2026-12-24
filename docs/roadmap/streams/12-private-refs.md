# 12. Private branches, Stacks and pull requests

| Field      | Value                                                          |
| ---------- | -------------------------------------------------------------- |
| Status     | `needs-triage`                                                 |
| Blocked by | —                                                              |
| Release    | v0.16.0                                                        |
| Effort     | L                                                              |
| Branch     | `feat/private-refs`                                            |
| Worktree   | `.worktrees/feat+private-refs`                                 |
| PR title   | `feat(access): invite-only branches, stacks and pull requests` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- A branch (and its Stack and pull requests) visible only to the people invited to it, in a public or private
  repository.
- An invite list per private branch, managed by the branch's creator and repository admins.
- Merging into a visible branch makes the merged commits visible; the spec decides how that is shown and confirmed.

## Read first

- `docs/git-transport.md`
- `docs/access-control.md`
- `docs/stacked-prs.md`
- `docs/code-browser.md`
- `docs/notifications.md`
- `docs/webhooks.md`
- `docs/ci.md`
- `docs/repo-mirrors.md`

## Watch for

- Git serves objects, not refs: a reader who knows a commit's SHA can ask for it. Upload-pack must refuse wants not
  reachable from refs the reader may see.
- Every read path must respect it: code browser, compare, blame, archives, search index, commit statuses, CI Runs and
  logs, webhooks, notifications, the activity feed, push mirrors, forks and the API.
- Pull request numbers are shared with issues: a gap in the numbers must not reveal more than that a hidden item exists.
- 10 and 11 ship first and 13 after: put the read check in the service layer they call, and cover the MCP tools and AI
  reads in this stream.
- Prior art is thin (Gerrit's per-ref read rules; GitHub's temporary private forks for security advisories), so grill
  the model first.

## Acceptance criteria

- [ ] A spec at `.scratch/<date>-private-refs/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] Status set to `done` in this file
