# 18. Code: git notes and .gitattributes

| Field      | Value                                                  |
| ---------- | ------------------------------------------------------ |
| Status     | `ready-for-agent`                                      |
| Blocked by | —                                                      |
| Release    | v0.19.0                                                |
| Effort     | S                                                      |
| Branch     | `feat/git-metadata`                                    |
| Worktree   | `.worktrees/feat+git-metadata`                         |
| PR title   | `feat(code): show git notes and honour .gitattributes` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- Show `refs/notes/commits` on the commit page.
- Honour `.gitattributes`: `linguist-generated`, `linguist-vendored` and `linguist-language` for language stats and
  diffs, `-diff` for binary handling.

## Read first

- `docs/code-browser.md`
- `docs/git-transport.md`

## Acceptance criteria

- [ ] A spec at `.scratch/<date>-git-metadata/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] Status set to `done` in this file
