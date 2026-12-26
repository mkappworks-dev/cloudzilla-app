# 02: Registry client and the token rule

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: —

Spec: [../spec.md](../spec.md) (Where the token goes; Layers)

## What to build

A client that pulls from GHCR or a GitLab registry: sign-in, manifest by tag or digest, layer with resume. First settle which user name the two sign-ins accept.

- The sign-in address comes from the job (`https://ghcr.io/token`, `<origin>/jwt/auth`), never from an answer.
- Three guarded contexts: sign-in, registry, and storage hosts behind redirects.
- Manifests are capped at 4 MiB while reading, and checked against the digest asked for and against `Docker-Content-Digest` when present.

## Files

- new `internal/service/import_registry.go`, `import_guard.go`, `import_api.go` (rate limits, retries, `redactURL`)

## Acceptance criteria

- [ ] Against fakes on separate origins that record headers: the person's token reaches only the sign-in, the registry token only the registry, and storage hosts get neither, a subdomain of the registry included
- [ ] A registry that names another realm gets no token sent there; a redirecting sign-in fails
- [ ] A private address as registry, sign-in or redirect target is refused, and so is a redirect from `https` to `http`
- [ ] A registry token is renewed before expiry and once after a `401`
- [ ] A cut transfer goes on by `Range`; an answer of `200` starts it again; a wrong digest fails
- [ ] No log line or error contains either token or a signed URL query
