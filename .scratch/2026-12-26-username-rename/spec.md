# Username rename

Created: 2026-12-26
Category: enhancement
Status: done

Stream [09](../../docs/roadmap/streams/09-username-rename.md). Extends [repo-rename](../../docs/repo-rename.md) and
[organizations](../../docs/organizations.md#rename) (Rename); their rules apply unless this spec says otherwise.

| Branch                 | Worktree                          | PR title                                        |
| ---------------------- | --------------------------------- | ----------------------------------------------- |
| `feat/username-rename` | `.worktrees/feat+username-rename` | `feat(users): rename a username with redirects` |

Written against `main` at `928dd009`. The migration is 208, if still free.

## Problem Statement

A username is fixed for life, because repository paths, directories and image names contain it. A person who changes
name, or an admin who has to fix a bad one, can only make a new account and lose everything on the old one.

## Solution

The account's owner or a superadmin renames it. Everything follows. The old name redirects, and for 90 days nobody else
can take it.

In the examples, `alice` becomes `bob`.

## User Stories

1. As a user, I want to change my username and keep my repositories, packages and history.
2. As a user, I want my old links, git remotes, API paths and image pulls to keep working.
3. As a user, I want nobody to take my old name right after a rename and receive what was meant for me.
4. As a user, I want to take my old name back, or give it up early.
5. As a user who changes name for privacy, I want to stop the old name leading to the new one.
6. As a superadmin, I want to rename an account and to free a held name.
7. As a repository owner, I want required code owner reviews to survive a code owner's rename.
8. As an operator, I want a crash during a rename to repair itself.

## Decisions agreed with the user (2026-12-26)

1. **Who.** The owner and superadmins, each confirming with the password and 2FA step-up. LDAP, SAML and Google accounts
   can rename. The account gets a security mail, and the rename is audited.
2. **Hold.** 90 days, `accounts.username_hold`. After it the redirect lasts until someone takes the name.
3. **Early end.** The owner can rename back at any time. The owner or a superadmin can release the name after confirming:
   the redirect ends and anyone can take it.
4. **Limit.** At most 3 held names per account. Renames by a superadmin, and by SCIM later, skip the limit.
5. **Privacy.** Redirecting is the default. "Stop redirecting" makes the old name answer 404 while it stays held.
6. **Account deletion.** Held names outlive the account until their date, without redirecting. The current name is freed
   at once, as today.
7. **Images.** Pulls and pushes under the old name reach the renamed account until the name is taken or stops
   redirecting. The dialog warns when the account has images.
8. **Copied names.** Rewritten in the rename. The audit log keeps the name of the time. Typed text isn't edited.
9. **CODEOWNERS and mentions.** `@alice` means Bob while the old name redirects. Forms that grant access take only the
   current name.
10. **Crash.** A journal row is written before the directory moves, and startup repairs what is left. Covers org renames.

Also agreed: sessions stay valid and use the current name; a token target `alice/app` stops matching; noreply commit
addresses credit by id; a rename is refused during a mirror sync or a running import; a case-only rename holds nothing
(the old spelling still redirects); a held name reads as taken.

## Implementation Decisions

### Names

- `user_aliases(id, user_id, name, held_until, redirects, created_at)`, unique on `lower(name)`. `user_id` is
  `ON DELETE SET NULL`: a row without a user is a hold with no redirect.
- A name is taken while a user, an org or an unexpired hold has it. `ownerNameTakenCond` answers that for every insert,
  and the triggers of 129 enforce it for every insert and rename, whichever code path runs. Only the holding user passes.
- Taking a free name deletes an expired alias, as for orgs. A chain of renames stays flat.
- `accounts.username_hold = 0` turns the hold off; the redirect still works until the name is taken.

### The rename

`UserService.Rename(ctx, userID, newName, RenameOptions{SkipHoldLimit bool})` knows nothing of sessions or passwords.
Callers confirm, audit and answer. This is what stream 11 calls, with `SkipHoldLimit: true`.

- Refused: an invalid name or the current one (422); a taken name, a leftover directory, a mirror syncing, a running
  import into the account or the hold limit (409); a built-in account (404).
- One transaction: the `users` row, the alias, `repositories.owner_name` (soft-deleted too), and the names stored as
  text: the `ghostReassignments` name columns, `events`, `notifications` with `subject_url`, `gists.owner_name`,
  `imports.owner_name`. Not `audit_log`, `events.payload` or typed text.
- A repository created or transferred into the account at the same moment must not keep the old name: the write checks
  the owner's current name under a row lock.
- Pending transfer offers behave as after an org rename: the recipient reviews again.

### Directory moves

`owner_moves(from_name, to_name)` gets a committed row before the directory moves; the transaction that renames the
account deletes it. A row that is still there therefore means the rename didn't commit, and the repair is always to move
the directory back. A database advisory lock is held for the whole move, so a second instance starting up waits instead
of undoing a live rename. If the commit's outcome is unknown, the row decides; if it can't be read, startup does.

### Old name

| Request                                             | Answer while it redirects                         |
| --------------------------------------------------- | ------------------------------------------------- |
| `/alice`, with its query                            | `301` to `/bob`                                   |
| `/api/v1/users/alice` and below                     | `301`; `308` for a write                          |
| `/alice/app/…`, `/api/v1/repos/alice/app/…`, git    | As for a repository alias; unreadable stays 404   |
| `/v2/alice/…`                                       | Served from Bob's packages, no redirect           |
| Sign-in, access forms, `cz-admin`, `/admin/users/…` | Current name only                                 |

Stop redirecting and release also end the repository aliases under the old name that lead to repositories the account
still owns. Aliases to repositories that moved to someone else say nothing about Bob and stay until the name is taken.

### Requests

| Route                                                          | Who        |
| -------------------------------------------------------------- | ---------- |
| `POST /api/v1/user/rename` (`username`)                        | Session    |
| `POST /api/v1/user/held-names/{name}/stop-redirect`            | Session    |
| `POST /api/v1/user/held-names/{name}/release`                  | Session    |
| `POST /api/v1/admin/users/{username}/rename` (`new_username`)  | Superadmin |
| `POST /api/v1/admin/held-names/{name}/release`                 | Superadmin |

All take the step-up, except stopping a redirect, which gives nobody anything. Audit: `user.rename`,
`user.name_redirect_stop`, `user.name_release`, `admin.user.rename`, `admin.user.name_release`. A superadmin can release
the name of a deleted account from `/admin/users`, since no account page is left for it.

### Pages

Account settings gets the shared rename form in place of "Usernames can't be changed", and a list of former names with
the hold's end, Stop redirecting and Release. The admin account page gets the same two. The dialog says what breaks:
targeted tokens, and images under the old name.

## Testing Decisions

Service rules run against a real database with a temporary repos root. Redirects are tested through the router, git over
HTTP and SSH in their own packages. The crash is tested by leaving a journal row and a moved directory. Every path that
creates an account is tried against a held name.

## Out of Scope

- Holding the current name of a deleted account
- Holding an old org name
- SCIM (stream 11)
- Rewriting typed text, emails already sent and git history
- A `cz` command for the rename
