# Roadmap, v0.11.0 onwards

Written 2026-12-24 at `bf5fce23` (v0.10.0). This page fixes the order and grouping of the work after v0.10.0; 1.0 waits
on a trigger, under [1.0](#10). Regrouped and renumbered 2026-12-25, after streams 01 and 02 merged. The streams from
v0.16.0 on were renumbered again on 2027-01-02, so older specs and commits can use other numbers for them. Each open
stream has one page under [streams/](./streams/), written so that a thread can take it with no other context. A stream's
first step is its own spec in `.scratch/`. This page is never the design. A finished stream keeps its row here and loses
its page, which stays in git history. Delete `docs/roadmap/` when the last stream is done or dropped.

## How to use this roadmap

- **Take a stream.** Pick a stream whose Status is not `wontfix`, whose `Blocked by` streams are all done, and whose
  release is the earliest still open. Streams in the same release can run in parallel, except where a stream's "Watch
  for" names a conflict. Status uses the triage roles in [issue-tracker](../agents/issue-tracker.md#triage-roles).
- **One stream, one PR.** One branch, one worktree, one PR, with a commit per ticket of the stream's own spec. The
  branch, worktree and PR title are on the stream's page. PR titles describe the change and carry no ticket numbers.
- **Spec first.** Write `.scratch/<date>-<slug>/spec.md` and its tickets before code, as
  [issue-tracker](../agents/issue-tracker.md) describes. A stream marked `needs-triage` needs a maintainer decision
  (grilling, go/no-go) before its spec is final.
- **Finish.** In the stream's PR, check its page's criteria, delete the page, and mark its row here `done (#PR)`.
  Otherwise change this page only when the plan changes.
- **Releases.** release-please keeps one release PR open. The maintainer merges it when the last stream of a release
  merges. A release can ship early, for example when a fix is needed.

## Parallel work

- **Migration numbers.** Take the next number when you write the migration, and check again after every merge of `main`:
  two open branches often claim the same number. The loser renumbers the file, its test and any path constant.
- **Shared files.** These change in almost every stream: `internal/router/router.go`, `internal/service/services.go`,
  `internal/store/stores.go`, `docs/api-reference.md`, `docs/configuration.md`, `CLAUDE.md`, `mockups/COVERAGE.md` and
  `mockups/index.html`. Merge `main` before opening the PR and again before merge; run `go build ./...` after each
  merge.
- **UI.** A page change updates its standing mock in `mockups/` in the same PR. Check light and dark at 1440, 820
  and 390.

## Releases and streams

Streams are numbered in release order. 38 to 41 are the exception: they joined v0.14.0 late and kept their numbers when
they were done. `pull_request_target` is in no stream: it hands fork pull requests the repository's secrets, so it needs
its own security review before anyone decides to build it.

| Release         | Theme                                | Stream                                         | Branch                          | Features                                                                                | Blocked by |
| --------------- | ------------------------------------ | ---------------------------------------------- | ------------------------------- | --------------------------------------------------------------------------------------- | ---------- |
| v0.11.0         | CI                                   | 01, done (#481)                                | `feat/ci-triggers`              | `schedule`, `workflow_dispatch` inputs, `paths` filters                                 | —          |
|                 |                                      | 02, done (#483)                                | `feat/ci-job-model`             | `services`, `outputs`, `defaults`, `permissions`, cache                                 | —          |
|                 |                                      | 03, done (#487)                                | `feat/ci-uses`                  | `uses:` actions and reusable workflows                                                  | —          |
|                 |                                      | 04, done (#486)                                | `feat/ci-environments`          | Environments: protection, approvals, deploy history                                     | 02         |
| v0.12.0         | API, migration and CLI               | 05, done (#489)                                | `tech/api-versioning`           | `/api/v1`, compatibility and deprecation ADR                                            | —          |
|                 |                                      | 06, done (#492)                                | `feat/import-metadata`          | Import issues, PRs, wikis, releases from GitHub and GitLab                              | —          |
|                 |                                      | 07, done (#495)                                | `feat/cz-parity`                | `cz` runs, dispatch, releases, `pr checkout`                                            | 01, 05     |
| v0.13.0         | Identity, trust and admin            | 08, done (#508)                                | `feat/passkeys`                 | WebAuthn passkeys                                                                       | —          |
|                 |                                      | 09, done (#506)                                | `feat/username-rename`          | Username rename with redirects                                                          | —          |
|                 |                                      | 10, done (#507)                                | `feat/repo-rules`               | Tag protection, push rules                                                              | —          |
|                 |                                      | 11, done (#514)                                | `feat/sso-provisioning`         | SCIM, SAML group mapping                                                                | —          |
|                 |                                      | 12, done (#512)                                | `feat/admin-repos-orgs`         | Admin repo and org pages, audit log API                                                 | —          |
| v0.14.0         | Private work and code navigation     | 13, done (#520)                                | `feat/private-refs`             | Invite-only branches, Stacks and PRs in any repository                                  | —          |
|                 |                                      | 14, done (#522)                                | `feat/code-navigation`          | Go to definition, find references, in code and PR diffs                                 | 13         |
|                 |                                      | 38, done (#521)                                | `feat/pull-request-access`      | Who can open pull requests and issues, discuss and comment; approved contributors; bans | 13         |
|                 |                                      | 39, done (#526)                                | `feat/delete-conversations`     | Delete issues, pull requests and discussions for good; authors can ask                  | 38         |
|                 |                                      | 40, done (#528)                                | `feat/file-outline`             | Outline of the open file, full window width                                             | 14         |
|                 |                                      | 41, done (#529)                                | `feat/symbol-search`            | Find functions and types in a repository by part of their name                          | 14         |
| v0.15.0         | Code and merging                     | 15, done (#562)                                | `feat/commit-actions`           | Cherry-pick and revert                                                                  | —          |
|                 |                                      | 16, done (#563)                                | `feat/git-metadata`             | Git notes, `.gitattributes` / linguist                                                  | —          |
|                 |                                      | 17, done (#569)                                | `feat/merge-queue`              | Merge queue                                                                             | 01         |
|                 |                                      | 18, done (#559)                                | `feat/diff-context`             | Expand context; PR diff controls on commit and compare diffs                            | —          |
|                 |                                      | 19, done (#564)                                | `feat/fork-maintainer-push`     | Maintainers push to fork PR branches                                                    | —          |
| v0.16.0         | Planning, rendering and integrations | [20](./streams/20-issue-hierarchy.md)          | `feat/issue-hierarchy`          | Sub-issues, dependencies                                                                | —          |
|                 |                                      | [21](./streams/21-issue-planning-fields.md)    | `feat/issue-planning-fields`    | Time tracking, weights, types                                                           | —          |
|                 |                                      | [22](./streams/22-rich-rendering.md)           | `feat/rich-rendering`           | Jupyter, CSV/TSV, KaTeX                                                                 | —          |
|                 |                                      | [23](./streams/23-image-diffs.md)              | `feat/image-diffs`              | Side-by-side and swipe image diffs                                                      | —          |
|                 |                                      | [24](./streams/24-chat-webhooks-feeds.md)      | `feat/chat-webhooks-feeds`      | Slack, Discord, Mattermost formats; RSS/Atom feeds                                      | —          |
|                 |                                      | [25](./streams/25-shallow-clones.md)           | `feat/shallow-clones`           | `git clone --depth`; partial clones with `--filter`                                     | —          |
|                 |                                      | [26](./streams/26-repo-everyday-tools.md)      | `feat/repo-everyday-tools`      | Rename a branch; generated release notes; CI status badges                              | —          |
|                 |                                      | [27](./streams/27-issue-forms.md)              | `feat/issue-forms`              | YAML issue forms; move an issue to another repository                                   | 20, 21     |
| v0.17.0         | Security and supply chain            | [28](./streams/28-actions-compat.md)           | `feat/actions-compat`           | Node actions, `GITHUB_ENV`, `GITHUB_STEP_SUMMARY`, `continue-on-error`                  | —          |
|                 |                                      | [29](./streams/29-code-scanning.md)            | `feat/code-scanning`            | SARIF upload and alerts                                                                 | 02         |
|                 |                                      | [30](./streams/30-dependency-updates.md)       | `feat/dependency-updates`       | Dependency update PRs                                                                   | 01         |
|                 |                                      | [31](./streams/31-security-advisories.md)      | `feat/security-advisories`      | `SECURITY.md` policy, private vulnerability reports, published advisories               | —          |
|                 |                                      | [32](./streams/32-code-quality.md)             | `feat/code-quality`             | Test coverage and quality results from CI                                               | 29         |
|                 |                                      | [33](./streams/33-org-rules.md)                | `feat/org-rules`                | Organization-wide branch and push rules; tokens limited to repositories                 | —          |
| v0.18.0         | Packages, LFS and cloud sign-in      | [34](./streams/34-lfs-transfers.md)            | `feat/lfs-transfers`            | Locking, SSH transfer, presigned transfers                                              | —          |
|                 |                                      | [35](./streams/35-registry-npm-pypi.md)        | `feat/registry-npm-pypi`        | npm, PyPI, retention policies                                                           | —          |
|                 |                                      | [36](./streams/36-registry-jvm-rust-dotnet.md) | `feat/registry-jvm-rust-dotnet` | Maven, Cargo, NuGet, Helm                                                               | 35         |
|                 |                                      | [37](./streams/37-ci-oidc.md)                  | `feat/ci-oidc`                  | OIDC: Jobs sign in to AWS, Google Cloud or Azure with no stored key                     | 28         |
| v0.19.0         | Pages and web IDE                    | [42](./streams/42-pages.md)                    | `feat/pages`                    | Pages hosting                                                                           | —          |
|                 |                                      | [43](./streams/43-web-ide.md)                  | `feat/web-ide`                  | Web IDE                                                                                 | 14         |
| v0.20.0         | AI and MCP                           | [44](./streams/44-mcp-server.md)               | `feat/mcp-server`               | MCP server: repos, issues, PRs, CI for agents (experimental)                            | 05, 13     |
|                 |                                      | [45](./streams/45-ai-assist.md)                | `feat/ai-assist`                | PR summaries, review suggestions, issue triage                                          | 44         |
| Later           | Large builds                         | [46](./streams/46-reply-by-email.md)           | `feat/reply-by-email`           | Reply by email                                                                          | —          |
|                 |                                      | [47](./streams/47-i18n.md)                     | `feat/i18n`                     | Translated UI                                                                           | —          |
|                 |                                      | [48](./streams/48-federation.md)               | `feat/federation`               | ForgeFed federation                                                                     | —          |
|                 |                                      | [49](./streams/49-main-symbol-search.md)       | `feat/main-symbol-search`       | Symbols in the main search, across repositories                                         | 41         |
| 1.0 (triggered) | Stabilise                            | [50](./streams/50-v1-stabilise.md)             | `tech/v1-stabilise`             | Upgrade tests, security pass, login step-up, API freeze, `Release-As: 1.0.0`            | —          |

## Order

- **Code and merging (v0.15.0)** once push rules (10) and private branches exist, since the merge queue and pushes to
  fork branches must respect both.
- **Planning, rendering and integrations (v0.16.0)** are independent of the releases around them. 20 and 21 both change
  the issue pages, so agree who goes first. 27 changes them too and goes after both. The rest run in parallel. If this
  release gets too big, 27 is the first to move to a later one.
- **Security and supply chain (v0.17.0)**: 28 goes first, because many scanners for 29 are distributed as Actions. 29
  and 30 run on the CI triggers and token from v0.11.0. 31 uses the private branches from v0.14.0. 32 comes after 29. If
  32 would delay this release, it can move to a later one.
- **Packages, LFS and cloud sign-in (v0.18.0)**: 36 comes after 35. 37 needs the Node actions from 28.
- **Pages and web IDE (v0.19.0)** after CI artifacts and code navigation, which they build on.
- **AI and MCP at v0.20.0**, a round number for a significant addition, on a complete forge: the tools cover private
  branches, the merge queue, planning and packages from their first version. MCP before AI assist: the assistant reaches
  the forge through the same scoped tools an outside agent gets. Both are labelled experimental. MCP needs only 05 and
  13, so it can move forward if wanted sooner.
- Every L stream starts with a grilling pass and a spec before code.

## 1.0

1.0 is a promise to the people running Cloudzilla, and nobody runs it yet, so there is no 1.0 release on the schedule.
[Stream 50](./streams/50-v1-stabilise.md) holds the checklist, triggered by the first of:

- an instance, ours or anyone's, holding real data that must survive upgrades;
- funding or new teammates, for whom stabilising is good onboarding work;
- a planned public launch.

Until then releases stay on 0.x, and a breaking change is allowed when the API versioning ADR (stream 05) says how it is
announced. Decide i18n's go/no-go before 1.0: every release adds strings to translate.

## Out of Scope

Implementing any stream here. Each stream writes its own spec.
