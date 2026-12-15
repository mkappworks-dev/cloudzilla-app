# Admin and people: user invite and create, Follow, stars management

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent

Parent: the "Feature gaps" list in the [wave 10 re-score](../2026-11-06-uiux-desktop-9.5/audit.md) (item 7: user invite and
create in Admin; Follow; stars management). Design input: the standing mocks [admin_users.html](../../mockups/admin_users.html), [profile.html](../../mockups/profile.html) and [stars.html](../../mockups/stars.html), already drawn ahead of the app (see COVERAGE).
Docs to read first: [access-control](../../docs/access-control.md) (Invitation System, Managing accounts, Password
reset), [notifications](../../docs/notifications.md), [htmx-patterns](../../docs/htmx-patterns.md),
[api-reference](../../docs/api-reference.md). Vocabulary: the "Accounts" section of [GLOSSARY.md](../../GLOSSARY.md).

| Branch                   | Worktree                          | PR title                                                                    |
| ------------------------ | --------------------------------- | --------------------------------------------------------------------------- |
| `feat/admin-and-people`  | `.worktrees/feat+admin-and-people` | `feat(people): invite and create users, Follow, and stars search and unstar` |

One PR for every ticket below. Each ticket is one or more commits on the branch; tick its criteria and set
`Status: done` in the commit that finishes it.

## Problem Statement

A superadmin who wants to add someone has to know that invitations live as a card at the bottom of Settings, and has no
way to create an account directly. The Users page finds people only by the start of a username or email, so searching
for "novak" finds nothing when the address is `ines.novak@…`, and there is no way to list the accounts without two-factor
sign-in. A profile has no Follow button: the header carries a comment saying Cloudzilla has no follow system, so people
cannot keep track of whom they read. The Stars page lists everything a user has starred, newest first, and offers
nothing but a language filter: no way to find one repository among hundreds, to order them, or to remove a star without
opening the repository.

## Solution

**Admin > Users** gets two labelled buttons, **Invite user** and **New user**, each opening a dialog behind the existing
identity confirmation. Invite reuses the invitation service and shows the new `/invite/{token}` link. New user creates
the account without a password anyone knows and shows a single-use, 24-hour set-password link for the admin to pass on.
A link to the pending invitations stays on the page. The search box matches a username or email **containing** the text,
and a **Two-factor** filter (any, on, off) joins Role and Status.

**Follow** is new. A signed-in user can follow another user from their profile; the profile shows follower and following
counts, each linking to a list (`?tab=followers`, `?tab=following`) whose rows carry the same Follow button. Following
someone sends them a `followed` notification.

The **Stars page** gets a search box (name or description), a sort (recently starred, name, recently updated, most
stars), paging, and an **Unstar** button on every row that removes the row in place.

## Decisions

Settled with the maintainer on 2026-12-15 unless marked otherwise.

- **Create user hands over a set-password link, not a password.** The admin never knows the credential.
- **The new account gets an unusable random password hash, not an empty one.** An empty hash means "signs in with SSO"
  everywhere (`IssueLink` refuses it, the forgot-password mail says "no password"); a bcrypt hash of 32 random bytes that
  nobody sees keeps the account a local one, so the existing `PasswordResetService.IssueLink` and `/auth/password/reset/`
  page work unchanged.
- **The new account is `is_invited = TRUE`.** Otherwise `allow_login = false` would lock out an account an admin just
  made (assumed: same bypass as an accepted invitation).
- **Its email starts unverified**, with the verification mail sent when SMTP is on, exactly as for an accepted
  invitation; the admin can still mark it verified (assumed).
- **Invitations stay listed on `/admin/settings#invitations`.** The Users page links there with a pending count; the
  list is not duplicated (assumed).
- **Contains-search takes a sequential scan.** A leading wildcard cannot use the lower-case prefix indexes; the user
  table of a self-hosted instance is small enough that the cost is accepted (assumed).
- **Follow v1 is button, counts, lists and a `followed` notification**; no feed and no "people you follow" filter
  anywhere else.
- **Layout:** as drawn in the standing mocks (two header buttons; Follow in the action slot with counts
  under the bio; a toolbar above the language chips with a labelled Unstar button).

## User Stories

1. As a superadmin, I want an Invite user button on the Users page, so that I don't have to remember where invitations
   live.
2. As a superadmin, I want to see the invite link as soon as I create it, so that I can copy it straight away.
3. As a superadmin, I want to be told when an account already has the address I'm inviting, so that I don't send a link
   that can never be used.
4. As a superadmin, I want to see how many invitations are pending and jump to them, so that I can clear stale ones.
5. As a superadmin, I want to create an account from the Users page, so that I can onboard someone who will not use an
   invite link.
