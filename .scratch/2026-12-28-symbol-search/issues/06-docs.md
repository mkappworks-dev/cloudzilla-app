# 06: Docs, roadmap and measurements

Created: 2026-12-28
Category: enhancement
Status: done
Blocked by: 05

Spec: [../spec.md](../spec.md)

## What to build

- `docs/code-navigation.md`, `api-reference.md`, `private-branches.md`, `GLOSSARY.md` if a term is new.
- `docs/roadmap/streams/41-symbol-search.md`: criteria ticked, Status `done`.
- The large-repository numbers for the PR, measured again after the memory fix, which parses two files at once where the
  spec's times used three. Include time and memory of a first read. Code navigation first ships in v0.14.0, so only a
  server that ran `main` before has rows to read again.

## Acceptance criteria

- [x] `npm run fmt:check` passes
- [x] The live check covers light and dark at 1440, 820 and 390

## Measured

On 2026-12-29 with the finished code, `main` and the branch in turn, twice each. The machine was busy, so times vary by
about 15%.

| What                                 | Linux, 66,308 files              | Kubernetes, 13,620 files     |
| ------------------------------------ | -------------------------------- | ---------------------------- |
| First read, `main`                   | 119 s, 100 s                     | 12.0 s, 13.7 s               |
| First read, branch                   | 108 s, 97 s                      | 11.4 s, 12.8 s               |
| Heap at its highest, `main`/branch   | 295, 299 MB / 313, 290 MB        | 131, 130 MB / 128, 124 MB    |
| `symbol_files`, `main`/branch        | 494, 498 MB / 537, 534 MB        | 40, 36 MB / 41, 43 MB        |
| One search                           | 420 to 700 ms, 68 to 79 MB       | 25 to 37 ms, 9 to 16 MB      |
| Eight searches at once               | 3.1 to 3.4 s, 99 to 140 MB       | 0.17 s, 68 MB                |
