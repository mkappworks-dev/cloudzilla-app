# Import totals

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent

Follows [import-packages](../2026-12-26-import-packages/spec.md); the rules for the job, address guard, limits, report and
retry in the earlier import specs apply unchanged. Docs: [repo-import](../../docs/repo-import.md).

| Branch               | PR title                                               |
| -------------------- | ------------------------------------------------------ |
| `feat/import-totals` | `feat(import): show how much of each kind has arrived` |

Based on `feat/import-packages` (#502): rebase on `main` once that is merged. The next migration number is 207; check it
again when the work starts.

## Problem Statement

The status page of an import counts what has arrived and never says out of how many. On a large project "Pull requests
301" can mean almost done or barely started.

## Solution

The import asks the source for its totals before it starts. A row whose total is known reads "301 of 903", and the one
in progress has a bar. Rows without a total keep the plain count.

## Where a total comes from

| Row                                     | GitHub                 | GitLab                                             |
| --------------------------------------- | ---------------------- | -------------------------------------------------- |
| Labels, Milestones                      | GraphQL `totalCount`   | `X-Total` of the list, ancestor groups included    |
| Issues, Pull requests                   | GraphQL `totalCount`   | `X-Total` of the list                              |
| Discussions                             | GraphQL `totalCount`   | not imported                                       |
| Releases                                | GraphQL `totalCount`   | `X-Total` of the list                              |
| Image tags                              | none                   | sum of `tags_count` from `registry/repositories`   |
| Comments, Reviews, Review conversations | none                   | none                                               |
| Discussion replies, Release files       | none                   | none                                               |
| Wiki pages, Package files               | none                   | none                                               |

GitHub's counts are one GraphQL request for every ticked kind. GitLab's are one request per ticked kind with
`per_page=1` and the same filters as the import's own list, reusing the answers that `check` already reads for issues
and merge requests. GitLab leaves `X-Total` out of lists over 10,000 records; such a row has no total.

GitHub's comment list names a last page, but it was exactly 30,000 for `cli/cli`, so it is likely capped and isn't used.

## Rules

- Totals are read in `check`, after the token and the rights are known to be good, and are read again on a retry.
- A total that can't be read never fails or pauses an import. The row then has none.
- Only ticked kinds are asked for.
- Totals are for display. No stage, limit or report reads them.
- A row shows "N of T" until its step is done, then only N: records that were left out, or that changed at the source
  during the import, would otherwise leave a finished row at "1,280 of 1,284" for good. "Missing" already names what
  failed.
- The bar of the active row counts everything settled: arrived, missing and left out.
- When more was settled than the total, the total is dropped from the row.

## API

`GET /api/v1/imports/:id` gains `counts`: one entry per kind with `kind`, `done`, and `total` where it is known. Only
the person who may read the import today sees it.

## Out of Scope

- A total for the whole import, a percentage or a time estimate: most of an import's time goes into comments and
  reviews, which have no total.
- Totals on the list of imports in Your repositories.

## Mock

`mockups/repo_import.html?id=1&state=running`, `paused` and `queued`.
