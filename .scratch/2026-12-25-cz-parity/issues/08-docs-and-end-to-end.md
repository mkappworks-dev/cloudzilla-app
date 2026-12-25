# 08: Docs and the real run

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: 03, 04, 05, 06, 07

Spec: [../spec.md](../spec.md) (Testing Decisions)

## What to build

- `docs/cli.md`: commands, scope table, the terminal filter, why `cz` can't approve. Also `docs/ci.md` and
  `docs/access-control.md` where they list what tokens reach.
- The real `cz` against a throwaway server with a scratch database and a runner.
- The roadmap page: criteria ticked, Status `done`.

## Files

- `docs/cli.md`, `docs/ci.md`, `docs/access-control.md`, `docs/roadmap/streams/07-cz-parity.md`

## Acceptance criteria

- [ ] Every command ran against a real server, with a held deployment and a fork's pull request
- [ ] Lint, unit and integration tests and `npm run fmt:check` pass
- [ ] `/code-review` ran and its findings are settled
