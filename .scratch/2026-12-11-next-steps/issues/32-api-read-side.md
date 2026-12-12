# 32: JSON API: branches, tags, commits, contents, compare; paged issue and PR lists

Created: 2026-12-11
Category: enhancement
Status: done

Spec: [spec.md](../spec.md) (Stream 5: scale and forge depth)

Type: gap · Effort: M · Evidence: verified in code

## Evidence

- Branches and tags have only `POST`/`DELETE` (`router.go:538-541`); no GET for branches, tags, commits, contents, compare or search
- `ListIssues` (`issue_handler.go:32-48`) takes no params and answers any error as 404; `docs/cli.md`: "at most 500 issues, with no paging"

## User impact

Scripts, bots, IDE plugins and `cz` can't read code or list branches, and trackers over 500 issues are silently truncated.

## What to build

- [x] GET endpoints over existing `CodeService` logic, honouring token scopes (branches, tags, commits, contents, compare; a JSON search endpoint is ~~not added~~: search is page-only with its own rate budget and ranking, so it is not trivial)
- [x] `state`, `page`, `per_page` on issue and PR lists; real error statuses
- [x] `docs/api-reference.md` updated; `cz` gains the matching commands where cheap