6. As a superadmin, I want the new account to have no password I know, so that I never hold anyone's credential.
7. As a superadmin, I want a single-use link to hand the new user, so that they choose their own password.
8. As a superadmin, I want creating an account to ask me to confirm it's me and to appear in the audit log, so that
   account creation is as accountable as the other admin actions.
9. As a new user created by an admin, I want to sign in even when sign-in is limited to invited accounts.
10. As a superadmin, I want to search usernames and emails by any part of them, so that "novak" finds
    `ines.novak@example.com`.
11. As a superadmin, I want to list only the accounts with two-factor on, or only those without it, so that I can chase
    the ones that should enable it.
12. As a superadmin, I want search, filters, sort and paging to keep each other's settings, so that changing one doesn't
    reset the rest.
13. As a signed-in user, I want a Follow button on another user's profile, so that I can mark people I care about.
14. As a signed-in user, I want the button to say Following and to unfollow on click, so that I can see and undo my
    choice.
15. As a signed-out visitor, I want Follow to take me to sign in, as Star does.
16. As a profile owner, I want to see my follower and following counts, so that I know who follows me.
17. As anyone, I want to open a list of a user's followers or of whom they follow, so that I can find more people.
18. As anyone looking at a list, I want to follow people from the list rows, so that I don't have to open each profile.
19. As a user, I want to be notified when someone follows me, so that I notice a new follower.
20. As a user, I don't want to follow myself or to be notified of my own actions.
21. As a user, I want to unstar a repository from my Stars page, so that I can tidy the list without opening each one.
22. As a user, I want the unstarred row to disappear and the page to stay where it is, so that I can unstar several in a
    row.
23. As a user with many stars, I want to search them by name or description, so that I can find one.
24. As a user with many stars, I want to sort them by when I starred them, name, last update or star count.
25. As a user, I want the language chips, search and sort to combine, and the list to page, so that a long list stays
    usable.

## Implementation Decisions

- **Users filter.** `model.AdminUserFilter` gains `TwoFactor` (`""`, `on`, `off`); `Query` becomes a contains match
  (`likePrefix` becomes a contains escape in `store/admin_user_store.go`, wildcards still escaped). The sort and page URL
  helpers carry the new field.
- **Invite.** `POST /api/admin/invitations` already exists (identity-confirmed, superadmin). It gains a response for the
  Users dialog that shows the created link, and refuses an address an account already has.
- **Create user.** New `POST /api/admin/users` with `UserService.CreateByAdmin` (random unusable hash, `is_invited`,
  verification mail when SMTP is on) and `PasswordResetService.IssueLink(…, PasswordResetByAdmin)`; audit action
  `admin.user.create`. The link is returned once, never stored in clear.
- **Follow.** Migration `166_user_follows.sql` (re-check the number after merging main): `user_follows(follower_id,
  followee_id, created_at)`, primary key on the pair, `CHECK (follower_id <> followee_id)`, both `ON DELETE CASCADE`.
  Stores → `FollowService` → handlers; `POST/DELETE /api/users/{username}/follow`. Included in the data export beside
  stars. A new notification type `followed` (migration widening the type check, as `163` did for
  `auto_merge_disabled`), sent only when a follow row is inserted, so following again after an unfollow sends a new one and a repeated request sends none.
- **Stars.** `StarService.ListByUser` takes a filter (query, language, sort, page) and returns a page and total; the
  inline language filter in `PageAccountStars` moves into it. Unstar reuses `DELETE /api/repos/{owner}/{repo}/star`
  with a response that removes the row.
- **Docs and mocks per ticket**, as each ticket says. The mocks already show the design; a ticket checks its real page against its mock and adjusts the mock only if the build forces a change.

## Testing Decisions

- Store and service behaviour with the integration DB (`make test-integration`): filter combinations, the follow
  constraints and cascade, the unusable hash being rejected at sign-in and accepted by the reset link, star paging.
- Handler tests through the router for status codes, HTMX response shapes and the superadmin gate.
- Visual: each ticket that changes a page checks the mock and the real page at 1440 in light and dark.

## Out of Scope

- A feed or activity from followed users; blocking or muting a follower; follower counts on organizations.
- Bulk invite, CSV import, or emailing an invitation (Cloudzilla never emails one).
- Editing a user's details from the Users list; showing private starred repositories on `/stars` (the page lists public
  ones only, today and after).
- Search and sort on the profile Stars tab (another user's stars); the Stars page only.
- Pagination of the followers and following lists beyond the profile tabs' existing page size.

## Further Notes

- Tickets land in order: 01 to 03 (admin), 04 to 07 (Follow), 08 and 09 (stars). 
- GLOSSARY.md has no Follow vocabulary yet; ticket 04 adds **Follow**, **Follower** and **Following**.
