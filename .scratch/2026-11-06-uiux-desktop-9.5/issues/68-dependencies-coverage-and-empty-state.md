# Dependency graph: Ruby manifests and an honest empty state

Created: 2026-12-13
Category: enhancement
Status: needs-triage

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `feat/dependencies-ruby` | `.worktrees/feat+dependencies-ruby` | — | polish (wave 5 findings) | S | Features +0.1, Content +0.1 |

## Problem

A Ruby repository with a root `Gemfile` shows "No dependencies found", then lists the supported manifests, which
exclude `Gemfile`. The headline conflates "this ecosystem isn't supported" with "the scan found nothing", and the
long sentence has no next step (`repo-dependencies`; both reviewers).

## Scope

- Parse `Gemfile.lock` (and `Gemfile` when there's no lock) alongside the existing manifests.
- When the default branch's root holds a manifest the graph can't read, say so by name; keep "No dependencies found"
  for a supported manifest with no entries.

## Acceptance criteria

- [ ] Each item in Scope done, with parser tests
- [ ] `docs/` updated where the supported manifests are listed
- [ ] Mocks updated in the same PR, checked at 1440 in light and dark

## Comments

2026-12-13 (wave 5 re-score): opened by ticket 22.
