# 06: cz release

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: 01, 02

Spec: [../spec.md](../spec.md) (Releases; decisions 7 and 8)

## What to build

- `list`, `create`, `upload`, `publish` and `download`, with their client methods.

## Files

- `cmd/cz/release.go`, `internal/cli/releases.go`, `docs/cli.md`

## Acceptance criteria

- [ ] With files, nobody sees the release before the last upload is done, and the webhook fires once
- [ ] A failed upload leaves a draft and prints how to finish
- [ ] A missing tag is refused unless `--target` is given
- [ ] A download is checked against its SHA-256, never overwrites without `--clobber`, and never leaves the target directory
- [ ] `413`, `409` and `422` print the server's reason, also when it answers before the body is sent
