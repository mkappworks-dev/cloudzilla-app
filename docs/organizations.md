# Organizations

Cloudzilla supports organization accounts. An org is a shared namespace that can own repositories and have multiple
members with roles.

## Roles

| Role     | Description                                                                                                                                           |
| -------- | ----------------------------------------------------------------------------------------------------------------------------------------------------- |
| `owner`  | Full admin: edit the profile and repository defaults, add/remove members and change their roles, create repos, transfer or delete the org             |
| `member` | Listed on the org profile; can leave the org. Sees private org repos only where they hold a collaborator role or team grant. No org management rights |

An org always keeps at least one owner. Removing or demoting the last owner is rejected, and so is deleting the account
of an org's only owner (see [Account deletion](#account-deletion)).

Each of these changes locks the org's row before counting owners (`OrgStore.changeMember`).
`UserStore.DeleteWithOwnedRepos` locks every org the user belongs to. So changes at the same moment cannot leave the org
without an owner. Examples are two owners who leave, demote each other or delete their accounts at once, and a member
who is promoted while deleting their account.

Any member may remove themselves ("leave"); removing someone else requires the owner role. On `/organizations` a member
leaves from the row's menu (with a confirmation), never from the spot where an owner's row has Settings.

## Repository ownership

An org repo belongs to the org. Its `repositories.org_id` names the org and its `owner_id` is `NULL`; a `CHECK`
constraint requires exactly one of the two. Access comes only from the org and from explicit repo roles:

