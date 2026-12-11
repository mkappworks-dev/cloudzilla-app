# 14: Notify on review requests and assignments

Created: 2026-12-11
Category: enhancement
Status: ready-for-agent

Spec: [spec.md](../spec.md) (Stream 3: tell the right people)

Type: gap · Effort: S-M · Evidence: verified in code

## Evidence

- `internal/model/notification.go:8-21` has no review-requested or assigned type
- `PullReviewService.RequestReviewers` (`internal/service/pull_review_service.go:185`) neither notifies nor subscribes
- Inbox filters `review_requested`/`assigned` (`internal/store/notification_store.go:33-60`) only filter notifications created for other reasons; thread-subscriptions spec, Out of scope: "Notifying on assignment"

## User impact

Reviewers and assignees are never told; the inbox's Review requested filter looks broken until someone comments.

## What to build

- [ ] New notification types for review requested (users, and CODEOWNERS auto-requests) and assigned, with email per the user's settings
- [ ] The requested user and assignee are subscribed to the thread
- [ ] Skips self-requests per `docs/notifications.md`; tests per type
