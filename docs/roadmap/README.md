# Roadmap, v0.11.0 onwards

Written 2026-12-24 at `bf5fce23` (v0.10.0). This page fixes the order and grouping of the work after v0.10.0; 1.0 waits
on a trigger, under [1.0](#10). Regrouped and renumbered 2026-12-25, after streams 01 and 02 merged. Each stream has one
page under [streams/](./streams/), written so that a thread can take it with no other context. A stream's first step is
its own spec in `.scratch/`. This page is never the design. Delete `docs/roadmap/` when the last stream is `done` or
dropped.

## Problem Statement

The 2026-12-11 next-steps streams have shipped, and the desktop 9.5 programme is down to its re-score ticket. What
GitHub, GitLab, Gitea and Forgejo offer that Cloudzilla does not was never listed in one place, and three themes came
from the maintainer directly: private branches and pull requests, AI and MCP integration, and code navigation. Without
an agreed order, parallel threads would pick overlapping work and collide on the same files.

## How to use this roadmap

- **Take a stream.** Pick a stream whose Status is not `done` or `wontfix`, whose `Blocked by` streams are all `done`,
  and whose release is the earliest still open. Streams in the same release can run in parallel, except where a stream's
  "Watch for" names a conflict. Status uses the triage roles in [triage-labels](../agents/triage-labels.md).
- **One stream, one PR.** One branch, one worktree, one PR, with a commit per ticket of the stream's own spec. The
  branch, worktree and PR title are on the stream's page. PR titles describe the change and carry no ticket numbers.
- **Spec first.** Write `.scratch/<date>-<slug>/spec.md` and its tickets before code, as
  [issue-tracker](../agents/issue-tracker.md) describes. A stream marked `needs-triage` needs a maintainer decision
  (grilling, go/no-go) before its spec is final.
- **Finish.** In the stream's PR, tick its page's criteria and set its Status to `done`. Change this page only when the
  plan changes: a stream's page records progress, this page records the plan.
- **Releases.** release-please keeps one release PR open. The maintainer merges it when the last stream of a release
  merges. A release can ship early, for example when a fix is needed.

## Parallel work

- **Migration numbers.** Take the next number when you write the migration, and check again after every merge of `main`:
  two open branches often claim the same number. The loser renumbers the file, its test and any path constant.
- **Shared files.** These change in almost every stream: `internal/router/router.go`, `internal/service/services.go`,
  `internal/store/stores.go`, `docs/api-reference.md`, `docs/configuration.md`, the CLAUDE.md subsystem-doc list,
  `mockups/COVERAGE.md` and `mockups/index.html`. Merge `main` before opening the PR and again before merge; run
  `go build ./...` after each merge.
- **Same-subsystem pairs.** These streams edit the same core files, so run them one after the other, or agree who goes
  first:
  - 01 and 02: `internal/ci/workflow/workflow.go`, `workflow_run_create.go`, `docs/ci.md`.
  - 03 and 04: the runner and the job spec. 04 goes first, while 03's security questions are settled.
  - 13 and every stream that adds a read path (14, 31, 32, 33): 13 changes what "can read" means for a ref.
  - 05 and every stream that adds a JSON route: 05 also moves the routes v0.11.0 added, and after it new routes go under
    `/api/v1`.
- **UI.** A page change updates its standing mock in `mockups/` in the same PR. Check light and dark at 1440, 820
  and 390.

## Gaps

Evidence is a doc's "not supported" section where one exists. "grep" means a search of `internal/` and `cmd/` found no
code for the feature, which is strong evidence but not proof. Effort: S ≤ 1 day, M a few days, L a week or more.

| Group                    | Feature                                                 | Who has it                                                                     | Evidence                                      | Effort |
| ------------------------ | ------------------------------------------------------- | ------------------------------------------------------------------------------ | --------------------------------------------- | ------ |
| CI/CD                    | `uses:` (reusable actions and workflows)                | GitHub, Forgejo, GitLab include                                                | `docs/ci.md` Not supported                    | L      |
|                          | `schedule`                                              | GitHub, GitLab, Forgejo                                                        | `docs/ci.md` Not supported                    | M      |
|                          | `services`                                              | GitHub, GitLab                                                                 | `docs/ci.md` Not supported                    | M      |
|                          | `workflow_dispatch` inputs                              | GitHub, Forgejo                                                                | `docs/ci.md` Not supported                    | S      |
|                          | `paths` filters                                         | GitHub, GitLab `rules:changes`                                                 | `docs/ci.md` Not supported                    | S      |
|                          | Job `outputs`, `defaults`, `permissions`                | GitHub                                                                         | `docs/ci.md` Not supported                    | M      |
|                          | `pull_request_target`                                   | GitHub                                                                         | `docs/ci.md` Not supported                    | —      |
|                          | Deployment environments                                 | GitHub, GitLab                                                                 | `environment` rejected                        | L      |
|                          | Dependency cache                                        | GitHub, GitLab                                                                 | grep                                          | M      |
| Migration                | Import issues, PRs, wikis and releases                  | Gitea, Forgejo, GitLab                                                         | `docs/repo-import.md`                         | L      |
| Private branches and PRs | Branches, Stacks and PRs only invited people can see    | Gerrit (ref read ACLs); GitHub only via temporary private forks for advisories | grep                                          | L      |
| Code navigation          | Go to definition, find references, in code and PR diffs | GitHub, GitLab (with SCIP/LSIF), Sourcegraph                                   | grep                                          | L      |
| AI and MCP               | MCP server for agents                                   | GitHub (MCP server), GitLab (MCP)                                              | grep                                          | M      |
|                          | AI assist: PR summaries, review, issue triage           | GitHub Copilot, GitLab Duo                                                     | grep                                          | L      |
| Code and merging         | Merge queue                                             | GitHub, GitLab merge trains                                                    | grep                                          | L      |
|                          | Cherry-pick and revert buttons                          | GitHub, GitLab                                                                 | grep                                          | M      |
|                          | Tag protection                                          | GitHub, GitLab, Gitea                                                          | grep                                          | S      |
|                          | Push rules (file size, protected paths)                 | GitLab, GitHub rulesets                                                        | grep                                          | M      |
|                          | Git notes                                               | GitLab, Gitea                                                                  | grep                                          | S      |
|                          | `.gitattributes` / linguist overrides                   | GitHub, GitLab                                                                 | grep                                          | S      |
| Rendering                | Jupyter notebooks                                       | GitHub, GitLab, Gitea                                                          | grep                                          | M      |
|                          | CSV/TSV tables                                          | GitHub, GitLab, Gitea                                                          | grep                                          | S      |
|                          | KaTeX math                                              | GitHub, GitLab, Gitea                                                          | grep (Mermaid renders)                        | S      |
|                          | Image diffs                                             | GitHub, GitLab, Gitea                                                          | grep                                          | M      |
| Issues and planning      | Sub-issues                                              | GitHub, GitLab                                                                 | grep                                          | M      |
|                          | Issue dependencies                                      | GitHub, GitLab, Forgejo                                                        | grep                                          | M      |
|                          | Time tracking                                           | GitLab, Gitea, Forgejo                                                         | grep                                          | M      |
|                          | Issue weights and types                                 | GitLab, GitHub                                                                 | grep                                          | S–M    |
| Git LFS                  | File locking                                            | GitHub, GitLab, Gitea                                                          | `docs/git-lfs.md` Not implemented             | M      |
|                          | `git-lfs-transfer` over SSH                             | Gitea, Forgejo                                                                 | `docs/git-lfs.md` Not implemented             | M      |
|                          | Presigned transfers                                     | GitHub, GitLab                                                                 | `docs/git-lfs.md` Not implemented             | M      |
| Packages                 | npm, Maven, PyPI, Cargo, NuGet, Helm                    | GitHub, GitLab, Gitea                                                          | `docs/package-registry.md` Not implemented    | L      |
|                          | Retention policies                                      | GitHub, GitLab                                                                 | `docs/package-registry.md` Not implemented    | M      |
| Security                 | Dependency update PRs                                   | GitHub, GitLab                                                                 | grep                                          | L      |
|                          | Code scanning (SARIF)                                   | GitHub, GitLab                                                                 | grep                                          | M      |
|                          | Passkeys (WebAuthn)                                     | all four                                                                       | grep (TOTP only)                              | L      |
| Accounts and identity    | Username rename                                         | GitHub, GitLab, Gitea                                                          | `settings.templ` "Usernames can't be changed" | L      |
|                          | SCIM provisioning                                       | GitHub Enterprise, GitLab                                                      | grep                                          | M      |
|                          | SAML group mapping                                      | GitHub, GitLab                                                                 | `docs/sso.md`                                 | M      |
| Integrations             | Slack, Discord, Mattermost webhook formats              | GitLab, Gitea, Forgejo                                                         | grep                                          | S      |
|                          | RSS/Atom feeds                                          | GitLab, Gitea, Forgejo                                                         | grep                                          | S      |
|                          | Reply by email                                          | GitHub, GitLab, Gitea                                                          | grep                                          | L      |
| API and tooling          | Versioned JSON API                                      | GitHub, GitLab, Gitea                                                          | `docs/api-reference.md` has no version        | S      |
|                          | `cz` runs, dispatch, releases, `pr checkout`            | GitHub `gh`, GitLab `glab`, Gitea `tea`                                        | `docs/cli.md`                                 | M      |
|                          | Admin repo and org pages, audit log API                 | GitHub, GitLab, Gitea                                                          | grep                                          | M      |
| Code review              | Expand diff context; PR diff controls on commit diffs   | GitHub, GitLab                                                                 | grep                                          | M      |
|                          | Maintainers push to fork PR branches                    | GitHub, GitLab, Gitea                                                          | cross-repo PR spec, Out of scope              | L      |
| Large builds             | Pages, web IDE, i18n, federation                        | various                                                                        | grep                                          | L each |

## Releases and streams

Streams are numbered in release order. `pull_request_target` is in no stream: it hands fork pull requests the
repository's secrets, so it needs its own security review before anyone decides to build it.

| Release         | Theme                                | Stream                                         | Branch                          | Features                                                                                | Blocked by |
| --------------- | ------------------------------------ | ---------------------------------------------- | ------------------------------- | --------------------------------------------------------------------------------------- | ---------- |
| v0.11.0         | CI                                   | [01](./streams/01-ci-triggers.md)              | `feat/ci-triggers`              | `schedule`, `workflow_dispatch` inputs, `paths` filters                                 | —          |
|                 |                                      | [02](./streams/02-ci-job-model.md)             | `feat/ci-job-model`             | `services`, `outputs`, `defaults`, `permissions`, cache                                 | —          |
|                 |                                      | [03](./streams/03-ci-uses.md)                  | `feat/ci-uses`                  | `uses:` actions and reusable workflows                                                  | —          |
|                 |                                      | [04](./streams/04-ci-environments.md)          | `feat/ci-environments`          | Environments: protection, approvals, deploy history                                     | 02         |
| v0.12.0         | API, migration and CLI               | [05](./streams/05-api-versioning.md)           | `tech/api-versioning`           | `/api/v1`, compatibility and deprecation ADR                                            | —          |
|                 |                                      | [06](./streams/06-import-metadata.md)          | `feat/import-metadata`          | Import issues, PRs, wikis, releases from GitHub and GitLab                              | —          |
|                 |                                      | [07](./streams/07-cz-parity.md)                | `feat/cz-parity`                | `cz` runs, dispatch, releases, `pr checkout`                                            | 01, 05     |
| v0.13.0         | Identity, trust and admin            | [08](./streams/08-passkeys.md)                 | `feat/passkeys`                 | WebAuthn passkeys                                                                       | —          |
|                 |                                      | [09](./streams/09-username-rename.md)          | `feat/username-rename`          | Username rename with redirects                                                          | —          |
|                 |                                      | [10](./streams/10-repo-rules.md)               | `feat/repo-rules`               | Tag protection, push rules                                                              | —          |
|                 |                                      | [11](./streams/11-sso-provisioning.md)         | `feat/sso-provisioning`         | SCIM, SAML group mapping                                                                | —          |
|                 |                                      | [12](./streams/12-admin-repos-orgs.md)         | `feat/admin-repos-orgs`         | Admin repo and org pages, audit log API                                                 | —          |
| v0.14.0         | Private work and code navigation     | [13](./streams/13-private-refs.md)             | `feat/private-refs`             | Invite-only branches, Stacks and PRs in any repository                                  | —          |
|                 |                                      | [14](./streams/14-code-navigation.md)          | `feat/code-navigation`          | Go to definition, find references, in code and PR diffs                                 | 13         |
|                 |                                      | [38](./streams/38-pull-request-access.md)      | `feat/pull-request-access`      | Who can open pull requests and issues, discuss and comment; approved contributors; bans | 13         |
|                 |                                      | [39](./streams/39-delete-conversations.md)     | `feat/delete-conversations`     | Delete issues, pull requests and discussions for good; authors can ask                  | 38         |
|                 |                                      | [40](./streams/40-file-outline.md)             | `feat/file-outline`             | Outline of the open file, full window width                                             | 14         |
|                 |                                      | [41](./streams/41-symbol-search.md)            | `feat/symbol-search`            | Find functions and types in a repository by part of their name                          | 14         |
| v0.15.0         | Code and merging                     | [15](./streams/15-commit-actions.md)           | `feat/commit-actions`           | Cherry-pick and revert                                                                  | —          |
|                 |                                      | [16](./streams/16-git-metadata.md)             | `feat/git-metadata`             | Git notes, `.gitattributes` / linguist                                                  | —          |
|                 |                                      | [17](./streams/17-merge-queue.md)              | `feat/merge-queue`              | Merge queue                                                                             | 01         |
|                 |                                      | [18](./streams/18-diff-context.md)             | `feat/diff-context`             | Expand context; PR diff controls on commit and compare diffs                            | —          |
|                 |                                      | [19](./streams/19-fork-maintainer-push.md)     | `feat/fork-maintainer-push`     | Maintainers push to fork PR branches                                                    | —          |
| v0.16.0         | Planning, rendering and integrations | [20](./streams/20-issue-hierarchy.md)          | `feat/issue-hierarchy`          | Sub-issues, dependencies                                                                | —          |
|                 |                                      | [21](./streams/21-issue-planning-fields.md)    | `feat/issue-planning-fields`    | Time tracking, weights, types                                                           | —          |
|                 |                                      | [22](./streams/22-rich-rendering.md)           | `feat/rich-rendering`           | Jupyter, CSV/TSV, KaTeX                                                                 | —          |
|                 |                                      | [23](./streams/23-image-diffs.md)              | `feat/image-diffs`              | Side-by-side and swipe image diffs                                                      | —          |
|                 |                                      | [24](./streams/24-chat-webhooks-feeds.md)      | `feat/chat-webhooks-feeds`      | Slack, Discord, Mattermost formats; RSS/Atom feeds                                      | —          |
| v0.17.0         | Supply chain                         | [25](./streams/25-code-scanning.md)            | `feat/code-scanning`            | SARIF upload and alerts                                                                 | 02         |
|                 |                                      | [26](./streams/26-dependency-updates.md)       | `feat/dependency-updates`       | Dependency update PRs                                                                   | 01         |
| v0.18.0         | Packages and LFS                     | [27](./streams/27-lfs-transfers.md)            | `feat/lfs-transfers`            | Locking, SSH transfer, presigned transfers                                              | —          |
|                 |                                      | [28](./streams/28-registry-npm-pypi.md)        | `feat/registry-npm-pypi`        | npm, PyPI, retention policies                                                           | —          |
|                 |                                      | [29](./streams/29-registry-jvm-rust-dotnet.md) | `feat/registry-jvm-rust-dotnet` | Maven, Cargo, NuGet, Helm                                                               | 28         |
| v0.19.0         | Pages and web IDE                    | [30](./streams/30-pages.md)                    | `feat/pages`                    | Pages hosting                                                                           | —          |
|                 |                                      | [31](./streams/31-web-ide.md)                  | `feat/web-ide`                  | Web IDE                                                                                 | 14         |
| v0.20.0         | AI and MCP                           | [32](./streams/32-mcp-server.md)               | `feat/mcp-server`               | MCP server: repos, issues, PRs, CI for agents (experimental)                            | 05, 13     |
|                 |                                      | [33](./streams/33-ai-assist.md)                | `feat/ai-assist`                | PR summaries, review suggestions, issue triage                                          | 32         |
| Later           | Large builds                         | [34](./streams/34-reply-by-email.md)           | `feat/reply-by-email`           | Reply by email                                                                          | —          |
|                 |                                      | [35](./streams/35-i18n.md)                     | `feat/i18n`                     | Translated UI                                                                           | —          |
|                 |                                      | [36](./streams/36-federation.md)               | `feat/federation`               | ForgeFed federation                                                                     | —          |
|                 |                                      | [42](./streams/42-main-symbol-search.md)       | `feat/main-symbol-search`       | Symbols in the main search, across repositories                                         | 41         |
| 1.0 (triggered) | Stabilise                            | [37](./streams/37-v1-stabilise.md)             | `tech/v1-stabilise`             | Upgrade tests, security pass, login step-up, API freeze, `Release-As: 1.0.0`            | —          |

## Order

- **CI first (v0.11.0).** All the CI work ships together: when Runs start, what a Job gets, `uses:` and environments. It
  only adds keys the parser used to reject, so no Workflow that parses today changes behaviour.
- **API versioning early (v0.12.0).** Moving to `/api/v1` is cheap while no outside client exists, and `cz` parity (07)
  builds on it. Import sits beside it: it makes trying Cloudzilla cheap for a project on GitHub or GitLab.
- **Identity, trust and admin (v0.13.0)** before anyone runs an instance with real accounts.
- **Private branches, then code navigation (v0.14.0).** Navigation respects ref-level read rules from its first version,
  and so does every read path added later.
- **Code and merging (v0.15.0)** once push rules (10) and private branches exist, since the merge queue and pushes to
  fork branches must respect both.
- **Planning, rendering and integrations (v0.16.0)** are independent of the releases around them. 20 and 21 both change
  the issue pages, so agree who goes first; the rest run in parallel.
- **Supply chain (v0.17.0)** runs on the CI triggers and token from v0.11.0.
- **Pages and web IDE (v0.19.0)** after CI artifacts and code navigation, which they build on.
- **AI and MCP at v0.20.0**, a round number for a significant addition, on a complete forge: the tools cover private
  branches, the merge queue, planning and packages from their first version. MCP before AI assist: the assistant reaches
  the forge through the same scoped tools an outside agent gets. Both are labelled experimental. MCP needs only 05 and
  13, so it can move forward if wanted sooner.
- Every L stream starts with a grilling pass and a spec before code.

## 1.0

1.0 is a promise to the people running Cloudzilla, and nobody runs it yet, so there is no 1.0 release on the schedule.
[Stream 37](./streams/37-v1-stabilise.md) holds the checklist, triggered by the first of:

- an instance, ours or anyone's, holding real data that must survive upgrades;
- funding or new teammates, for whom stabilising is good onboarding work;
- a planned public launch.

Until then releases stay on 0.x, and a breaking change is allowed when the API versioning ADR (stream 05) says how it is
announced. Decide i18n's go/no-go before 1.0: every release adds strings to translate.

## Out of Scope

Implementing any stream here. Each stream writes its own spec.
