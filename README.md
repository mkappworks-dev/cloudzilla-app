<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/images/logo-dark.svg">
    <img src="docs/images/logo-light.svg" alt="Cloudzilla logo" width="96" height="96">
  </picture>
</p>

<h1 align="center">Cloudzilla</h1>

<p align="center">A minimal, self-hosted Git forge: one binary, no external runtime dependencies.</p>

<p align="center">
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-BSL_1.1-blue.svg" alt="License: BSL 1.1"></a>
</p>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/home-dark.png">
  <img src="docs/images/home-light.png" alt="The Cloudzilla home page: repository, pull request, issue and commit counts, items that need your attention, your repositories, and recent activity">
</picture>

> **Alpha**: Cloudzilla is under active development. APIs and features may change. Not recommended for production use
> yet.

**Stack:** Go · Templ · HTMX · Alpine.js · Tailwind CSS · PostgreSQL. See [Architecture](./docs/architecture.md).

## Features

### Code

- **Git hosting** over HTTP and SSH, with branches, private branches, tags and Git LFS
- **Code browser** with blame, history, diffs, go to definition, find references, a file outline and symbol search
- **Repositories**: templates, archiving, soft delete, a dependency graph, and editing, renaming and deleting files in
  the browser
- **Import** from another host, with issues, pull requests, wiki, releases and packages from GitHub and GitLab, and
  discussions from GitHub
- **Mirrors**: pull and push mirrors with scheduled sync
- **Pull requests**: fast-forward, merge, squash and rebase, drafts, auto-merge, conflict detection, a
  [merge queue](./docs/merge-queue.md) that tests each one on top of those ahead of it, and
  [stacks](./docs/stacked-prs.md) that merge together and restack themselves
- **Code review**: approve or request changes, inline comments, one-click suggestions, CODEOWNERS auto-assign
- **Search**: a ⌘K palette to jump to pages, settings, repositories, issues, pull requests, people and files; full-text
  and code search

### Collaboration

- **Issues**: labels, assignees, milestones, templates, pinning, locking, private issues
- **Projects**: Kanban boards, milestones with progress, activity feeds
- **Community**: wikis, discussions, gists, profile READMEs, topics, stars, forks, reactions, @mentions, saved replies,
  explore and trending
- **Moderation**: limits on who can contribute, bans, and deleting issues, pull requests and discussions for good
- **Organizations** with owner and member roles, and teams with their own repository access
- **Notifications** in the app and by email, with watching and subscriptions

### Automation

- **CI**: YAML workflows run in containers by `cz-runner`, with secrets and fork approval; results feed commit statuses
  and branch protection
- **Releases and packages**: release assets with download counts, an OCI container registry, generic package files
- **Integrations**: signed webhooks with retries and delivery logs, a commit status API, OAuth apps, the `cz` CLI

### Security and access

- **Permissions** at instance, organization and repository level, branch protection, deploy keys, access tokens
- **Sign-in**: passwords with TOTP 2FA, passkeys, Google, LDAP and SAML with group-to-role mapping, SCIM provisioning,
  invitations
- **Protection**: signed-commit verification and instance-signed server commits, secret scanning with push protection,
  an IP allowlist, an audit log

### Running it

- **Setup and admin**: a first-run wizard, site settings, user suspension, the `cz-admin` operator CLI
- **Storage** on local disk or S3-compatible services, with a command to move from disk to S3
- **Operations**: health probes, Prometheus metrics, backup and restore, rate limits and per-owner quotas

## Quick start

### Docker

```bash
echo "CZ_AUTH_JWT_SECRET=$(openssl rand -hex 32)" >> .env   # the server refuses to start without one
make docker-build
make docker-run
docker compose exec cloudzilla /app/cz-admin migrate
```

Open <http://localhost:8080>. The first visit redirects to `/setup`, where you create the superadmin. Data persists in
the `cloudzilla_data` and `postgres_data` volumes. `make docker-down` stops and removes the containers. For a production
setup, see [deployment](./docs/deployment.md).

### Local development

**Prerequisites:** Go 1.27+, and PostgreSQL 15+ or Docker.

```bash
go mod tidy
make setup-tailwind setup-templ setup-air   # one-time tools
docker compose up -d postgres               # or any PostgreSQL 15+ with a cloudzilla role and database
make migrate
make dev                                    # http://localhost:8080, reloads on save
```

