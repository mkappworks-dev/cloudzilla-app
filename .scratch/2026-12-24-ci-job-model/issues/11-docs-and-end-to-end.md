# 11: Docs pass, ADRs, real Docker run and review

Created: 2026-12-24
Category: enhancement
Status: done
Blocked by: 03, 06, 08, 09, 10

Spec: [../spec.md](../spec.md) (Docs, Testing Decisions)

## What to build

- ADR 0013: the Workflow token's identity, ceilings and closed table. ADR 0004: `cache:` as the second extension.
- `GLOSSARY.md`: Service, Output, Workflow token, Cache. `CLAUDE.md` and `api-reference.md` where they name CI limits or
  tokens. Re-read `docs/ci.md` as a whole.
- The real Docker run from Testing Decisions, on a scratch database, with its evidence kept for the PR body.
- `make lint`, `npm run fmt:check`, `go test ./...` and the integration tests. A subagent reviews the full diff against
  this spec; fix what it finds.
- Tick `docs/roadmap/streams/02-ci-job-model.md`, set its Status to `done`, and set the spec's Status to `done`.

## Files

- `docs/`, `GLOSSARY.md`, `docs/adr/`, `docs/roadmap/streams/02-ci-job-model.md`

## Acceptance criteria

- [x] Every case of the real Docker run passes, or is reported
- [x] No doc still says that Steps get no token, or that `services`, `outputs`, `defaults` or `permissions` are unsupported
- [x] Lint, format, unit and integration runs are green
- [x] Review findings are fixed or answered in this ticket
- [x] Stream page and spec are `done`

## Review

Two reviewers read the full diff and a third read the fixes. Fixed, each with a test unless it is a comment or a doc:

- A Workflow token could cancel a fork's waiting Run and re-run it, which started it unapproved.
- Many Jobs whose `if` read large outputs held a Run's lock for seconds. They now share the loaded outputs and one
  compare budget, and the sizes are stored in `output_bytes`.
- An older runner could claim a Job that reads `github.server_url` or has an expression in `working-directory`.
- `${{ env.X }}` gave the text from the file. The runner now resolves each `env` once.
- The secret check matched the file's own text, so a secret such as `app` failed Jobs. It now looks at what expressions
  made from `env`, `steps` and `needs`.
- `hashFiles` had no bound on its patterns; cache keys, service images and variable names, and outputs in places that
  nothing resolves, are checked at parse time.
- Files with credentials left by a `kill -9` are cleared at the next start.

Accepted: an `env` value counts as possibly secret even when the file has it as plain text.
