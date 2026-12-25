# 37. 1.0: stabilise

| Field      | Value                              |
| ---------- | ---------------------------------- |
| Status     | `needs-triage`                     |
| Blocked by | —                                  |
| Release    | 1.0 (triggered)                    |
| Effort     | M–L                                |
| Branch     | `tech/v1-stabilise`                |
| Worktree   | `.worktrees/tech+v1-stabilise`     |
| PR title   | `tech(release): stabilise for 1.0` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- Upgrade tests from every 0.x release to the current one, with real data.
- A security pass over every read path, private branches included.
- A login step-up (CAPTCHA or challenge) in place of the per-account throttle reverted in next-steps ticket 06.
- A last UI polish wave, or close desktop 9.5 ticket 22.
- Decide whether the unversioned `/api` aliases go
  ([ADR 0016](../../adr/0016-api-v1-only-gains-and-removals-are-announced-two-releases-ahead.md)).
- Freeze `/api/v1`, config keys and the Workflow format under the API versioning ADR; drop the CLAUDE.md "Alpha" banner.
- The release commit carries `Release-As: 1.0.0`.

## Read first

- `docs/testing.md`
- `docs/deployment.md`
- `docs/access-control.md`
- `docs/adr/`

## Watch for

- Triggered, not scheduled: start it when an instance holds real data, the team grows, or a public launch is planned.
- Decide i18n's go/no-go first: translating gets dearer with every release.

## Acceptance criteria

- [ ] A spec at `.scratch/<date>-v1-stabilise/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] Status set to `done` in this file
