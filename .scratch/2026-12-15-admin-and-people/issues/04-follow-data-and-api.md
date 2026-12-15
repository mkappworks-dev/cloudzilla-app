# 04: Follow: table, service and API

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent
Blocked by: —

Spec: [../spec.md](../spec.md)

## What to build

- Migration `166_user_follows.sql` (take the next number after merging main): `user_follows(follower_id, followee_id,
  created_at)`, primary key on the pair, `CHECK (follower_id <> followee_id)`, both columns `REFERENCES users ON DELETE
  CASCADE`, an index on `followee_id`. `model`, `store.FollowStore`, `service.FollowService`, wired into `Stores` and
  `Services`.
- `FollowService`: `Follow`/`Unfollow` (idempotent), `IsFollowing`, `Counts(userID)` (followers, following),
  `ListFollowers`/`ListFollowing` (paged, newest first). Following yourself, or a user that does not exist, is an error.
- Routes: `POST` and `DELETE /api/users/{username}/follow` (authMW). HTMX requests get the follow button fragment from
  ticket 05; until then return `204`.
- The data export (`export_service.go`) includes the user's follows beside `stars.json`.
- `GLOSSARY.md`: **Follow**, **Follower**, **Following**, no implementation detail.
- Docs: `docs/api-reference.md`, `docs/access-control.md` route table, the export doc if it lists files.

## Acceptance criteria

- [ ] Follow twice leaves one row; unfollow twice is not an error (service test)
- [ ] Self-follow is rejected by service and by the constraint (store test)
- [ ] Deleting either user removes the rows (integration test)
- [ ] Counts and lists are correct and ordered newest first
- [ ] The export contains the follows