The first visit redirects to `/setup`. For an instance filled with test data, run `make seed` on the fresh database
after `make migrate`. See [`cz-admin seed`](./docs/configuration.md#cz-admin-seed).
[CONTRIBUTING](./CONTRIBUTING.md#development-setup) describes every make target and the dev loop.

## Documentation

### Running Cloudzilla

| Document                                               | Description                                                                             |
| ------------------------------------------------------ | --------------------------------------------------------------------------------------- |
| [docs/deployment.md](./docs/deployment.md)             | Docker quick start, env var overrides                                                   |
| [docs/configuration.md](./docs/configuration.md)       | Config reference, env vars, `cz-admin` commands                                         |
| [docs/access-control.md](./docs/access-control.md)     | Roles, setup, invites, sign-in, the IP allowlist                                        |
| [docs/private-branches.md](./docs/private-branches.md) | Branches that only invited people see: who sees one, making one, merging                |
| [docs/contributions.md](./docs/contributions.md)       | Who can open issues and pull requests, and bans                                         |
| [docs/deleting.md](./docs/deleting.md)                 | Deleting issues, pull requests and discussions for good                                 |
| [docs/code-navigation.md](./docs/code-navigation.md)   | Definitions, references, outline and symbol search, and how to turn them off            |
| [docs/sso.md](./docs/sso.md)                           | LDAP and SAML sign-in, SCIM provisioning, group mapping                                 |
| [docs/storage.md](./docs/storage.md)                   | Local and S3 backends, object layout, moving to S3                                      |
| [docs/ci.md](./docs/ci.md)                             | Workflows, runs, `cz-runner`, secrets, fork approval                                    |
| [docs/package-registry.md](./docs/package-registry.md) | OCI registry and generic packages, tokens, quotas, GC                                   |
| [docs/git-lfs.md](./docs/git-lfs.md)                   | Git LFS: Batch API, linking, quotas, sweep                                              |
| [docs/repo-import.md](./docs/repo-import.md)           | Import jobs, records and packages from GitHub and GitLab, SSRF guard, `import.*` config |
| [docs/repo-rules.md](./docs/repo-rules.md)             | Tag protection and push rules: what they check, on which paths, and how they refuse     |
| [docs/repo-mirrors.md](./docs/repo-mirrors.md)         | Pull and push mirrors: sync, scheduler, read-only guard, credentials                    |
| [docs/secret-scanning.md](./docs/secret-scanning.md)   | Secret patterns, alerts, push protection                                                |
| [docs/signed-commits.md](./docs/signed-commits.md)     | GPG/SSH signature verification, instance signing                                        |
| [docs/webhooks.md](./docs/webhooks.md)                 | Webhook events, HMAC signing, dispatch pattern                                          |
| [docs/cli.md](./docs/cli.md)                           | `cz` remote client: install, login, scopes per command                                  |
| [docs/api-reference.md](./docs/api-reference.md)       | Full API endpoint tables with auth levels                                               |

### Developing Cloudzilla

| Document                                           | Description                                                |
| -------------------------------------------------- | ---------------------------------------------------------- |
| [CONTRIBUTING.md](./CONTRIBUTING.md)               | Development setup, make targets, commits and pull requests |
| [CLAUDE.md](./CLAUDE.md)                           | Conventions, layering, adding a feature                    |
| [docs/architecture.md](./docs/architecture.md)     | Request flow, layers and project structure                 |
| [docs/dev-loop.md](./docs/dev-loop.md)             | `make dev` hot reload, disk-served assets                  |
| [docs/testing.md](./docs/testing.md)               | What CI runs, integration tests                            |
| [docs/htmx-patterns.md](./docs/htmx-patterns.md)   | Fragments, params, inheritance, errors, hx-on, toasts      |
| [mockups/README.md](./mockups/README.md)           | Standing HTML mocks of the shipped pages                   |
| [docs/roadmap/README.md](./docs/roadmap/README.md) | What ships in each release from v0.11.0, by stream         |

Each subsystem (git transport, code browser, merges, organizations, notifications, wikis, renames) has its own page in
[docs/](./docs/), listed in [CLAUDE.md](./CLAUDE.md#subsystem-docs).

## License

Cloudzilla is licensed under the [Business Source License 1.1](LICENSE). See the [LICENSE](LICENSE) file for the full
text, including the change date and additional use grants.
