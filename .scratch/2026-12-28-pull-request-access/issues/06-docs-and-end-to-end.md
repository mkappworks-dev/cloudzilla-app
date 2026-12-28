# 06: Docs and end to end

Created: 2026-12-28
Category: enhancement
Status: ready-for-agent
Blocked by: 01, 02, 03, 04, 05

Spec: [../spec.md](../spec.md) (whole spec)

## What to build

- `docs/contributions.md`, listed in CLAUDE.md, with the table of paths.
- `docs/access-control.md`, `api-reference.md`, `settings-file.md`, `notifications.md`, `ci.md`, `cli.md`, `private-branches.md` and `git-transport.md` where they say who may do what.
- `GLOSSARY.md`: Contribution level, Approved contributor, Ban.
- The roadmap's stream page: criteria ticked, Status `done`.

## Files

- `docs/`, `GLOSSARY.md`, `CLAUDE.md`

## Acceptance criteria

- [x] A run with the real `cz` and `git` against a throwaway server and a scratch database, its output noted here
- [ ] `TestPrivateBranch_NoRouteLeaksIt` passes with every level strict
- [ ] `golangci-lint`, unit and integration tests and `npm run fmt:check` pass
- [ ] `/code-review` and `/security-review` findings fixed or reported

## End to end, 2026-12-28

Real `cz` and `git` against a throwaway server on a seeded scratch database, repository `zoe-okafor/rusty-lantern`.

| Level | Who | Command | Answer |
| --- | --- | --- | --- |
| approved | reader | `cz issue create` | `HTTP 403: Only people with write access and approved contributors can open issues here.`, exit 1 |
| approved | reader | `cz pr create --head-repo <own fork>` | `HTTP 403: Only people with write access and approved contributors can open pull requests here.`, exit 1 |
| approved | reader | `POST pulls` naming a missing branch | the same `403` |
| approved | reader | `POST issues/1/comments` | `403`, "... can comment here." |
| approved | approved contributor | `cz issue create`, `cz pr create` from a fork | created |
| writers | approved contributor | `cz issue create` | `HTTP 403: Only people with write access can open issues here.` |
| writers | writer | `cz issue create`, `git push` | created, pushed |
| any | banned writer | `git push` over HTTP and SSH | `You can't contribute to this repository.` |
| any | banned writer | `git fetch` over HTTP, `git ls-remote` over SSH | works |
| any | banned writer | `cz pr create` | `HTTP 403: You can't contribute to this repository.` |
| everyone | reader | `cz pr create` from a fork | created |
| everyone | banned reader | `cz issue create` | `HTTP 403: You can't contribute to this repository.` |
| any | writer, ban lifted | `git push` over SSH | pushed |
