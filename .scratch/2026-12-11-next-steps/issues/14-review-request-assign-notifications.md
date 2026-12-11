# 14: Notify on review requests and assignments

Created: 2026-12-11
Category: enhancement
Status: done

Spec: [spec.md](../spec.md) (Stream 3: tell the right people)

Type: gap · Effort: S-M · Evidence: verified in code

## Evidence

- `internal/model/notification.go:8-21` has no review-requested or assigned type
- `PullReviewService.RequestReviewers` (`internal/service/pull_review_service.go:185`) neither notifies nor subscribes
- Inbox filters `review_requested`/`assigned` (`internal/store/notification_store.go:33-60`) only filter notifications created for other reasons; thread-subscriptions spec, Out of scope: "Notifying on assignment"

## User impact

Reviewers and assignees are never told; the inbox's Review requested filter looks broken until someone comments.

## What to build

- [x] New notification types for review requested (users, and CODEOWNERS auto-requests) and assigned, with email per the user's settings
- [x] The requested user and assignee are subscribed to the thread
- [x] Skips self-requests per `docs/notifications.md`; tests per type

## Comments

Claude (2026-12-11): Built as `review_requested` and `assigned`, sent from `PullReviewService.RequestReviewers` and
`AssigneeService.AddToIssue`/`AddToPull` only when a row is inserted. CODEOWNERS on the new-PR page are suggestions the
author ticks, so they arrive as review requests; the JSON API's CODEOWNERS step assigns owners (`pull_handler.go`), so
those arrive as `assigned`. Both ignore a thread mute, like a mention. A review request subscribes with the new
`review_request` reason (migration 152).
