# 01 — Should a target-limited token be able to create repositories?

Created: 2026-12-10
Category: enhancement
Status: needs-triage

## Question

A personal access token can be limited to targets: repositories (`owner/repo`) and organizations (`org`). Should such a
token be able to create repositories at all, and if so, where?

This is a design choice, not a vulnerability: no route found lets a token create outside its owner's own account or an
organization among its targets.

## Current behaviour

Read from the code, not tested.

Only `repo:admin` tokens can have targets, and every `repo:admin` token has at least one
(`AccessTokenService.Check`). `repo:admin` alone doesn't admit creation: the routes below need `repo:write`, so this
concerns tokens that hold both. Requests from such a token are signed.

`middleware.TargetAllows` only checks what the path names. A path naming neither a repository nor an organization is
left to scopes.

| Route                          | Creates in                  | What targets do                                                          |
| ------------------------------ | --------------------------- | ------------------------------------------------------------------------ |
| `POST /api/repos`              | caller's account            | nothing                                                                  |
| `POST /api/repos/from-template` | caller's account           | nothing; `CreateFromTemplate` refuses private templates                  |
| `POST /api/orgs/{org}/repos`   | `{org}`                     | `{org}` must be an organization target                                   |
| `POST …/{owner}/{repo}/fork`   | caller's account or an org  | source must be covered; an org destination must be a target (`tokenMayForkInto`) |
| `POST /api/imports`            | caller's account or an org  | not reachable: no scope admits it (`acceptedScopes` returns nil)         |

`docs/access-control.md` documents the fork behaviour (own account always passes) and that targets limit requests which
name a repository or organization. `docs/api-reference.md` says a `repo:admin` token "works only on its targets", which
a reader could take to rule out creation.

## Why it might matter

- Someone limiting a token to `me/website` may not expect it to add repositories to their account, using their quota,
  public ones included.
- The token usually can't reach what it just created: a new repository in the caller's account matches no organization
  target, and matches a repository target only if one already carries that exact name.

## Options

1. **Keep it.** Targets limit access to existing repositories and organizations; creating is governed by scopes. Make
   `docs/api-reference.md` say so.
2. **Create only inside targets.** Allow organization-target destinations; refuse creation in the caller's account for
   `POST /api/repos`, `from-template` and fork. This changes the documented fork behaviour.
3. **Refuse all creation** for target-limited tokens, organization targets included. Simplest to explain, but an
   organization target otherwise covers repositories added later.

For 2 or 3, `TargetAllows` could refuse `POST /api/repos` and `from-template` by path, but fork names its destination in
the body, so its check stays in the handler.

## Acceptance criteria

- [ ] A maintainer picks an option.
- [ ] `docs/access-control.md` and `docs/api-reference.md` state the rule for all the routes above.
- [ ] If behaviour changes, tests cover each affected route with a target-limited token.
