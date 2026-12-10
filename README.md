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

- **Git hosting**: HTTP + SSH smart protocol, branch/tag management, code browser with blame, commit history and diffs,
  clone URLs
- **Pull requests**: fast-forward / merge / squash strategies, diff view, draft PRs, auto-merge, conflict detection
- **Code review**: PR reviews (approve/request changes), inline line comments, code review suggestions with one-click
  apply, CODEOWNERS auto-assign
- **Issues**: open/close workflow, labels, assignees, milestones, pinning, locking, private issues, issue templates
- **Organizations**: shared namespaces with owner/member roles, org profile pages, member management
- **Access control**: three-tier permissions (instance/org/repo), branch protection rules, deploy keys, personal access
  tokens
- **Authentication**: JWT cookies, Google OAuth, TOTP 2FA with recovery codes, LDAP/SAML SSO with LDAP group-to-role
  mapping, invitation system
- **Collaboration**: wikis, discussions, gists, profile READMEs, repository topics, stars, forks, reactions, @mentions,
  saved replies
- **Notifications**: in-app notifications with unread badge, email notifications (SMTP), watching/subscriptions
- **Webhooks**: push/issues/PR events, HMAC-SHA256 signing, retry with backoff, event filtering, delivery logs
- **Search**: a ⌘K palette for jumping to pages, repositories, issues, pull requests, people and files; full-text search
  across repos, issues, PRs and users (PostgreSQL tsvector + GIN); advanced code search
- **Project management**: Kanban boards, milestones with progress tracking, activity feed
- **Releases and packages**: releases with assets, download counts and a latest-release redirect; an OCI container
  registry and generic package files; Git LFS
- **CI**: built-in workflows in a GitHub Actions subset, run by `cz-runner` in containers, with secrets, fork approval
  and an Actions tab; results feed commit statuses and branch protection
- **Security**: GPG/SSH signed-commit verification and instance-signed server commits, secret scanning with push
  protection, an IP allowlist for HTTP and SSH
- **Infrastructure**: commit status API, audit log, OAuth apps, repository archive/templates, soft-delete/recovery,
  explore/trending, dependency graph
- **Repositories**: import from another Git host, pull mirrors with scheduled sync, edit, rename and delete files from
  the browser
- **Storage**: uploads, CI output, packages and LFS objects on local disk or S3-compatible storage (AWS S3, Cloudflare
  R2), with `cz-admin migrate-storage` to move from disk to S3
- **Admin**: first-run setup wizard, site settings, invitation management, user suspension, password-reset links,
  superadmin controls
- **Operations**: health and readiness probes, Prometheus metrics, backup and restore, per-user API rate limits and
  per-owner quotas
- **CLI**: `cz` remote client for repos, issues and PRs, and `cz-admin` for server-side operator commands

## Quick start

### Docker

```bash
make docker-build
make docker-run
docker exec -it cloudzilla-app-cloudzilla-1 /app/cz-admin migrate
```

Open <http://localhost:8080>; the first visit redirects to `/setup` to create the superadmin. Data persists in the
`cloudzilla_data` and `postgres_data` volumes. Set `CZ_AUTH_JWT_SECRET` in `docker-compose.yml` before exposing the
server. `make docker-down` stops and removes the containers. Production setup: [deployment](./docs/deployment.md).

### Local development

**Prerequisites:** Go 1.27+, and PostgreSQL 14+ or Docker.

```bash
go mod tidy
make setup-tailwind setup-templ setup-air   # one-time tools
docker compose up -d postgres               # or any PostgreSQL 14+ with a cloudzilla role and database
make migrate
make dev                                    # http://localhost:8080, reloads on save
```

The first visit redirects to `/setup`. For a populated instance instead, run `make seed` on the fresh database after
`make migrate` ([`cz-admin seed`](./docs/configuration.md#cz-admin-seed)). Every make target and the dev loop are in
[CONTRIBUTING](./CONTRIBUTING.md#development-setup).

## Documentation

| Document                                               | Description                                                 |
| ------------------------------------------------------ | ----------------------------------------------------------- |
| [docs/architecture.md](./docs/architecture.md)         | Request flow, layers and project structure                  |
| [CLAUDE.md](./CLAUDE.md)                               | Developer guide: conventions, layering, adding features     |
| [CONTRIBUTING.md](./CONTRIBUTING.md)                   | Development setup, make targets, commits and pull requests  |
| [docs/access-control.md](./docs/access-control.md)     | Permission model: instance, org, and repo levels            |
| [docs/api-reference.md](./docs/api-reference.md)       | Full API endpoint tables with auth levels                   |
| [docs/ci.md](./docs/ci.md)                             | Workflows, runs, `cz-runner`, secrets, fork approval        |
| [docs/cli.md](./docs/cli.md)                           | `cz` remote client: install, login, scopes per command      |
| [docs/code-browser.md](./docs/code-browser.md)         | Code browser URL patterns, CodeService API, ref resolution  |
| [docs/configuration.md](./docs/configuration.md)       | Config reference, env vars, CLI, production deployment      |
| [docs/deployment.md](./docs/deployment.md)             | Docker quick start, env var overrides                       |
| [docs/dev-loop.md](./docs/dev-loop.md)                 | `make dev` hot reload, disk-served assets                   |
| [docs/git-lfs.md](./docs/git-lfs.md)                   | Git LFS: Batch API, linking, quotas, sweep                  |
| [docs/git-transport.md](./docs/git-transport.md)       | HTTP smart protocol, SSH auth, permission rules             |
| [docs/htmx-patterns.md](./docs/htmx-patterns.md)       | Fragments, params, inheritance, errors, hx-on, toasts       |
| [docs/notifications.md](./docs/notifications.md)       | Notification types, service API, extension pattern          |
| [docs/organizations.md](./docs/organizations.md)       | OrgService API, endpoints, role model                       |
| [docs/package-registry.md](./docs/package-registry.md) | OCI registry and generic packages, tokens, quotas, GC       |
| [docs/pr-merge.md](./docs/pr-merge.md)                 | Merge strategies, conflict detection, PRDiffResult          |
| [docs/repo-import.md](./docs/repo-import.md)           | Background clone jobs, SSRF guard, `import.*` config        |
| [docs/repo-mirrors.md](./docs/repo-mirrors.md)         | Pull mirrors: sync, scheduler, read-only guard, credentials |
| [docs/repo-rename.md](./docs/repo-rename.md)           | Repository rename, aliases and redirects                    |
| [docs/secret-scanning.md](./docs/secret-scanning.md)   | Secret patterns, alerts, push protection                    |
| [docs/signed-commits.md](./docs/signed-commits.md)     | GPG/SSH signature verification, instance signing            |
| [docs/sso.md](./docs/sso.md)                           | LDAP and SAML sign-in, group mapping, role sync             |
| [docs/storage.md](./docs/storage.md)                   | Local and S3 backends, object layout, moving to S3          |
| [docs/testing.md](./docs/testing.md)                   | What CI runs, integration tests                             |
| [docs/webhooks.md](./docs/webhooks.md)                 | Webhook events, HMAC signing, dispatch pattern              |
| [docs/wiki.md](./docs/wiki.md)                         | Wiki repositories, slugs, permissions, quota                |
| [mockups/README.md](./mockups/README.md)               | Standing HTML mocks of the shipped pages                    |

## License

Cloudzilla is licensed under the [Business Source License 1.1](LICENSE). See the [LICENSE](LICENSE) file for the full
text, including the change date and additional use grants.
