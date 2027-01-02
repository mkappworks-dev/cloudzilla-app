# Settings and sections in the search palette

Created: 2027-01-02
Category: enhancement
Status: done

Asked for by the user on 2027-01-02, for v0.15.0. Docs to read first: [access-control](../../docs/access-control.md),
[htmx-patterns](../../docs/htmx-patterns.md), [api-reference](../../docs/api-reference.md) (`/search/palette`).

| Branch                  | Worktree                           | PR title                                                            |
| ----------------------- | ---------------------------------- | ------------------------------------------------------------------- |
| `feat/palette-sections` | `.worktrees/feat+palette-sections` | `feat(search): find settings and sections from the search palette` |

**(Q1)** to **(Q4)** refer to the decisions at the end.

## Problem Statement

- The palette lists main pages only. "2FA", "webhooks" and "deploy key" find no setting.
- It matches the title and hint only, so a common word for a setting finds nothing.
- No admin page is listed.

## Solution

Sections become results, such as "Webhooks · Repository settings". Each opens its section directly, and other names for
it find it too. A viewer gets only the sections they can open.

## User Stories

1. As a repository admin, I want to type "webhooks" and land on that section.
2. As a user, I want "2FA" to find two-factor authentication.
3. As a superadmin, I want to reach any admin page from anywhere.
4. As a reader of a repository, I must not learn about sections that I can't open.
5. As a keyboard user, I want Enter, the arrows, Tab and Escape to work as they do now.

## Implementation Decisions

### One list

- `internal/view/sections.go` holds every section once: label, link, other names, and the condition for showing it.
- The "Settings sections" menus, the admin tabs and the palette all read that list, so they can't drift apart.
- Some entries are for the palette only, such as Two-factor authentication, which is a card inside Security (Q3).
- A test renders each settings page and checks that every listed anchor exists on it.

### Who gets which sections

The server leaves a section out of the HTML. The script never hides one. The conditions use data that every page
already has, so there are no new queries.

| Sections              | Listed on                                 | Listed for                                                       |
| --------------------- | ----------------------------------------- | ---------------------------------------------------------------- |
| Account settings      | every page                                | signed-in users                                                  |
| Repository settings   | that repository's pages                   | people who manage it (`RepoSubnav.CanManage`)                    |
| Owner-only ones       | that repository's pages                   | its owner, an owner of its organization, or anyone in admin mode |
| Security tab          | that repository's pages                   | people who can write to it (`RepoSubnav.CanWrite`)               |
| Insights              | that repository's pages                   | everyone who can read it                                         |
| Organization settings | the organization and its repositories (Q2) | its owners, or anyone in admin mode                              |
| Admin pages           | every page                                | superadmins                                                      |

- **Admin mode off.** A superadmin still gets every admin page, because those pages open without it. They get the
  settings of a repository or organization only where they have the rights of a normal user.
- **Archived repositories** keep all their settings sections, as the menu does. "Unarchive" finds Archive.
- **Mirrors** add Mirror. **CI/CD off** removes the CI/CD sections and Runners.
- **Imported contributions** is not listed. Knowing whether a user has any needs a query on every page.

### Matching

- The typed text is split into words. Each word must start a word of the label, the other names or the place.
- At least one word must match the label or the other names. So "settings" alone doesn't list every section, and
  "webhook org" finds the organization's webhooks.
- After Tab moves the palette to another repository or organization, the sections of the one on screen are left out.
- Sections need a word of two characters. An empty palette, and `>` with nothing after it, look as they do now.
- Label matches come before other-name matches. Ties keep the order: repository, organization, account, admin.
- At most five sections show. After `>`, all matches show.
- Sections get their own "Settings" group, above issues, repositories, people and pages (Q1).
- Enter still searches for the typed text, unless it is exactly a listed repository, person, organization or number.
- The place is the row's hint, so a screen reader says "Webhooks Repository settings".

### Opening a section

- On another page it is a normal link.
- On the same settings page only the `#anchor` changes. The palette closes first, then the section switches.
  `settings-sections.js` already handles the change.
- Recent items don't record sections. They hold repositories, issues and pull requests, as now.
- Without JavaScript there is no palette, as now.

### Size

Sections are grouped by place in the HTML, so the place, the page's link and the icon are written once. The target is
under 8 KB before compression for the worst case, a superadmin in an organization's repository. A test holds it.

## Sections and their other names

"Inside" means a card with no menu entry of its own (Q3).

### Repository settings

| Section            | Shown when | Other names                                                                      |
| ------------------ | ---------- | -------------------------------------------------------------------------------- |
| General            |            | description, homepage, website, default branch                                   |
| Repository name    | inside     | rename                                                                           |
| Settings file      | inside     | import, export, JSON, copy settings                                              |
| Mirror             | a mirror   | pull mirror, sync, upstream, stop mirroring                                      |
| Access             |            | features, issues, discussions, projects, wiki, code navigation                   |
| Pull requests      |            | merge, squash, rebase, fast-forward, delete branch                               |
| Collaborators      |            | members, people, teams, permissions, invite, share                               |
| Contributions      |            | contributors, who can contribute, limits, approve, block, ban                    |
| Deploy keys        |            | SSH key                                                                          |
| Labels             |            | issue labels                                                                     |
| Branch protection  |            | protected branches, branch rules, required reviews, status checks                |
| Tag protection     |            | protected tags, tag rules                                                        |
| Push rules         |            | commit message, file size                                                        |
| Webhooks           |            | hooks, integrations, events                                                      |
| Push mirrors       |            | backup, sync, replicate                                                          |
| Secret scanning    |            | leaked secrets, push protection, credentials, custom rules                       |
| CI/CD              | CI/CD on   | actions, workflows, pipelines                                                    |
| CI/CD secrets      | inside     | variables, environment variables, tokens                                         |
| Environments       | inside     | deployments, staging, production                                                 |
| Caches             | inside     | CI cache, clear cache                                                            |
| Runners            | inside     | build machines, agents                                                           |
| Template           | owner      | template repository, starter                                                     |
| Visibility         |            | public, private                                                                  |
| Archive            | owner      | unarchive, read-only                                                             |
| Transfer ownership | owner      | move, new owner                                                                  |
| Delete repository  | owner      | remove                                                                           |

