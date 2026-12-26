# 16. /api/v1 only gains, and a removal is announced two releases ahead

Status: accepted, 2026-12-25

## Context

The JSON API had no version, so a breaking change reached every client on the day the server was upgraded. Config keys
and Workflow keys have the same problem: an operator's file and a repository's committed Workflows are written against a
release, and nothing said how long they keep working. Installed `cz` binaries, scripts and Workflow files already call
the unversioned paths.

## Decision

**Where the API is.** The API is served under `/api/v1`. A request to an unversioned `/api/...` path is rewritten to its
`/api/v1` form before anything decides from the path, so the two are one route with one set of rules. The aliases stay
until 1.0, when stream 37 decides. The runner protocol (`/api/runner/`), SCIM (`/api/scim/v2`) and the registry (`/v2`)
are protocols of their own and keep their paths.

**What is covered.** The JSON requests and responses in the [API reference](../api-reference.md), the config keys in the
[configuration reference](../configuration.md), and the Workflow keys in the [CI docs](../ci.md). Routes under `/api`
that answer with HTML serve Cloudzilla's own pages and may change in any release. So may the wording of an error.

**What may change within `/api/v1`.** A new route, a new optional request field, a new response field, a new value in a
field, a looser limit. Clients ignore fields and values they do not know. Everything else is breaking: removing or
renaming a route or field, changing its type, meaning, default or status code, requiring a new request field, or
refusing input that was accepted. The same line is drawn for config and Workflow keys: a new key is additive; removing
or renaming one, or changing its default or meaning, is breaking.

**How something goes away.**

1. Its replacement ships in the same release or an earlier one.
2. The release that deprecates it says so in the changelog and the docs, and the product says so where it is used: an
   API route sends a `Deprecation` header, a config key logs a warning at startup, a Workflow key puts a warning on its
   Run.
3. It keeps working for two minor releases, the deprecating one included. Deprecated in v0.13.0, it still works in
   v0.14.0 and may go in v0.15.0.

From 1.0, removing or changing something in the API also waits for `/api/v2`, and a config or Workflow key for the next
major release.

**Exception.** A security fix may break any of this without notice. Its release notes say what broke.

## Considered options

- **Registering every route under both prefixes** would have made token scopes, the Workflow token's table, CSRF, body
  limits and rate limits each learn two forms. One missed rule opens or closes a route on one side only.
- **Redirecting the old paths** breaks clients that do not follow redirects, `cz` among them, and those that drop the
  body of a redirected `POST`.
- **A version in a header** is easy to leave out and invisible in a log or a pasted URL.
- **One release of notice** is less to maintain, but an operator who skips a release never sees the warning.

## Consequences

New routes go under `/api/v1`, and rules that match on a path know that form only. A signed request is verified against
the path the client sent, since that is what it signed. The access log shows that path too, so an operator can see who
still uses the old ones. A new `cz` needs a server from v0.12.0 on and says so against an older one.

The unversioned aliases are not deprecated yet, so they send no `Deprecation` header. The warnings in step 2 are built
with the first thing that needs them.
