# 07: Docs and end to end

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: 01, 02, 03, 04, 05, 06

Spec: [../spec.md](../spec.md)

## What to build

- `docs/repo-rules.md`: both kinds of rule, the table of paths, the refusals and the accepted costs. Listed in CLAUDE.md.
- `docs/git-transport.md`, `pr-merge.md`, `git-lfs.md`, `secret-scanning.md`, `ci.md`, `access-control.md` and
  `api-reference.md` updated where they describe what a push or a tag may do.
- `GLOSSARY.md`: Tag rule, Push rule.
- The roadmap's stream page: criteria ticked, Status `done`.

## Acceptance criteria

- [ ] A run with the real `git` over HTTP and SSH against a throwaway server and a scratch database, its output noted here
- [ ] `golangci-lint`, unit and integration tests and `npm run fmt:check` pass
- [ ] `/code-review` and `/security-review` findings fixed or reported
