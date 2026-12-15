# 05: Read-only compare page across forks

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent
Blocked by: —

Spec: [../spec.md](../spec.md) (Cross-fork compare). Mock: [compare.html](../../../mockups/compare.html)
(`#viewer=writer|reader`, `#state=ok|empty|nonetwork|unavailable`).

## What to build

- `GET /{owner}/{repo}/compare/*`, `PageCompare` in `compare_page_handler.go`, router entry; check no page route or
  repo-name rule already claims `compare`. Parse `{base}...{head}` where `head` is `owner/name:branch` or a bare
  branch; a bare `/compare` opens on the default branch with no head chosen.
- Access: `CanRead` on the base, and on the head repository; an unreadable head, a missing head and a missing branch
  all give the same "That head repository or branch isn't available to you." state and status (no leak). A head
  outside the fork network is `422` with its own sentence.
- `PullService.CompareHeadRepos(ctx, base, viewerID)`: every network repository the viewer can read plus the base,
  capped like `HeadRepoChoices`. The page's four pickers and Swap (the mirrored URL, shown when both are readable).
- The summary and changes reuse the preview of `pages.PullCompareFragment` / `CodeService.Compare`, so nothing is
  copied into the base and the limits match. The empty comparison, missing branch and listing-failure sentences are
  New pull request's.
- Create pull request link when `CanWrite` on the head, else the one-line reason. Link target
  `/pulls/new?base=…&head_repo=…&head=…`.
- Update `mockups/compare.html` and `mockups/COVERAGE.md` if the markup changes; `docs/pr-merge.md` "Comparing
  before a pull request exists" and `docs/code-browser.md` if the parsing lives in `CodeService`.

## Acceptance criteria

- [x] A reader of a public fork sees the comparison with no write access (handler test)
- [x] A private fork, a deleted fork and a missing branch return the identical response
- [x] A repository outside the network is 422; the base's object store is unchanged after a comparison
- [x] A branch name containing `/` works on both sides; `owner/name` with an unusual owner still splits at the first `:`
- [x] Create pull request shows for a head writer only, with the reason line otherwise
- [ ] Real page checked at 1440, light and dark (reader and writer), on a throwaway server (done with ticket 06)
