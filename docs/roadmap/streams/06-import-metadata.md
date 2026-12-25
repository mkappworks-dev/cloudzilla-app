# 06. Migration: import issues, PRs, wikis and releases

| Field      | Value                                                                                  |
| ---------- | -------------------------------------------------------------------------------------- |
| Status     | `done`                                                                                 |
| Blocked by | —                                                                                      |
| Release    | v0.12.0                                                                                |
| Effort     | L                                                                                      |
| Branch     | `feat/import-metadata`                                                                 |
| Worktree   | `.worktrees/feat+import-metadata`                                                      |
| PR title   | `feat(import): bring issues, pull requests, wikis and releases from GitHub and GitLab` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- Import issues, comments, labels, milestones, pull requests (as closed or open records with their diffs), wikis and
  releases with assets.
- Map outside users to local accounts by email or leave a ghost author with the original name.
- Run as a background job with progress, like the existing clone jobs.

## Read first

- `docs/repo-import.md`
- `docs/wiki.md`
- `docs/storage.md`
- `docs/notifications.md`

## Watch for

- Needs the source's API token: store it only for the job and never log it.
- Imported records must not send notifications, fire webhooks or start CI.
- Keep the SSRF guard on every outside request, attachments included.

## Acceptance criteria

- [x] A spec at `.scratch/<date>-import-metadata/spec.md` with its tickets, its open questions answered
- [x] Every ticket of that spec `done`, in one PR from the branch above
- [x] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [x] Status set to `done` in this file
