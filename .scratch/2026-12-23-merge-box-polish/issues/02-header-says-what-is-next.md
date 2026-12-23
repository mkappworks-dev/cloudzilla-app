# The header says what is next, and auto-merge has its own look

Created: 2026-12-23
Category: enhancement
Status: ready-for-agent
Blocked by: 01

Spec: [../spec.md](../spec.md).

## What to build

The merge box header says what still has to happen, and an armed pull request says that it will merge by itself.

## Acceptance criteria

- [ ] No header repeats a row word for word
- [ ] With an approval, checks and a rule missing, the header names all three
- [ ] Armed and only waiting: "Will merge after …", the strategy and who turned it on, for every viewer
- [ ] Armed with conflicts, a restack, requested changes or failing checks: the red header stays and the footer says
      auto-merge is on
- [ ] Enable auto-merge is outlined; only merging is green
