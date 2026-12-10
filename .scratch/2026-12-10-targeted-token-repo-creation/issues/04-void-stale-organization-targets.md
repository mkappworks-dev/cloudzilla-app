# 04: A stale organization target covers nothing

Created: 2026-12-10
Category: bug
Status: done

Spec: [spec.md](../spec.md)

**What to build:** an organization target whose organization is gone no longer matches a user who has taken the name.

**Blocked by:** None (can start immediately).

- [x] The user's repositories are refused over the API and Git
- [x] A token whose only target is stale stays limited
- [x] Router test covers both

Not covered: repository targets, and a new organization that takes a deleted one's name, still match by name.
