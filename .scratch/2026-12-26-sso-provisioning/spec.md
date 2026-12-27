# SCIM provisioning and SAML group mapping

Created: 2026-12-26
Category: enhancement
Status: done

Stream [11](../../docs/roadmap/streams/11-sso-provisioning.md). Docs to read first: [sso](../../docs/sso.md),
[access-control](../../docs/access-control.md#suspended-accounts), [organizations](../../docs/organizations.md),
[username-rename](../../docs/username-rename.md),
[ADR 16](../../docs/adr/0016-api-v1-only-gains-and-removals-are-announced-two-releases-ahead.md).

| Branch                  | Worktree                           | PR title                                              |
| ----------------------- | ---------------------------------- | ----------------------------------------------------- |
| `feat/sso-provisioning` | `.worktrees/feat+sso-provisioning` | `feat(sso): SCIM provisioning and SAML group mapping` |

Written against `main` at `b6ed8112`. Migrations start at 213. **(Q1)** to **(Q18)** refer to the decisions at the end.

## Problem Statement

- When someone leaves, an admin has to remember to suspend their account. The identity provider (IdP) knows, but
  Cloudzilla never hears.
- Organization and team membership is kept by hand, although the IdP already has the groups. LDAP group mapping sets the
  instance role only, and SAML has no mapping.
- An existing account can't be linked to single sign-on. The refusal says to link it "from account settings", where no
  such setting exists.

## Solution

The IdP creates, updates and suspends accounts over SCIM 2.0. A superadmin maps IdP groups to organizations and teams,
fed by SCIM or by the SAML sign-in.

## User Stories

1. As a superadmin, I want a leaver's access to end when they are disabled at the IdP.
2. As a superadmin, I want a joiner to have an account and teams before their first sign-in.
3. As a superadmin, I want no IdP value to take over an existing account without my approval.
4. As a superadmin, I want to link the accounts people already have.
5. As a superadmin, I want to replace the SCIM token without stopping provisioning.
6. As an organization owner, I want people I added by hand to stay, and to see who came from SSO.
7. As a user whose name changes, I want to keep my account, repositories and old links.
8. As an operator using SAML without SCIM, I want teams to follow the IdP's groups.

## Implementation Decisions

### Protocol

Base URL: `<server.base_url>/api/scim/v2` (Q2). `middleware.APIAlias` must leave `/api/scim/` alone, as it does
`/api/runner/`. The path needs no reserved username.

| Route                                                      | Methods                          |
| ---------------------------------------------------------- | -------------------------------- |
| `/Users`, `/Groups`                                        | `GET` (list, filter), `POST`     |
| `/Users/{id}`, `/Groups/{id}`                              | `GET`, `PUT`, `PATCH`, `DELETE`  |
| `/ServiceProviderConfig`, `/ResourceTypes`, `/Schemas`     | `GET`, with the token            |

- Content type `application/scim+json`; `application/json` is accepted too. Errors use the SCIM error schema.
- `id` is a random UUID, never the Cloudzilla user ID, and is not reused after `DELETE`.
- **Filters:** `eq` and `and` on `id`, `userName`, `externalId` and `displayName`, ignoring attribute-name case.
  `userName` and `displayName` compare ignoring case. Anything else is `400 invalidFilter`. No match is `200` with an
  empty list.
- **Lists:** `startIndex`, `count` (at most 200), `excludedAttributes=members`.
- **Only provisioned accounts and pushed groups are visible.** Looking up a local account finds nothing.
- **PATCH** accepts what Entra and Okta really send: `op` in any case; `active` as a boolean or as `"True"`/`"False"`;
  a path-less `replace` with an object, dotted keys included; `emails[type eq "work"].value`; member removal by a value
  list or by `members[value eq "…"]`. An unparseable `active` is `400`, never "true".
- Unknown attributes are ignored. `password` is dropped, never stored or logged.
- A `PUT` without `active` leaves it unchanged.
- Not supported, and said so in `ServiceProviderConfig`: bulk, sort, ETags, `/Me`, changing a password.

### Credential (Q1)

- `scim_tokens`: name, SHA-256 hash, creator (`ON DELETE SET NULL`), created, expiry (optional), last used. Prefix
  `czs_`. At most two. Creating one needs the superadmin's confirmation, and deleting one does too.
- It works on `/api/scim/v2` only, and nothing else works there: no session, personal token, OAuth or Workflow token.
- It belongs to no user, so suspending or deleting its creator changes nothing.
- SCIM off answers `403` to a valid token. A bad token is `401`, counted against the IP like any other.
- A `scim` rate-limit resource, one bucket per token, large enough for a first sync of a few thousand people. The body
  limit is 5 MB, for a `PUT` of a large group.
- The IP allowlist applies, with no exemption ([ADR 10](../../docs/adr/0010-ip-allowlist-has-no-superadmin-bypass.md)).
- `internal/middleware/setup.go` needs no change: no token can exist before setup.

### Provisioned accounts (Q3)

- `scim_users`: UUID, `user_id` (unique, cascade), the IdP's `userName`, `externalId` and email as last sent, `active` as
  last sent, and the username SCIM gave. That last one is a record of the past, so a rename must not rewrite it, and
  `TestUserRename_CoversEveryNameColumn` should not need it.
- SCIM can be turned on only while SAML is on. If SAML is turned off later, SCIM keeps running so that suspensions still
  arrive, and the card warns.
- Setting `nameid_field`: `userName` (default) or `externalId`. SCIM writes `sso_provider = 'saml'` and that value as
  `sso_id`. Changing the setting relinks every provisioned account in one transaction, and is refused if any lacks the
  value.
- With `userName`, sign-in falls back to a case-insensitive match among provisioned accounts, since SCIM user names
  ignore case.
- No password. `is_invited` is set as for SAML. The email stays unverified. Email is the primary one, else the first,
  else a `userName` that is an address, else `400`.
- The existing rule for passkeys covers these accounts: they are SAML-linked.
- A `POST` with `active: false` creates the account suspended.

### Matching (Q4)

| The IdP's `POST` meets                                       | Answer                                              |
| ------------------------------------------------------------ | --------------------------------------------------- |
| Nobody                                                       | Creates                                             |
| An account already linked to the same SAML NameID            | Adopts it, without changing its username. `201`     |
| An account with that email, any additional email included     | `409 uniqueness`, recorded as a conflict            |
| A taken, held or reserved username                           | `409 uniqueness`, recorded as a conflict            |
| A provisioned account with that `userName` or `externalId`   | `409 uniqueness`                                    |

An account is never linked by email or username. A superadmin account already linked to that NameID is adopted, since
the IdP controls its sign-in already.

**Username (Q5):** the part of `userName` before `@`, with characters outside the username rule replaced by `-`. It gets
no numeric suffix. SAML sign-in without SCIM keeps its rule.

### Conflicts

`scim_conflicts` has one row per IdP identity and kind, updated on each attempt and removed once resolved. A superadmin
acts on them at `/admin/sso`, each action confirmed and audited.

| Kind       | Meaning                                                  | Action               |
| ---------- | -------------------------------------------------------- | -------------------- |
| `create`   | The email or username belongs to an account              | Link                 |
| `identity` | A new sign-in identity for a superadmin                  | Approve              |
| `rename`   | The new username was refused, with the reason            | Rename               |
| `email`    | A new address for an account that has a password         | None: shown only     |

**Link (Q12)** creates the `scim_users` row, so the IdP's next lookup finds the account.

- It removes the password and Google sign-in and moves the account to the email sent, except on a superadmin's account,
  and ends the account's sessions.
- Tokens, SSH keys and passkeys stay. A stranger could have registered the address first, so the row shows whether the
  local email was ever verified, the account's age and its last sign-in. For an unverified one the dialog offers to
  revoke its tokens and keys, ticked by default.
- The request carries the identity shown. If the IdP changed the conflict in between, it is refused.
- Several ordinary accounts can be linked at once; a superadmin's only alone. An LDAP-linked account is refused.

**Unlink**, on `/admin/users/{username}`, removes the SCIM and SAML link and stores a random password hash, so an admin
can issue a reset link and "Forgot password" works. It is no lock-out: suspending is.

### Updates

- **Identity (Q13):** `userName` and `externalId` are saved, and `sso_id` with them, whatever happens to the username.
- **Username:** if the account still has the username SCIM gave, and the new `userName` makes a different one, call
  `UserService.Rename` with `SkipHoldLimit`. If it is refused for any reason (taken, held, a leftover directory, a
  syncing mirror, a running import), the answer is still `200` and a `rename` conflict is recorded.
- **Email (Q14):** applied only when the account has no password. A taken address is `409`.
- **Display name:** applied when the IdP changes it.
- A value counts as changed against what the IdP last sent, so a person's own later edits survive a repeated `PUT`.
- **Superadmins (Q15):** SCIM may suspend, lift its own suspension and change group memberships. A new identity is `409`
  and an `identity` conflict. A new email, display name or username is not applied.

### Suspension (Q6, Q7)

- `active: false` and `DELETE` use `UserStore.Suspend`, so every way in closes as for an admin's suspension.
- `users.suspended_by_scim` marks SCIM's own suspensions. `active: true` lifts only those. An admin's suspension clears
  the mark, and an unsuspension clears it too.
- `active` in responses is what the IdP last sent, so a suspension by hand doesn't make it retry.
- **Suspension comes first and stands by itself.** If one request suspends and also changes something that is refused,
  the account is still suspended.
- The last active superadmin is refused with `409` and audited.
- A sole organization owner is suspended. The audit entry names the organizations.
- `DELETE` also removes the SCIM and SAML link and the group memberships it gave, and stores a random password hash.
  The account, its repositories and its username stay. Repeating it is `404`.
- Someone who comes back after a `DELETE` meets their old username, so it is a `create` conflict: Link reactivates the
  account, or the admin renames it when it is another person.

### SAML sign-in while SCIM is on (Q16)

A NameID without an account is refused with "Your account hasn't been set up yet. Ask your administrator." Only SCIM
creates accounts, whatever `allow_registration` says. `allow_login` works as before. LDAP is unchanged. The misleading
"link SSO from account settings" text is corrected.

### Groups (Q8, Q10)

- `idp_groups`: source (`scim` or `saml`), value or display name, UUID, `externalId`. `idp_group_members`: group, user.
  `group_mappings`: group, `org_id`, `team_id` (nullable), all cascading.
- Setting `group_source`: `off` (default), `saml` or `scim`; and `groups_attribute` for SAML.
- A mapping gives membership of an organization or of a team. A team includes organization membership. Never the owner
  role, never superadmin. Unmapped groups do nothing.
- A group may have several mappings and a team several groups.
- **SCIM groups:** created, renamed, filled and deleted by the IdP. Mappings follow the group's ID, so a rename keeps
  them. A second group of the same display name is `409`. A member that isn't a provisioned account is
  `400 invalidValue`; removing an unknown one is a no-op. Group `PATCH` answers `204`.
- **SAML groups (Q11):** a typed value, compared exactly. Only mapped values are stored, at sign-in.

| The assertion has                                             | Effect                              |
| ------------------------------------------------------------- | ----------------------------------- |
| The attribute, with values                                    | Exactly those groups                |
| The attribute, empty, or no such attribute                    | In no groups                        |
| Entra's overage claim (a name ending in `/groups.link`)       | Nothing changes; a warning is logged |

A failure while applying groups is logged and does not block the sign-in.

### Synced members (Q9, Q17)

- `org_members.synced` and `team_members.synced`, false for existing rows. Sync adds rows with it set and removes only
  such rows.
- One function reconciles a set of targets for a set of people, in one transaction, with the organization rows locked in
  ID order as `OrgStore.changeMember` does. SCIM reconciles everyone in the targets of the changed group; a SAML sign-in
  reconciles that person in all targets; deleting a mapping reconciles everyone in its target.
- A synced organization membership ends when no mapped group gives it and the person is in none of its teams.
- Making a synced member an owner by any route clears `synced`, so sync never removes an owner.
- Removing a member whom a group gives, or their leaving, is refused with `409` on every route while group sync is on, as the next
  sync would undo it. With it off, it works, and so it does for a membership that no group of the current source gives.
- Switching the source changes no membership. Those already synced follow the new source once it reports.
- Organization owners see an "SSO" badge on the People tab and on teams.

### Audit

Actor `scim` or `saml`, with no actor ID. New actions: `scim.user.create`, `.adopt`, `.update`, `.identity`, `.rename`,
`.suspend`, `.suspend_refused`, `.unsuspend`, `.delete`; `sso.member.add`, `.remove` (group, organization, team);
`admin.scim.token_create`, `.token_delete`, `.link`, `.unlink`, `.approve`, `.settings`; `admin.sso.mapping_add`,
`.mapping_delete`, `.group_settings`. `scim.user.identity` records the old and new values.

### Pages (Q18)

`/admin/sso` gains two cards. The mock is approved by the user before the page is built.

- **SCIM:** switch, base URL with Copy, NameID field, tokens, last request received, conflicts.
- **Group mapping:** source, SAML attribute, and a table of group, organization and team. For SCIM the group is picked
  from those received; for SAML it is typed.

`/admin/users/{username}` shows that an account is provisioned, who suspended it, and Unlink.

## Security notes

- A stolen SCIM token together with an ordinary IdP account can take over an ordinary account, by giving it the thief's
  identity. Superadmins are excluded. This is inherent in SCIM, so the docs say to guard the token like an admin
  password, and `scim.user.identity` makes it visible.
- A person at the IdP who can create groups can't gain anything until a superadmin maps the group.

## Testing Decisions

- PATCH and list handling run against the request bodies in Microsoft's and Okta's documentation, copied verbatim into
  `testdata/scim/` with their source.
- One end-to-end run against a real SCIM client in Docker, with its requests captured as fixtures, and a Keycloak SAML
  response with groups captured as the existing one was.
- Every credential kind is tried on the SCIM routes, and the SCIM token on every other kind of route.
- A suspended account is tried over a session, a token, SSH and git over HTTP.
- Takeover attempts: an existing email, a username, a held name, a superadmin's identity, a reused address after
  `DELETE`, and a conflict changed between viewing and linking.
- Concurrent group changes, and a sync racing an owner's removal or promotion.
- Pages and mocks in light and dark at 1440, 820 and 390.

## Shared with other streams

- `audit_log.go`, `audit_labels.go`, `router.go`, `services.go`, `stores.go`, the rate limiter and its config.
- `OrgStore.SetOwner` and `UpdateMemberRole` clear `synced`; `OrgStore.RemoveMember` and the team one can now answer 409
  (12 calls `AdminAddOwner`).
- Audit entries appear with the actor names `scim` and `saml` and no actor ID (12's audit log API).
- `scope.go` is untouched: the SCIM token isn't a personal token.
- Migrations 213 and 214.
- Team lists in tag protection and push rules follow synced membership with no change (10).

## Out of Scope

- SCIM with LDAP sign-in; mapping LDAP groups to organizations or teams
- Setting the superadmin or owner role from a group
- Creating organizations or teams from groups; nested groups
- Reading Entra's groups through Microsoft Graph
- A user linking their own account; bulk, sorting and ETags in SCIM
- OAuth client credentials in place of the token

## Decisions

The user took every recommendation on 2026-12-26.

1. **Credential:** an instance-owned SCIM token, at most two, not tied to a person.
2. **Address:** `/api/scim/v2`.
3. **Sign-in:** through SAML only; a setting says which SCIM field is the NameID.
4. **Existing accounts** are never linked by email or username. A superadmin links them; an equal SAML NameID is adopted.
5. **Usernames** come from the part before `@`; a taken one is a conflict, not a numbered name.
6. **`active: false` and `DELETE`** both suspend. `DELETE` also unlinks. Only a superadmin deletes accounts.
7. **SCIM lifts only its own suspensions.**
8. **Groups** act only through mappings made by a superadmin, and give membership only.
9. **Members added by hand stay.** Sync removes only what it added.
10. **One source of groups:** SAML or SCIM.
11. **A missing SAML groups attribute** means no groups; Entra's overage link changes nothing.
12. **Linking** removes the password and Google sign-in, except for superadmins. Unlink exists.
13. **A rename at the IdP** always updates the identity; a refused username is listed.
14. **Email changes** apply only to accounts without a password.
15. **Superadmins:** SCIM may only suspend, lift its own suspension and change groups.
16. **While SCIM is on**, only SCIM creates accounts at SAML sign-in.
17. **Switching the source or turning sync off** removes nobody.
18. **Two cards** on `/admin/sso`, mocked first.

## Tickets

| Ticket | What                                                     | Blocked by     |
| ------ | -------------------------------------------------------- | -------------- |
| 01     | Mock of the settings page, approved by the user          | None           |
| 02     | SCIM settings, token, authentication and discovery       | None           |
| 03     | Create, read and list users; conflicts recorded          | 02             |
| 04     | Update users: identity, rename, email, superadmin limits | 03             |
| 05     | Suspend, unsuspend and `DELETE`                          | 03             |
| 06     | SAML sign-in while SCIM is on                            | 03             |
| 07     | Link, approve, rename and unlink                         | 04, 05         |
| 08     | Group mapping and synced members                         | None           |
| 09     | SCIM groups                                              | 03, 08         |
| 10     | SAML groups                                              | 08             |
| 11     | The pages                                                | 01, 07, 09, 10 |
| 12     | Docs, glossary, ADR and end-to-end checks                | 02 to 11       |
