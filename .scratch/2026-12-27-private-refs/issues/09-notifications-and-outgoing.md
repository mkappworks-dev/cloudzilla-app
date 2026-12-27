# 09: Notifications, feed, webhooks, mirrors, forks

Created: 2026-12-27
Category: enhancement
Status: ready-for-agent
Blocked by: 05

Spec: [../spec.md](../spec.md) (Webhooks, mirrors, forks and feed; Every read path)

## What to build

- Pull requests and Runs in `canSeeSubject` and `inboxVisible`, for the inbox, email and digest; the invite
  notification.
- No feed events, webhooks or mirror pushes for private branches; `create` events and a mirror sync on make visible.
- Forks and template copies built from visible refs.

## Files

- `internal/service/notification_service.go`, `push_service.go`, `webhook_service.go`, `event_service.go`,
  `push_mirror_service.go`, `repo_service_fork.go`, `repo_service_create.go`
- `internal/store/notification_store.go`, `event_store.go`

## Acceptance criteria

- [ ] An @mention, a watch and a review request reach nobody who can't see the subject; losing the invite hides the old
  rows
- [ ] A mirror that overwrites neither pushes nor deletes a private branch
- [ ] A fork's object store holds no hidden object, checked by listing it
- [ ] A fork of a repository without private branches is made as before
- [ ] A push over HTTP and SSH to a private branch, its creation and its deletion send no webhook, record no event and
  reach no mirror: whether a deleted branch was private is decided before its row is marked deleted. A branch already on
  a mirror that becomes private is removed there or the page says that it stays
