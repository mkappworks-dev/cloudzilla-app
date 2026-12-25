# 02: Parse `uses` on a Step and `action.yml`, and expand actions into frames

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: stream 04 merged

Spec: [../spec.md](../spec.md) (What `uses:` accepts, Composite actions, Resolving a Run (limits))

## What to build

- A parser for the `uses` value, relative to the file it is in: local, this Instance, outside.
- A parser for `action.yml` with its keys, contexts and errors.
- Expansion of a parsed Workflow through a resolver interface that returns a source's SHA and YAML. It gives flat Steps
  and frames, and keeps `internal/ci/workflow` free of the database and the network.
- The rule that a Job with an `environment` takes only `./` and full SHAs, at every level.
- Limits counted while expanding, and cycle detection that prints the chain.
- `ParseWithLimits` without a resolver keeps refusing `uses`, so nothing changes for users yet.

## Files

- `internal/ci/workflow/`: new `uses.go`, `action.go`, `expand.go`; `workflow.go`, `expr.go`

## Acceptance criteria

- [ ] Table tests for every accepted and refused form of `uses`, with file and line
- [ ] `secrets.*`, `github.token`, `matrix`, `needs` and `hashFiles` fail inside an action and in an input's default
- [ ] Unknown `with` key, missing required input, unknown output of an action: each fails with its line
- [ ] `using: node24` and `using: docker` name the runtime in the message
- [ ] Bare name and `./` inside an outside file resolve against that file
- [ ] A tag in a Job with an `environment` fails with the reference to pin, in a nested action too
- [ ] Each limit passes at its value and fails one past it, without expanding further
- [ ] A Workflow without `uses` parses to the same result as before
