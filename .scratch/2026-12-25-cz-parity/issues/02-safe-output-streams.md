# 02: Safe terminal output and streamed transfers

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: stream 05 merged

Spec: [../spec.md](../spec.md) (Output and the terminal)

## What to build

- A filtering writer around stdout and stderr when they are terminals, and a function for log text.
- `git` and `$EDITOR` keep the real terminal (`app.git`, `runEditor`).
- Streaming upload and download on `cli.Client`, without the total timeout and the response cap, under the same redirect
  rule and error mapping.

## Files

- `cmd/cz/main.go`, `cmd/cz/bodyinput.go`, `cmd/cz/repo.go`, `internal/cli/client.go`

## Acceptance criteria

- [ ] No escape sequence from a title, body, name, error message or `cz api` body reaches a terminal
- [ ] A sequence split over two writes is still removed
- [ ] Piped output of the existing commands is byte for byte what it was
- [ ] `cz repo clone` still shows git's progress, and an editor opens on a real terminal
- [ ] A transfer longer than 30 s and larger than 32 MiB works, and never sits in memory
