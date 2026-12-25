# API versioning: serve the JSON API under /api/v1

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent

Stream 05 of v0.12.0 ([page](../../docs/roadmap/streams/05-api-versioning.md)). Docs to read first:
[api-reference](../../docs/api-reference.md), [cli](../../docs/cli.md), [access-control](../../docs/access-control.md),
[ADR 0013](../../docs/adr/0013-the-workflow-token-acts-as-a-bot-with-a-closed-permission-table.md).

| Branch                | Worktree                         | PR title                                      |
| --------------------- | -------------------------------- | --------------------------------------------- |
| `tech/api-versioning` | `.worktrees/tech+api-versioning` | `tech(api): serve the JSON API under /api/v1` |

## Problem Statement

- The JSON API has no version, so a breaking change has nowhere to go: every client gets it on the day the server is
  upgraded.
- Nothing says which changes are breaking, or how the removal of an API field, a config key or a Workflow key is
  announced.
- Every release adds routes, so the move costs more the longer it waits. Stream 07 builds new `cz` commands on the API.

## Solution

Routes are registered once, under `/api/v1`. A request for the old unversioned path is rewritten to its `/api/v1` form
before any code that decides something from the path, so both forms are one route with one set of rules. An ADR says what
may change within a version and how anything else is retired. `cz` and the docs use `/api/v1`.

## User Stories

1. As a script author, I want `/api/v1` to only gain fields and routes, so that a server upgrade does not break me.
2. As a script author on the old paths, I want them to work unchanged until 1.0.
3. As someone with an older `cz`, I want it to keep working against an upgraded server.
4. As someone with a newer `cz`, I want to be told that the server is too old, not that my repository is missing.
5. As an operator, I want installed runners, Docker clients and committed Workflow files to keep working.
6. As an operator, I want to see in the log who still calls the old paths.
7. As a security reviewer, I want no route reachable under one prefix that is refused under the other.
8. As a maintainer, I want one rule for retiring an API field, a config key or a Workflow key.

## Implementation Decisions

### One route table, one rewrite

- `router.go` registers the API at `/api/v1/...`. There is no second registration for the old paths.
- `middleware.APIAlias` turns `/api/<rest>` into `/api/v1/<rest>`, except `/api/v1/...` and `/api/runner/...`. It runs
  before rate limits, CSRF, the setup check, authentication and routing.
- It decides from the path chi routes on (`RawPath` when set), so an encoded segment cannot reach a route under one form
  and a rule under the other.
- It is an internal rewrite, not a redirect: `cz` does not follow redirects, and a redirect would drop some clients'
  request bodies.
- Rejected: registering every route under both prefixes. Each path rule would then have to know both, and a missed one
  opens or closes a route on one side only. It would also double the per-IP login and device-code budgets.

### What matches on a path

| Code                                                         | Change                                                                   |
| ------------------------------------------------------------ | ------------------------------------------------------------------------ |
| Token scopes and targets (`scope.go`)                        | Match `/api/v1` only                                                     |
| Workflow token table (`workflow_token.go`)                   | Match `/api/v1` only; the permission table itself does not change        |
| CSRF exemptions: device login, generic packages (`csrf.go`)  | Match `/api/v1` only; `/api/runner/` as it is                            |
| Body limits: release assets, generic uploads                 | Match `/api/v1` only                                                     |
| Rate limits                                                  | Same buckets; Basic PATs on generic packages match `/api/v1`             |
| Renamed repositories (`repo_alias.go`)                       | Match `/api/v1`, and redirect to `/api/v1`                               |
| Setup check (`setup.go`)                                     | No change: it allows no API route                                        |
| Signed requests (`auth.go`)                                  | **Verify the path as the client sent it**, since that is what was signed |
| Access log                                                   | Logs the path as sent, which shows who still uses the old paths          |
| Metrics                                                      | The `route` label becomes `/api/v1/...` for both forms                   |

### What keeps its path

- `/api/runner/*` and `/v2`. `/api/v1/runner/*` does not exist and answers `404`.
- Everything outside `/api`: git, LFS, `/oauth/*`, `/{owner}/{repo}/packages/generic/...`.

### Which routes the promise covers

Every route moves, but the compatibility rule covers the documented JSON requests and responses. Some routes under
`/api` answer htmx with HTML (`GET .../issues/{number}/title`). They serve Cloudzilla's own pages, and may change in any
release.

### The aliases

They stay until 1.0, when stream 37 decides. Until then they send no `Deprecation` header, because nothing has been
decided to announce. The docs name them once and use `/api/v1` everywhere else.

### `cz`

- Every request of an older `cz` goes through the alias. Page links (`Link: rel="next"`) come back under `/api/v1`,
  which it follows because it takes any path on the same host.
- `cz api` sends the path it is given, unchanged.
- Against an older server, `cz` says that the server has no `/api/v1` and must be upgraded to v0.12.0, and exits non-zero
  ([decision 1](#decisions-maintainer-2026-12-25)). It tells by asking for `/api/v1/user`, which answers `401` or `200` on
  a server that has it and `404` on one that does not. It asks only after a failure.

### The web UI

Templates, the Go code that builds their URLs and the two scripts call `/api/v1`
([decision 2](#decisions-maintainer-2026-12-25)), and so do the URLs people copy from a page. A page that is open during
the upgrade keeps working through the rewrite.

### The ADR

ADR 0016 holds the compatibility rule and the deprecation policy.

- **Allowed within a version:** a new route, a new optional request field, a new response field, a new value in a field
  documented as open to more, a looser limit, better error text.
- **Breaking:** removing or renaming a field or route, changing a type, a meaning, a default or a status code, requiring
  a new request field, refusing input that was accepted.
- **Exception:** a security fix may break without notice. The release notes say so.
- **Retiring something:** the replacement ships first or in the same release. The changelog, the docs and the product
  itself say it is deprecated: an API route sends a `Deprecation` header, a config key logs a warning at startup, a
  Workflow key puts a warning on its Run. It keeps working for the notice period ([decision 3](#decisions-maintainer-2026-12-25)).
- After 1.0, an API removal waits for `/api/v2`, and a config or Workflow key's removal waits for the next major.

The warnings are policy, and are built with the first thing that needs them.

## Decisions (maintainer, 2026-12-25)

1. **A new `cz` against an older server stops with a clear error**, with no retry on the old path. Without it, `cz issue
   list` would report the same `404` as for a missing repository, and `cz auth login` a CSRF error.
2. **The web UI's own calls move too**, in their own commit, with a test that keeps unversioned ones out.
3. **The notice period on 0.x is two minor releases.** Deprecated in v0.13.0, it still works in v0.14.0 and may go in
   v0.15.0.

## Testing Decisions

- Walk every `/api/v1` route and send the same request under both prefixes, with no credential, a session, PATs of
  different scopes and targets, and a Workflow token. Status and body must be equal.
- The scope, CSRF, body limit and rate limit tables run under both prefixes.
- The only route left directly under `/api` is the runner's.
- A signed request verifies on either path, and fails when signed for one and sent to the other.
- Encoded prefixes (`/api/%761/...`, `/api%2Fv1/...`) reach no route.
- The previous `cz` binary runs against the new server, and the new one against the previous server.

## Out of Scope

- `/api/v2`, an OpenAPI document, an endpoint that lists versions.
- Changing any request or response.
- Removing the aliases (stream 37). New `cz` commands (stream 07).
- Webhook payloads.
