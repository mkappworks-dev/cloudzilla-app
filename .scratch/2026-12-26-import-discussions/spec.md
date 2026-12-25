# Import GitHub Discussions

Created: 2026-12-26
Category: enhancement
Status: done

Follows [import-metadata](../2026-12-25-import-metadata/spec.md), which left discussions out. Its rules for the job,
token, guard, outside authors, images, side effects, limits, report and retry apply unchanged; this spec lists only
what differs. Docs: [repo-import](../../docs/repo-import.md). Importing packages is a later spec.

| Branch                    | Worktree                             | PR title                                    |
| ------------------------- | ------------------------------------ | ------------------------------------------- |
| `feat/import-discussions` | `.worktrees/feat+import-discussions` | `feat(import): bring discussions from GitHub` |

## Problem Statement

A project that moves from GitHub loses its Q&A and design threads, which issues and pull requests often link to.

## Solution

A fifth import option, Discussions, for GitHub and GitHub Enterprise. GitLab has no such thing, so the form hides the
option there and the API refuses it.

## Implementation Decisions

- **API.** Discussions exist only in GraphQL. The discussion list is paged by cursor; comments and replies are read per
  discussion, so that a query stays within GitHub's node limit. Verify field names and the fine-grained token permission
  against GitHub's docs before writing the client.
- **Numbers** are kept. GitHub numbers discussions in the same sequence as issues, so `number_floor` includes the highest
  discussion number, and `DiscussionStore.Create` numbers from above it.
- **Categories.** A source category with the name of a local one (ignoring case) maps to it. Any other answerable one maps
  to Q&A. Everything else maps to General. A category that did not map by name becomes a label with its name.
  Polls arrive as their text only; the poll is not imported and the report counts it.
- **State.** Answered keeps its answer. A closed, unanswered discussion is locked, which is what "Closed" means here.
  A locked one stays locked. Pins are dropped: discussions have none here.
- **Comments and replies** map to the one level of threading we have. A deleted comment with replies keeps its place as
  "This comment was deleted."; one without is skipped. Hidden (minimized) ones are left out and counted.
- **References.** Full URLs of the repository's discussions are rewritten like issue URLs. `#12` pointing at a
  discussion is left as text.
- **Outside authors.** `discussions` and `discussion_replies` get `imported_author_id`. Claims, undo, account deletion,
  the contribution counts and samples, and the imported tag cover both.
- **Turned off at the source** or none there: not a problem.
- **API additivity.** `include` of `POST /api/v1/imports` gains `discussions`; `imports` gains `with_discussions`.

## Accepted costs

- A closed discussion becomes a locked one, so nobody can reply until a maintainer unlocks it.
- The close reason (resolved, outdated, duplicate) and upvotes are lost.
- A repository already imported can't get its discussions afterwards.

## Testing Decisions

Fake servers only, as before. Cover: category mapping, shared numbering with a new discussion opened during the import,
a resume between a discussion's comment pages, the side-effect row counts, claim and undo, and light and dark mocks and
real pages.

## Out of Scope

Reactions, upvotes, polls, custom categories, pins, GitLab, packages.
