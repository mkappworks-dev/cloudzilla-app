# 06: Compare entry points

Created: 2026-12-15
Category: enhancement
Status: done
Blocked by: 05

Spec: [../spec.md](../spec.md) (Entry points). Mocks: [pull_new.html](../../../mockups/pull_new.html) (link under the
Compare box), the fork strip in the repo home mock.

## What to build

- New pull request (`pull_new.templ`): "Compare without opening a pull request, or against forks you can only read."
  linking the compare page with the current base, head repository and head branch.
- The fork home page's "This branch is N commits ahead of, M behind" strip (`PageRepo`): a **Compare** link to
  `compare/{parent default}...{fork}:{branch}` mirrored so the parent is the base. Shown only when the strip shows and the fork has commits of its own (`Ahead > 0`); with none there is nothing to compare.
- `mockups/pull_new.html`, the repo home mock and `mockups/COVERAGE.md` in the same commit.
- `docs/pr-merge.md` "Syncing a fork with its parent" notes the link.

## Acceptance criteria

- [x] The links carry the current selection and land on a page that shows that comparison (templ and handler tests)
- [x] The fork strip link is absent when the strip is, and when the fork has no commits of its own
- [x] Real pages checked at 1440, light and dark
