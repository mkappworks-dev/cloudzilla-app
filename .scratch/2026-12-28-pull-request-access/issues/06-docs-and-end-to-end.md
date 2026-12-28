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

- [ ] A run with the real `cz` and `git` against a throwaway server and a scratch database, its output noted here
- [ ] `TestPrivateBranch_NoRouteLeaksIt` passes with every level strict
- [ ] `golangci-lint`, unit and integration tests and `npm run fmt:check` pass
- [ ] `/code-review` and `/security-review` findings fixed or reported
