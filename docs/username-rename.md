# Username rename

An account's identity is `users.id`; its username is also the first path segment of its profile and repositories. A
rename changes the username, moves the account's directory, holds the old name for a while and redirects it.
Organizations rename without a hold: see [organizations](./organizations.md#rename).

## Who may rename

| Where              | Route                                                                       | Who                                                                    |
| ------------------ | --------------------------------------------------------------------------- | ---------------------------------------------------------------------- |
| Settings, Username | `POST /api/v1/user/rename` (`username`)                                     | The account itself                                                     |
| `/admin/users/{u}` | `POST /api/v1/admin/users/{username}/rename` (`new_username`)               | A superadmin, not on their own account                                 |
| SCIM               | A new `userName` for a [provisioned account](./sso.md#provisioned-accounts) | The identity provider, while the account has the username SCIM gave it |
| `/admin/sso`       | `POST /api/v1/admin/scim/conflicts/{id}/rename` (`username`)                | A superadmin, for a rename that SCIM was refused                       |

The browser ones need the [step-up](./access-control.md#confirming-sensitive-actions) and a browser session: no access
token reaches them. LDAP, SAML and Google accounts can be renamed too, because sign-in matches the provider's id.
`UserService.Rename` does the work and neither confirms nor audits. The account is mailed a security notice, and
`user.rename` or `admin.user.rename` (`scim.user.rename`, `admin.scim.rename`) records `from` and `to`.

| Refused when                                                                                         | Status |
| ---------------------------------------------------------------------------------------------------- | ------ |
| The name breaks the [Usernames](./access-control.md#usernames) rule, or is the current one           | `422`  |
| A user or organization has the name, it is held for someone else, or a directory of that name exists | `409`  |
| A mirror of the account is syncing, or an import, creation or fork into it is running                | `409`  |
| The account already holds three former names (a superadmin's or SCIM's rename skips this)            | `409`  |

The last three checks run in the rename's transaction, under a lock on the `users` row, so nothing they look for starts
in between. A creation or fork writes the directory after its row, and marks the row with `repositories.filling_until`
until it is done. After a crash that mark runs out within an hour.

## The hold

`user_aliases(user_id, name, held_until, redirects)` (migration 210) has one row per former name.

- For `accounts.username_hold` (90 days) nobody else can register, be given or rename to the name. `ownerNameTakenCond`
  counts it as taken, and the owner-name triggers refuse it whatever the insert path. The account itself can take it
  back at any time.
- After the hold the name keeps redirecting until somebody takes it. Taking it deletes the user alias and the repository
  aliases under it, in the same statement.
- **Release** ends the hold and the redirects at once. The account does it from Settings, a superadmin from the
  account's admin page. It needs the step-up, since it lets a stranger take the name.
- **Stop redirecting** answers `404` under the old name and keeps the hold. It can't be undone.
- Deleting the account frees its current name at once, but its former names stay held, without redirecting. A superadmin
  releases those from `/admin/users`.
- A change of case only holds nothing and isn't listed, but the old spelling redirects, because names are looked up in
  their exact case.
- A hold length changed in the configuration applies to later renames. `0` holds nothing, and the old name still
  redirects until taken.

## What redirects

| Request under the old name                                          | Answer                                                                                           |
| ------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------ |
| `/{old}`, query kept                                                | `301` to the profile                                                                             |
| `/api/v1/users/{old}` and below                                     | `301`, `308` for a write (`middleware.UserAlias`)                                                |
| Repository pages, API and git over HTTP                             | As for a renamed repository, with its [visibility rule](./git-transport.md#renamed-repositories) |
| Git over SSH                                                        | Served, with the "repository moved" warning                                                      |
| `/v2/{old}/…`                                                       | Served from the account's packages, without a redirect                                           |
| Sign-in, access forms, allowlists, `cz-admin`, `/admin/users/{old}` | Current names only                                                                               |

`RepoAliasStore.Resolve` tries `repo_aliases`, then the owner's former name, so a repository renamed before or after its
owner is still found.

## What follows the account

- **Rewritten in the rename's transaction:** `repositories.owner_name` (deleted ones too) and every other copy of the
  name. `TestUserRename_CoversEveryNameColumn` fails when a new column holds one that the rename misses.
- **Kept as it was:** the audit log, `events.payload`, emails already sent, and text people typed.
- **Sessions** stay signed in: the username comes from the account on each request, not from the JWT.
- **CODEOWNERS and mentions** that name a former username mean the renamed account while it redirects. After that a
  CODEOWNERS entry names nobody and is ignored, like any other, so update the file.
- **Commits** with the old noreply address stay credited and verified: the address is matched by the id in it.
- **Access tokens** limited to `old/repo` stop matching ([targets](./access-control.md#token-scopes)). Create new ones.
- **Pending transfers** are refused until the recipient reviews them again.

A repository created, imported or transferred into the account during a rename fails with `ErrUserRenamed` instead of
storing the old name. The write takes a lock on the `users` row and checks the name. Transferring, renaming, deleting
and restoring a repository move its directory inside the transaction, after the rows are locked. So an owner rename
comes wholly before or after them.

## Directory moves

User and organization renames move `<repos_root>/<old>/` in one `os.Rename`. `moveOwner` in
`internal/store/owner_move.go` writes a row to `owner_moves` first, and the transaction that renames the owner deletes
it. A row found at startup therefore means the rename never committed, and `RepoService.RepairOwnerMoves` moves the
directory back before the server serves anything. It leaves the directory alone when somebody holds the new name. An
advisory lock keeps the repair of a starting instance off a rename that is still running.

Sometimes the repair can't move a directory back, for example because a repository of the same name exists on both
sides. Then it logs `put back owner directory` and keeps the row. Move the directory by hand and restart. While the row
is there, the new name reads as taken.

## Not supported

- Holding an organization's old name, or the current name of a deleted account.
- Rewriting names in typed text, git history or emails already sent.
- A `cz` command for the rename.
