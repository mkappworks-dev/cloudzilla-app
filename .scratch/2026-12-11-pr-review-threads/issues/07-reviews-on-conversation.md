# 07: Reviews on the Conversation tab

Created: 2026-12-11
Category: enhancement
Status: ready-for-agent
Blocked by: 05

Spec: [../spec.md](../spec.md) (Conversation tab)

## What to build

A review's timeline entry lists the threads holding comments with its `review_id`: path and line, the first comment's
opening words, the reply count, a Resolved or Outdated pill, each linking to `files#thread-<id>`. Replying stays on
Files. Only threads visible to the viewer are listed.

- Mock: the review entry in `pr.html`.

## Acceptance criteria

- [x] A review with threads lists them with links; a review without any shows no list (templ test)
- [x] Another user's pending comments never appear in the list (templ or handler test)
- [ ] Each link lands on its thread on the Files tab (behaviour from ticket 02; checked on the real page)
- [ ] Mock and real Conversation tab checked at 1440, light and dark (mock checked at 1440, 768, 390; real page not yet)
