# 10: Docs and the end-to-end run

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: 09

Spec: [../spec.md](../spec.md) (all)

## What to build

- `docs/ci.md`: supported keys, a section each for actions and reusable Workflows, pinning, `GITHUB_PATH`, the
  differences from GitHub, what an action can reach, limits, troubleshooting, and **Not supported** without `uses` and
  `workflow_call`.
- `docs/access-control.md`, `configuration.md`, `storage.md` and `api-reference.md` checked against the code.
- `GLOSSARY.md`: Action, Reusable workflow, Source; Step and Workflow adjusted, and Action told apart from the Actions
  tab.
- ADR 0015 checked against what was built.
- The real Docker run of the spec's Testing Decisions.
- The roadmap page of stream 03 ticked and set to `done`.

## Files

- `docs/`, `GLOSSARY.md`, `docs/roadmap/streams/03-ci-uses.md`

## Acceptance criteria

- [ ] Every example in the docs parses
- [ ] The docs say plainly that an action can reach whatever its Job is given
- [ ] Evidence of the Docker run is in the PR
- [ ] `npm run fmt:check`, lint, unit and integration tests pass
- [ ] `/code-review` and `/security-review` findings are fixed or answered
