# 14. Code navigation: go to definition and find references

| Field      | Value                                                                                         |
| ---------- | --------------------------------------------------------------------------------------------- |
| Status     | `ready-for-agent`                                                                             |
| Blocked by | [13](./13-private-refs.md)                                                                    |
| Release    | v0.14.0                                                                                       |
| Effort     | L                                                                                             |
| Branch     | `feat/code-navigation`                                                                        |
| Worktree   | `.worktrees/feat+code-navigation`                                                             |
| PR title   | `feat(code): go to definition and find references in the code browser and pull request diffs` |

Part of the [roadmap](../README.md). Read its "How to use" and "Parallel work" sections first.

## Scope

- Click an identifier in the code browser or a pull request's Files tab to jump to its definition, in the same file or
  another one.
- Find references, listing every use with its file and line.
- Start with the languages the instance sees most; say which ones work.

## Read first

- `docs/code-browser.md`
- `docs/architecture.md`
- `docs/pr-merge.md` (diff views)

## Watch for

- Builds are `CGO_ENABLED=0`, so a tree-sitter binding that needs cgo is out; consider a pure-Go or WASM parser, a
  search-index heuristic, or SCIP indexes uploaded from CI (precise, needs 02's artifacts).
- Index per commit lazily; a large repository must not index on every push.
- Respect 13's ref-level read rules from the first version.

## Acceptance criteria

- [ ] A spec at `.scratch/<date>-code-navigation/spec.md` with its tickets, its open questions answered
- [ ] Every ticket of that spec `done`, in one PR from the branch above
- [ ] Docs, mocks and the affected `Not supported` / `Not implemented` sections updated in the same PR
- [ ] Status set to `done` in this file
