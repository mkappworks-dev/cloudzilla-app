# 03: Expand route for a commit, and limits

Created: 2027-01-01
Category: enhancement
Status: done
Blocked by: none

Spec: [../spec.md](../spec.md)

## What to build

- `GET /fragments/{owner}/{repo}/commit/{sha}/expand`, sharing its parser and response with the pull request route.
- `ContextLines` checks the file's size before reading it, and a large file takes a diff slot. 120 requests a minute per person.

## Acceptance criteria

- [x] First and last hunk, both layouts, a rename, a shifted `delta`, a wrong blob, a bad range, a short SHA, a branch name and a file over the limit are tested
- [x] The route is in `TestPrivateBranch_NoRouteLeaksIt`, and hidden and missing commits answer the same