- Org owners have owner-level access to every org repo.
- Members have no implicit access to private org repos; they need a collaborator role (`reader`/`writer`/`admin`) or a
  [team](#teams) grant on each.
- `created_by` records who created a repo, org or personal, and grants nothing. It is `NULL` for repos whose creator's
  account was deleted, and migration 085 backfilled it from `owner_id`.

So a member who created a repo keeps only what the org and their explicit role give them. Leaving the org or being
demoted takes away the rest, over git, the web UI and the API alike. Deploy keys, webhooks and forks they set up belong
to the repo, not to them, and stay until an owner removes them.

Some store queries filter many repos by what the viewer can read: account issue and PR lists and counts, the activity
feed, the attention inbox, the notification inbox and repo search. They use `readableBy` and `ownedBy` from
`internal/store/repo_store.go`, the SQL forms of `RepoService.CanRead` and `IsOwner`. `readableBy` also counts team
grants.

A live org repo's name is unique within the org (`idx_repos_org_name_live`). A soft-deleted one does not hold its name,
so `Restore` refuses when the name has been taken since. Any org owner may soft-delete, restore or transfer an org repo.
A transfer to a user other than themselves waits for that user to accept it. It lapses if the requester stops being an
owner first. Two owners can act on one repo at once, so a transfer or soft delete acts only on the row it read (same
`owner_name`, still live). Otherwise it fails with `ErrRepoChanged`.

## Account deletion

Deleting an account never deletes or detaches org repos, live or soft-deleted: the org keeps them and their directories.
Their `created_by` becomes `NULL`. A `deleted_by` naming the user passes to the ghost user, as everything the user wrote
in them does. The account's personal repos are deleted as described in
[access-control](./access-control.md#account-deletion). Deletion is refused with `ErrSoleOrgOwner` (settings error
`sole_org_owner`) while the user is the only owner of an organization. They add another owner or delete the org first,
or a superadmin [adds an owner](./access-control.md#adding-an-organization-owner). Being a plain member never blocks it.

## Pages

| Route                      | Auth       | Description                                                                                                                                                                                                                     |
| -------------------------- | ---------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `/organizations`           | Required   | The orgs you belong to, with your role and each org's member count; your own account is not listed                                                                                                                              |
| `/organizations/new`       | Required   | Create-org form (`name`, `description`, `accept_tos`); the terms checkbox is enforced server-side                                                                                                                               |
| `/{org}`                   | Optional   | Org profile: header, README, most-starred and recently updated repos, top languages, and for members the people                                                                                                                 |
| `/{org}?tab=repositories`  | Optional   | Every org repo the viewer can see, filtered by `q` and `status` (`public`, `private`)                                                                                                                                           |
| `/{org}?tab=people`        | Member     | Every org member with their role, searchable by `q` and `role` (see [People](#people)); the Overview lists the first 5                                                                                                          |
| `/orgs/{org}/settings`     | Owner only | General (profile), Organization name (rename), Repository defaults, Webhooks, CI/CD, Packages (storage used, link to the org packages tab), Audit log, Danger zone (transfer, delete)                                           |
| `/orgs/{org}/teams/{slug}` | Member     | One [team](#teams), opened inside the Teams tab, with a menu to switch teams. It shows the team's members, and an owner gets a side panel of Team details, Members, Repositories and Delete team. 404 to anyone outside the org |
| `/repos/new?owner={org}`   | Required   | New-repo form with the org preselected, if you own it, and its default visibility                                                                                                                                               |

The `/{owner}` route first checks if `owner` is a user; if not, falls back to org lookup. Org profile and user profile
share the same URL pattern, so a name belongs to a user or an org, never both. Org creation refuses a user's name, every
account-creating path refuses an org's name, and database triggers enforce both directions (see
[access-control](./access-control.md#usernames)).

The organization's header and tabs (`orgHeader`, `fragments.OrgSubnav`) also top `/orgs/{org}/settings`, and a user's
(`profileHeader`) top `/settings`. The Repositories, Packages, People and Teams tabs carry counts of what the viewer can
see. Owners get **New repository** on the Repositories tab and **New team** on the Teams tab. Members and teams are
managed on those tabs only, not on the settings page. Location, website, email and the other facts are in the About box,
which only the Overview shows.

An organization's picture is square (`components.OrgAvatar`) and a person's is round (`components.Avatar`).
Organizations have no followers.

The profile README is the `README.md` of the org's public repo named after the org (`{org}/{org}`), mirroring the
user-profile convention. Org owners see every org repo; other viewers see public repos plus private ones where they hold
a collaborator role or a team grant. The repo cards and the top-languages bar follow the same visibility. Languages
count each visible repo's cached `primary_language` (`LanguageService.AggregateForOrg`, over the same filtered list as
the cards).

## People

`/{org}?tab=people` lists every member, oldest first. A GET form filters it: `q` matches a username or display name
(case-insensitive substring, `OrgStore.SearchMembers`), and `role` is `owner` or `member`. Any other `role` is ignored.
Only members of the org, and a superadmin in admin mode, get the tab and the Overview's people panel. Anyone else falls
back to Overview, and `GET /api/v1/orgs/{org}/members` answers 403. The form works without JavaScript. The People tab
keeps the unfiltered count; a filtered list says "N of M members" and links back to the whole list.

Someone a group at the identity provider added has an **SSO** badge here and on teams. While a group still gives the
membership, there is no **Remove** and the routes answer `409`, for leaving too
([sso](./sso.md#mapping-groups-to-organizations-and-teams)).

An owner gets controls on every row but their own: a role select, which asks for the owner's confirmation before
promoting ([access-control](./access-control.md#confirming-sensitive-actions)), and Remove. Everyone else sees each role
as text. The rows are `fragments.OrgMembers`, rendered into `#org-people-list`. Their actions send `q` and `filter_role`
(not `role`, which the role change already uses). `AddOrgMember`, `RemoveOrgMember` and `UpdateOrgMemberRole` answer an
HTMX request with the People list filtered the same way.

An owner also gets **Add member**, a dialog (`fragments.OrgInviteMemberDialog`): a username, a role and an optional
team. The role is Member or Owner, and Owner asks for the confirmation. The new member joins the team in the same
request (`team`, a slug). The username field suggests people not yet in the org as you type, from
`GET /orgs/{org}/member-candidates?q=` (owner only; the JSON of `GET /search/people`). A change on the People tab also
sends the tab's count out of band (`fragments.OrgPeopleTotal`).

A superadmin's invitation from `/admin/users` can name an organization and a role in it, which the new account joins
when it signs up (see [access-control](./access-control.md#invitation-system)). Org owners invite only existing users,
by username.

## Profile

Owners edit these on the settings page (`POST /api/v1/orgs/{org}/profile`):

| Field           | Notes                                                                                        |
| --------------- | -------------------------------------------------------------------------------------------- |
| `display_name`  | Shown as the profile heading; falls back to the org name                                     |
| `description`   | Shown under the heading                                                                      |
| `website`       | Must be `http` or `https`; a bare host such as `acme.dev` is stored as `https://acme.dev`    |
| `location`      | Free text                                                                                    |
| `contact_email` | Shown publicly on the org profile as a `mailto:` link. Not collected on `/organizations/new` |

The org name (URL slug) changes through [Rename](#rename), not through this form.

## Rename

An owner renames the org from the Organization name card on the settings page. The form is `renameForm`, shared with
repositories: the current and new paths stay on screen, and again in the confirmation. It sends
`POST /api/v1/orgs/{org}/rename` with `name`, behind the danger-confirm dialog and the same step-up as transfer. The
name follows the creation rule ([Usernames](./access-control.md#usernames)) and the shared user/org namespace. Statuses:

- 422 for an invalid name or the name it already has.
- 409 when a user, another org or a leftover directory holds the name, or while one of its mirrors is syncing.
- 403 for a non-owner.

The `org.rename` audit entry records `from` and `to`.

`OrgService.RenameOrg` renames `<repos_root>/<old>/` to `<repos_root>/<new>/` in one `os.Rename`, so every repo, wiki
and trashed copy moves together. Then it runs `OrgStore.Rename`, which changes these in one transaction:

- the `organizations` row;
- `owner_name` on every repo row (soft-deleted included);
- the old name, inserted into `org_aliases`;
- the owner text kept in `events` and `notifications`.

If the transaction fails the directory is renamed back, and after a crash the next start does it
([Directory moves](./username-rename.md#directory-moves)). Repo ids don't change, so webhooks, stars, issues, pull
requests and avatars (keyed by org id) carry over. Payloads sent afterwards carry the new `repository.full_name`, while
`events.payload` and emails already sent keep the old text. Settings and team URLs (`/orgs/{org}/...`) don't redirect.

`org_aliases(org_id, name)` has a unique index on `lower(name)`. An old org name redirects until a user or organization
takes it. The owner-name triggers (migrations 080 and 129) then delete the org alias, and any repo alias under that
name. They do it in the same statement that creates the account. Renaming an org back to a name it had drops its own
alias. Resolution is one lookup, so a chain of renames stays flat.

The registry resolves an old org name through `org_aliases` too, so `docker pull` of `/v2/{old}/…` keeps working until
the name is taken (see [package-registry](./package-registry.md#permissions-transfers-and-rename)).

Redirects reuse the repository alias path. `RepoAliasStore.Resolve` falls back from `repo_aliases` to `org_aliases`
joined to the org's live repo of that name. So `/old/x` redirects to `/new/x` over the web (`301`/`308`), the API, git
HTTP and SSH. The visibility rule of [Renamed repositories](./git-transport.md#renamed-repositories) applies: a caller
who cannot read the repo gets the missing-repo reply. `/old` itself is answered by `PageUser` with a `301` to `/new`; an
org profile is public. Org pages other than the profile and its repos are not redirected.

## Repository defaults

Owners set these on the settings page (`POST /api/v1/orgs/{org}/repo-defaults`):

| Field                     | Values                   | Default   | Applied                                                                                                                                                          |
| ------------------------- | ------------------------ | --------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `default_repo_visibility` | `public`, `private`      | `private` | Preselected on `/repos/new` when the org is chosen as owner (an explicit `?visibility=` wins); used by `POST /api/v1/orgs/{org}/repos` when `private` is omitted |
| `default_branch_name`     | Non-empty, no whitespace | `main`    | Initial branch of every repo created under the org                                                                                                               |

## CI/CD

An owner manages the organization's [CI secrets and runners](./ci.md#secrets) at `/orgs/{org}/settings#ci`; the section
is hidden while `ci.enabled` is off. Both are POST-only forms behind the same owner check as the page (a member gets
403): `/orgs/{org}/settings/secrets`, `/secrets/{name}/delete`, `/runners/tokens` and `/runners/{id}/revoke`.

## Transfer and delete

- **Transfer** (`POST /api/v1/orgs/{org}/transfer`): the named user becomes an owner (added as a member first if needed)
  and the requesting owner is demoted to member. The requester is then redirected to `/{org}`, since the settings page
  is now closed to them. The settings dialog requires typing the org name (`confirm_name`).
- **Delete** (`POST /api/v1/orgs/{org}/delete`): requires `confirm_name` to equal the org name. It is refused with
  `ErrOrgHasRepos` while the org owns any live repository. Otherwise the `organizations` FK cascade would delete every
  repo, issue, PR, and comment. `OrgStore.Delete` checks with the org row and its repo rows locked. So a repo created,
  transferred in or restored meanwhile blocks the delete instead of being deleted by the cascade. Member rows cascade.
  Audit-log entries for the org are kept. A superadmin can also delete one, in admin mode, from
  [`/admin/organizations`](./access-control.md#repositories-and-organizations).

## Teams

A team is a named group of org members: `teams(org_id, name, slug, description)` and `team_members(team_id, user_id)`.
It holds repository roles in `team_repos(team_id, repo_id, role)`, where `role` is `reader`, `writer` or `admin`. The
org role stays `owner` or `member`.

- The slug is the name in lower case, with every run of characters other than ASCII letters and digits replaced by one
  hyphen. So `Core Team` and `core-team` collide. It is unique within the org (`ErrTeamSlugTaken`), not globally, and a
  name with no letter or digit is refused (`ErrInvalidTeamName`). Names are at most 64 characters, descriptions 500.
- Renaming re-derives the slug, so the page address changes and the old one 404s.
- Only an owner creates, renames and deletes teams and edits their members. Any org member can list teams and read a
  team's roster; an outsider gets `ErrTeamNotFound` (404), never a 403.
- A group at the identity provider can also add and remove members
  ([sso](./sso.md#mapping-groups-to-organizations-and-teams)).
- Only a current org member joins (`ErrNotOrgMember`). `TeamStore.AddMember` share-locks the org row that
  `OrgStore.changeMember` locks exclusively, so a join can't land after the removal that should have dropped it.
- Leaving or being removed from the org deletes the person's `team_members` rows for that org in the same statement as
  their `org_members` row. Deleting a user cascades through the `user_id` foreign key, and deleting a team or the org
  cascades through `team_id` and `org_id`.

### Repository grants

- **Resolution.** A user's effective role on a repo is the highest of their direct collaborator role and the grants of
  every team they belong to (`reader` < `writer` < `admin`). `CanRead` (private repo), `CanWrite` and `CanManage` use it
  through `RepoStore.EffectiveRole`. `readableBy` and `issueVisibleTo` (`writer` or `admin`) are the same rule in SQL.
  Removing the direct row keeps team access and removing the grant or the team membership keeps the direct role. A
  public repo keeps its public read and gains nothing from a `reader` grant.
- **`IsOwner` ignores teams.** A team `admin` manages settings and `reader`/`writer` collaborators but cannot grant,
  change or remove `admin`, transfer, archive or delete, exactly like a collaborator `admin`.
- **Managing grants is owner-only** (`TeamService.SetRepoGrant`, `RemoveRepoGrant`), because a team `admin` grant is an
  `admin` grant. The handler checks ownership before it looks the repo up, so a non-owner can't probe repo names. The
  repo must be a live repo of the team's org (`ErrRepoNotInOrg`, 422). Only an owner sees a team's grants, since they
  name private repos. The repo's collaborator section lists them read-only as "via team `x`" for anyone who manages it.
- **Leaving the org.** `RepoStore.UpdateOwner` and `RepoTransferStore.Accept` delete the repo's `team_repos` in the
  transaction that moves it, so a repo transferred out of the org keeps no team access. Nothing in the schema ties
  `repo_id` to `teams.org_id`. Deleting a repo cascades. Soft-deleting keeps the grants for a restore.
- **Pickers.** The assignee and reviewer pickers (issue, pull request and new-pull-request pages, and the project board)
  list `RepoService.ListAssignable`. It holds direct collaborators, members of a team holding `writer` or `admin` on the
  repo, and, on an org repo, the org's owners, each user once. A member of a `reader` team isn't listed because they
  can't be assigned work or submit a review. The @-mention autocomplete searches all accounts, plus the teams of the
  repo's org for an org member.
- **Team reviewers.** A team that holds `writer` or `admin` on the repo can be asked to review a pull request. The
  reviewer picker lists it as `org/team` beside the users. `pull_review_requested_teams` stores one row per pull request
  and team. Requesting a team subscribes and notifies each member with `review_requested`, except the requester and the
  pull request's author, and a repeat request notifies nobody. The request counts as answered once any member but the
  author submits a review. The sidebar then shows "Reviewed" instead of "Awaiting review", and the pull request leaves
  the other members' "review requested" list. It never counts toward required approvals; only the members' own approvals
  do. A team's CODEOWNERS entry (`@org/team`) is requested when a pull request is opened through the JSON API, and
  preselected in the new-pull-request form. A team that can't review the repo is skipped.
- **Team mentions.** `@org/team` in a new issue or pull request comment sends `mention` to each member who can read the
  repo, except the author. A member who is also named gets it once. The author must be an org member; otherwise the
  token counts as a mention of the user `org`, as before teams existed. Rendered Markdown links it to the team page only
  for a viewer in the org (`TeamService.ResolveMention`). So an outsider sees the old `@org` link and can't probe for
  team names.

## Audit log

These changes write audit entries with `target_type = 'org'` and `target_id` set to the org ID:

- Profile edits write `org.profile.update`, and repository-default changes `org.defaults.update`.
- Avatar changes write `org.avatar.update` and `org.avatar.remove`.
- Renames write `org.rename`.
- Ownership transfers write `org.transfer`, with the new owner's name in `to`.
- Deletes write `org.delete`.
- Team changes write `org.team.create`, `org.team.update`, `org.team.delete`, `org.team.member_add`,
  `org.team.member_remove`, `org.team.repo_grant` and `org.team.repo_revoke`. The team's slug is in the details.

The settings page lists the 25 most recent entries for the org.

The endpoints are in the [API reference](./api-reference.md#organizations). HTMX requests to add, remove, or change the
role of a member respond with the `OrgMembers` fragment. The People tab swaps it into `#org-people-list` (see
[People](#people)).
