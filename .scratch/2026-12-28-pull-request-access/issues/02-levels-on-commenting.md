# 02: Levels on comments and reactions

Created: 2026-12-28
Category: enhancement
Status: done
Blocked by: 01

Spec: [../spec.md](../spec.md) (Levels, Where the check lives, With private branches; Q15)

## What to build

- The comment check in `CommentService`, `PullLineCommentService`, `DiscussionService.CreateReply` and `ReactionService`.
- Authors pass on their own issue, pull request and discussion, a claimed import included.

## Files

- `internal/service/comment_service.go`, `pull_line_comment_service.go`, `discussion_service.go`, `reaction_service.go`
- `internal/handler/comment_handler.go`, `pull_line_comment_handler.go`, `discussion_handler.go`, `reaction_handler.go`

## Acceptance criteria

- [x] Every comment, reply, line comment and reaction route refuses at a strict level
- [x] An author comments and reacts on their own thread; a lock stops their comments as before
- [x] A hidden pull request answers "not found", never the refusal
