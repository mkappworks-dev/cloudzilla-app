# 06: Review notifications and webhook

Created: 2026-12-11
Category: enhancement
Status: ready-for-agent
Blocked by: 05

Spec: [../spec.md](../spec.md) (Notifications and webhook)

## What to build

- New behaviour (line comments notify no one today): a published single comment or reply sends a `pr_comment`
  notification through `NotifyPRComment`, reaching the pull request's subscribers minus the actor, and auto-subscribes
  the commenter. `PullLineCommentService` gains the thread-subscription dependency `PullReviewService` has.
- Pending comments notify no one; their submission keeps the existing single `pr_review` notification.
- A `pull_request_review` webhook event, action `submitted`: the submitted state, body and author, the pull request,
  and the published comments (thread id, path, side, line, body). Off by default, with its own checkbox and `PATCH`
  value.
- `docs/notifications.md` and `docs/webhooks.md` updated.

## Acceptance criteria

- [x] A reply notifies the pull request's subscribers, not its own author (service test)
- [x] A reply auto-subscribes its author to the pull request (service test)
- [x] Adding a pending comment notifies no one; submitting sends one `pr_review` (service test)
- [x] A subscribed hook receives `pull_request_review` with the comments; an unsubscribed one doesn't (service test)
- [x] A Comment submitted over a standing Approve reports `commented` (service test)
- [ ] The hook settings form shows and saves the new event (handler test; real page at 1440, light and dark; handler and fragment tests pass, the settings mocks are checked at 1440/768/390 in light and dark, the real page is not)