### Repository Security tab and Insights

| Section             | Place    | Other names                                     |
| ------------------- | -------- | ----------------------------------------------- |
| Secret alerts       | Security | leaked secrets, credentials                     |
| Secret scanning rules | Security | push protection                               |
| Pulse               | Insights | activity, statistics                            |
| Contributors        | Insights | authors, commits, graphs                        |
| Dependencies        | Insights | packages, libraries                             |

### Organization settings

| Section             | Shown when | Other names                                  |
| ------------------- | ---------- | -------------------------------------------- |
| General             |            | description, avatar, display name            |
| Organization name   | inside     | rename                                       |
| Repository defaults |            | base permissions, default branch, visibility |
| Webhooks            |            | hooks, integrations, events                  |
| CI/CD               | CI/CD on   | actions, secrets, variables, runners         |
| Packages            |            | registry, containers, storage                |
| Audit log           |            | history, events, activity                    |
| Transfer ownership  |            | new owner                                    |
| Delete organization |            | remove                                       |
| People              | a tab      | members, invite, roles, owners               |
| Teams               | a tab      | groups                                       |

### Account settings

| Section                   | Shown when | Other names                                                       |
| ------------------------- | ---------- | ----------------------------------------------------------------- |
| Profile                   |            | name, bio, avatar, picture, company, location                     |
| Username                  |            | rename, handle                                                    |
| Email                     |            | addresses, verify, private email, noreply                         |
| Appearance                |            | theme, dark mode, light mode, code colors, syntax highlighting    |
| Keyboard shortcuts        |            | hotkeys, keys                                                     |
| Notifications             |            | email notifications, digest, alerts                               |
| Saved replies             |            | canned responses, templates                                       |
| Security                  |            | sign-in                                                           |
| Password                  | inside     | change password                                                   |
| Two-factor authentication | inside     | 2FA, TOTP, MFA, two-step, authenticator, backup codes             |
| Passkeys                  | inside     | WebAuthn, fingerprint, security key, Touch ID                     |
| Connected accounts        | inside     | Google, OAuth, social sign-in                                     |
| Sessions                  |            | devices, sign out, log out                                        |
| SSH keys                  |            | public key                                                        |
| Signing keys              |            | GPG, PGP, signed commits, verified                                |
| Access tokens             |            | personal access token, PAT, API key                               |
| OAuth apps                |            | applications, authorized apps, integrations                       |
| Packages                  |            | registry, containers, storage                                     |
| Export your data          | inside     | download, backup, GDPR                                            |
| Delete account            |            | close account, remove                                             |

### Admin

| Page or section    | Other names                                                 |
| ------------------ | ----------------------------------------------------------- |
| Instance settings  | admin settings, sign-up, registration, feature flags        |
| Invitations        | invite users                                                |
| Terms of service   | legal, policy                                               |
| Recovery contact   | support, forgotten password                                 |
| Commit signing     | GPG, signed commits, verified                               |
| Email verification | verify email                                                |
| Users              | accounts, members, suspend, superadmin                      |
| Repositories       | all repositories                                            |
| Organizations      | all organizations                                           |
| Audit log          | history, events                                             |
| Single sign-on     | SSO, sign-in, identity provider                             |
| LDAP               | Active Directory, directory                                 |
| SAML 2.0           | Okta, Entra, identity provider                              |
| SCIM               | provisioning                                                |
| Group mapping      | SSO groups, roles                                           |
| Access policies    | IP allowlist, network, firewall                             |
| Mirrors            | sync                                                        |
| Runners (CI/CD on) | CI, build machines                                          |
| Secret scanning    | leaked secrets, push protection, custom rules               |
| Admin mode         | sudo, elevate                                               |

The merge queue (stream 17) adds its settings inside Branch protection. Whoever merges second adds "merge queue" to that
row's other names.

## Testing Decisions

- View tests: the sections for an anonymous viewer, a reader, a writer, a repository admin, an owner, an organization
  owner, and a superadmin with admin mode on and off; mirrors, archived repositories and CI/CD off.
- Router tests: a reader's repository page holds no repository settings anchor, and a normal user's page holds no
  `/admin/` link.
- The menus and the palette list the same sections, and every anchor exists on its page.
- Live checks with a browser: matching, ranking, the same-page switch, keyboard use, and mock against real page at 1440,
  820 and 390 in light and dark.

## Out of Scope

- The settings of a repository that you aren't in.
- Actions from the palette, such as "add webhook".
- A team's own settings page.
- Misspelled words.

## Shared files

`mockups/shell.js`, `mockups/COVERAGE.md`, `docs/api-reference.md`. No migration and no change in
`internal/service/services.go`.

## Decisions

Answered by the user on 2027-01-02.

1. **Q1.** Matching settings show above issues, repositories and people, at most five.
2. **Q2.** Only the settings of the organization and the repository you are in are listed.
3. **Q3.** Cards inside a section get a row of their own.
4. **Q4.** The list of sections and other names is accepted as written.
