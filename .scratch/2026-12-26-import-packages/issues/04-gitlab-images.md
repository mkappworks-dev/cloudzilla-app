# 04: Images from GitLab

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: 03

Spec: [../spec.md](../spec.md) (Access; Where the token goes; Names)

## What to build

The same stage for GitLab, from the project's registry repositories. First settle whether a project access token may list them.

- Registry host from `location`, for GitLab.com and self-managed servers with a port or another host.
- Tags from the API, `latest` first, then descending, with the date from the tag's detail.
- Visibility by the same list without a token, only when the Repository here is public.
- Left-out lines for package types other than `generic`.

## Files

- `internal/service/import_gitlab.go`, `import_packages.go`, `import_registry.go`

## Acceptance criteria

- [ ] `group/app` and `group/app/worker` arrive as `ada/app` and `ada/app/worker`
- [ ] The person's token never reaches the registry host
- [ ] An `http` registry is refused, unless `import.allow_local_networks` is on and the source is `http`
- [ ] A registry that is off gives no problem when the list is empty, and one line when GitLab refuses it
- [ ] A members-only registry of a public project doesn't arrive in a public Repository
