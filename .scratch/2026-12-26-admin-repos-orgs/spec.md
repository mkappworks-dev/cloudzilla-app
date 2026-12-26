# Repository and organization admin pages, and an audit log API

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent

Roadmap stream [12](../../docs/roadmap/streams/12-admin-repos-orgs.md). Docs to read first:
[access-control](../../docs/access-control.md#admin-mode), [organizations](../../docs/organizations.md),
[api-reference](../../docs/api-reference.md), [ADR 1](../../docs/adr/0001-superadmin-admin-mode.md),
[ADR 16](../../docs/adr/0016-api-v1-only-gains-and-removals-are-announced-two-releases-ahead.md).

| Branch                  | Worktree                           | PR title                                                                   |
| ----------------------- | ---------------------------------- | -------------------------------------------------------------------------- |
| `feat/admin-repos-orgs` | `.worktrees/feat+admin-repos-orgs` | `feat(admin): repository and organization admin pages and an audit log API` |

**(Q1)** to **(Q8)** refer to the decisions at the end.

## Problem Statement

- A superadmin has no list of the instance's repositories or organizations. To act on one they must already know its
  name.
- A soft-deleted repository can be restored for 30 days, but no page lists deleted repositories or offers it.
  `RepoStore.ListDeleted` has no caller.
- A superadmin's transfer to another user can't be accepted. `incomingTransfer` drops an offer whose requester doesn't
  own the repository, and admin mode isn't in the recipient's request. The admin sees success, the recipient sees
  nothing (checked with a throwaway test). A transfer into an organization the admin doesn't own is refused.
- Deleting, archiving, unarchiving and restoring a repository, and transferring an organization, write no audit entry of
  their own. `repo.delete` is a filter choice that nothing records. Through admin mode there is only the generic
  `admin.mode.action`.
- The audit log can be read only in a browser, so it can't be collected by a log system.

## Solution

`/admin/repositories` and `/admin/organizations`, with search, filters, sorting and row actions, and
`GET /api/v1/admin/audit-log`.

## Implementation Decisions

### Access (Q1)

| What                                             | Superadmin | Admin mode                 | Confirmation                   | Audit                                          |
| ------------------------------------------------ | ---------- | -------------------------- | ------------------------------ | ---------------------------------------------- |
| See `/admin/repositories`                        | Yes        | No                         | No                             | Nothing, as for the other admin pages          |
| See `/admin/organizations`                       | Yes        | No                         | No                             | Nothing                                        |
| Open a private repository from its row           | Yes        | Yes, as today              | No                             | Nothing, as today                              |
| Transfer a repository                            | Yes        | Yes                        | Password and 2FA               | `repo.transfer` or `.request`, and admin mode  |
| Archive a repository                             | Yes        | Yes                        | Type the name                  | `repo.archive`, and admin mode                 |
| Unarchive a repository                           | Yes        | Yes                        | No                             | `repo.unarchive`, and admin mode               |
| Delete a repository                              | Yes        | Yes                        | Type the name, password, 2FA   | `repo.delete`, and admin mode                  |
| Restore a repository                             | Yes        | No, as today               | No                             | `repo.restore`                                 |
| Add an organization owner                        | Yes        | No, as today               | Password and 2FA               | `admin.org.owner_add`                          |
| Delete an organization                           | Yes        | Yes                        | Type the name, password, 2FA   | `org.delete`, and admin mode                   |
| `GET /api/v1/admin/audit-log`                    | Yes        | No; a token never has it   | No                             | Nothing                                        |

"Admin mode" in the audit column means `admin.mode.action` as well, which the middleware writes when the override was
used. A superadmin who owns the repository needs no admin mode for it.

- A private repository's row shows owner, name, visibility, state, size and dates. It never shows the description,
  topics, language or anything from its contents. `/admin/mirrors` already names private repositories this way.
- Outside admin mode, actions that need it are replaced by one link that enters it and returns to the same filtered list.

### `/admin/repositories`

- 50 a page. Columns: repository, visibility, state, size, updated.
- `q` matches any part of `owner/name`, ignoring case. `state` is `active`, `archived` or `deleted`; with none, active
  and archived are listed. `visibility` is `public` or `private`. `sort` is `updated` (default), `created`, `name` or
  `size`. An unknown value matches everything, as on `/admin/users`.
- A deleted row shows who deleted it, when, and the day it is purged. Its action is Restore.
- **Restore names the row by ID.** Several deleted repositories can share a name, and the existing route takes the
  newest. The existing route gains an optional `repo_id`, refused with 404 unless it is a deleted repository of that
  owner and name. All other actions post to the existing routes.
- Actions gain an optional return to the list, limited to `/admin/` paths. Without it they redirect as they do now.
- Nothing is selected in bulk.

### Transfer (Q2)

- To a user: still an offer the recipient accepts, through `TransferRepo`. A migration adds
  `repo_transfers.by_admin`, set when the requester passed only through admin mode. Such an offer stays valid while its
  requester is an active superadmin and the repository still has the owner it had when offered; other offers keep
  today's rule.
- To an organization: moves at once, as for an organization owner. `transferTarget` accepts admin mode.
- An offer to a suspended account is refused.

### `/admin/organizations` (Q3)

- 50 a page. Columns: organization, owners, members, repositories, size, created. `q` matches the name or display name.
  A filter finds organizations with no active owner.
- Actions: Add owner (`AdminAddOwner`) and Delete (`OrgService.Delete`). Delete is disabled with the reason while live
  repositories remain. The dialog says how many deleted repositories go for good, since they can't be restored after.
- No archive or restore: organizations have neither. No Transfer: `TransferOrg` run by a superadmin who isn't a member
  only adds an owner and leaves the old ones, which is what Add owner says.

### Size (Q8)

- `repositories.size_bytes` is the git and wiki directories, measured in the background after each push, wiki edit,
  import and restore, and backfilled at startup. The page never touches the disk. `NULL` shows as "Not measured".
- LFS is a second figure, summed from `lfs_objects` for the rows on the page only. It isn't a sort key.
- An organization's size is the sum over its live repositories.
- Measured on Postgres 18 with 100,000 repositories, 1,000 organizations and 500,000 LFS links:

| Query                                       | Time   |
| ------------------------------------------- | ------ |
| One page by size                            | 17 ms  |
| Count with a substring search               | 29 ms  |
| Organizations with their totals, sorted     | 6 ms   |
| Repositories sorted by git and LFS together | 184 ms |

No index is needed.

### Audit entries (Q4)

- The existing handlers write `repo.archive`, `repo.unarchive`, `repo.delete`, `repo.restore` and `org.transfer`, for
  everyone. Metadata has `owner` for a repository and `to` for a transfer.
- Written after the action succeeds, as elsewhere. Old deletions stay unrecorded.

### `GET /api/v1/admin/audit-log`

**Who (Q5).** A superadmin's session, or a personal access token with the new scope `audit:read`. The scope admits this
route and `GET /api/v1/user`, nothing else, and no other scope admits it. OAuth apps and device logins can't have it.
Only a superadmin can create one, with an expiry within a year; a signing key is optional. Each request checks that the
owner is still a superadmin. Token claims still never carry `IsSuperadmin`; the route has its own check.

**Filters.** All optional and combined with AND. A value that doesn't parse, or an unknown parameter value, is `400`:
a collector must not mistake a typo for the whole log.

| Parameter         | Meaning                                                                      |
| ----------------- | ---------------------------------------------------------------------------- |
| `actor`           | A username, exact, ignoring case (Q7)                                        |
| `actor_id`        | The account's ID, exact                                                      |
| `action`          | One action, exact. An unknown one is an empty list, since old entries remain |
| `since`, `until`  | RFC 3339 times; `since` inclusive, `until` exclusive                         |
| `before`, `after` | An entry ID. `before` pages back; `after` returns oldest first, for polling   |
| `per_page`        | 30, at most 100                                                              |

**Renamed users (Q7).** `actor` matches entries by the account that has the name now, under any name it had, and entries
recorded under that name. If somebody else has since taken the name, both appear, and `actor.id` tells them apart.

**Paging** is by ID, not `page`. New entries would shift numbered pages, and page 19,000 of 2 million entries took 282 ms
against 0.4 ms by ID. `Link` carries `rel="next"`. There is no total. With `after`, entries younger than 5 seconds are
held back, because IDs can commit out of order and a poller would skip the late one.

**Response (Q6).** An array:

```json
[
  {
    "id": 4182,
    "created_at": "2026-12-26T14:03:11Z",
    "actor": { "id": 7, "name": "alice" },
    "action": "repo.delete",
    "target": { "type": "repo", "id": 93, "name": "website" },
    "ip_address": "203.0.113.9",
    "user_agent": "Mozilla/5.0 …",
    "metadata": { "owner": "acme" }
  }
]
```

`actor.name` and `target.name` are the names at the time. `actor.id` is `null` for a deleted account, a failed sign-in
and `cz-admin`. The answer has `Cache-Control: no-store`.

## Testing Decisions

- Router tests: every page and the API as anonymous, a user, a superadmin and a superadmin in admin mode; every other
  scope refused; a demoted or suspended superadmin's token refused.
- Each action through the page's request: the change, the audit entries, and the refusal outside admin mode.
- Admin offer: accepted; lapsed after the requester's demotion; lapsed after the owner changed.
- Two deleted repositories with one name: the chosen one is restored.
- A private repository's description is absent from the page.
- API: paging without gaps or repeats while entries arrive; each filter; a renamed actor.
- Pages and mocks in light and dark at 1440, 820 and 390.

## Shared with other streams

`router.go`, `scope.go`, `audit_log.go`, `audit_labels.go`, `admin_nav.templ`, `repo_transfer.go`, the repository and
organization handlers, `docs/api-reference.md`, `docs/access-control.md`, `mockups/index.html` and `COVERAGE.md`.
Migration 212 (`repo_transfers.by_admin`). Confirmations use `confirmationFrom(r)`.

## Out of Scope

- Admin JSON lists of repositories and organizations.
- Archiving or restoring organizations; purging a repository early.
- Bulk actions; package sizes; audit log retention and export files.
- Notifying the owner when an administrator acts on their repository.

## Decisions

The user took every recommendation on 2026-12-26.

1. **Private repositories** are listed without admin mode: owner, name, visibility, state, size and dates only.
2. **An admin's transfer** to a user is still an offer they accept, and now works. Into any organization it is immediate.
3. **Organizations** get Add owner and Delete. Archive and restore would be a separate feature.
4. **Audit gaps** are filled for everyone, not only on the admin pages.
5. **`audit:read`** is a scope for superadmins' personal access tokens, the first exception to "instance administration
   is for sessions only".
6. **The API returns everything the log holds**, IP addresses and emails included.
7. **`actor`** follows the account through a rename and also matches the name recorded at the time.
8. **Size** is git and wiki. LFS is shown beside it and is not a sort key.

## Tickets

| Ticket | What                                           | Blocked by |
| ------ | ---------------------------------------------- | ---------- |
| 01     | Audit entries for the actions that write none  | None       |
| 02     | Transfers made in admin mode                   | None       |
| 03     | `/admin/repositories` and its mock             | 01, 02     |
| 04     | `/admin/organizations` and its mock            | 01         |
| 05     | Audit log API and the `audit:read` scope       | None       |
| 06     | Docs and end-to-end checks                     | 01 to 05   |
