# 07: A followed notification

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent
Blocked by: 04

Spec: [../spec.md](../spec.md)

## What to build

- Notification type `followed`: a migration widening the type check (as `163_auto_merge_disabled_notification.sql`
  did), `NotifyFollowed` in the notification service, called by `FollowService.Follow` only when a row is inserted. It
  names the follower and links to their profile. It skips the actor (self-follow is rejected anyway) and has no thread,
  so it cannot be unsubscribed from. Check how the inbox renders a type with no repository.
- `docs/notifications.md`: the new row in the type table and a line on when it fires.

## Acceptance criteria

- [ ] Following creates one notification for the followed user; repeating the request creates none; unfollow then
  follow creates another (service test)
- [ ] The inbox lists it with the follower's name and a working link, with the bell count updated
- [ ] Mark-read and the existing filters work on it (a type with no repository does not break them)

