# Resolve any conversation

Created: 2026-12-23
Category: enhancement
Status: ready-for-agent
Blocked by: 09

Spec: [../spec.md](../spec.md).

## What to build

General comments and review summaries can be resolved and reopened like conversations on code, alone or together with
a reply.

## Scope

- `comments` gains `resolved_by_id`, `resolved_by_name` and `resolved_at`, set on the first comment of a conversation
  only.
- The comment's author, the pull request's author and writers may resolve and reopen, in any pull request state. The
  rule and the `403` match review threads, and the endpoints sit beside `review_threads/{id}/resolve`.
- Reply and resolve does both at once, on conversations on code too.
- Account deletion moves `resolved_by_*` to the ghost user.
- `GLOSSARY.md`: add **Conversation** (a comment, a review summary or a Review thread, with its replies).

## Acceptance criteria

- [ ] Only Review threads count towards the merge box and `require_resolved_threads`; an unresolved general comment
      never blocks a merge
- [ ] Resolving a reply answers `422`, and one on another pull request `404`
- [ ] Tests cover each of the three permitted roles and a refused one, on an open and a merged pull request
- [ ] `docs/pr-merge.md` and `docs/api-reference.md` describe the endpoints
