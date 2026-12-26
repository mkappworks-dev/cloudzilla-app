# 02: GitHub discussion client

Created: 2026-12-26
Category: enhancement
Status: done
Blocked by: —

## What to build

GraphQL list, comments and replies in `githubSource`, behind an optional interface like `issueCommentLister`; highest discussion number in `check`. Verify fields and token permission against GitHub docs.

## Acceptance criteria

- [x] A fake server pages all three levels
- [x] Discussions turned off yields none and no problem
