# Dependency graph: Ruby manifests and an honest empty state

Created: 2026-12-13
Category: enhancement
Status: done

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/uiux-polish-wave-6` | `.worktrees/fix+uiux-polish-wave-6` | — | polish (wave 5 findings) | S | Features +0.1, Content +0.1 |

## Problem

A Ruby repository with a root `Gemfile` shows "No dependencies found", then lists the supported manifests, which
exclude `Gemfile`. The headline conflates "this ecosystem isn't supported" with "the scan found nothing", and the
long sentence has no next step (`repo-dependencies`; both reviewers).

## Scope

- Parse `Gemfile.lock` (and `Gemfile` when there's no lock) alongside the existing manifests.
- When the default branch's root holds a manifest the graph can't read, say so by name; keep "No dependencies found"
  for a supported manifest with no entries.

## Acceptance criteria

- [x] Each item in Scope done, with parser tests
- [x] `docs/` updated where the supported manifests are listed
- [x] Mocks updated in the same PR, checked at 1440 in light and dark

## Comments

2026-12-13 (wave 5 re-score): opened by ticket 22.

2026-12-13 (triage): ready-for-agent. Decisions:

- `DependencyService.ParseAndStore` (`dependency_service.go:32`) tries six root manifests. Add `Gemfile.lock` (gems and
  versions from `specs:`), falling back to `Gemfile` `gem "name"` lines; the seed's Ruby repositories ship a bare
  `Gemfile` (`seed/code.go:150`), so the fallback is what the seed exercises.
- Empty state: when the root holds a known manifest of an unsupported ecosystem (for example `pom.xml`), name it:
  "Found pom.xml, which the dependency graph doesn't read yet." Otherwise "No dependencies found" with the supported
  list.
- Ships in the wave 6 polish branch, not its own (one PR per stream).

2026-12-13 (triage): all of 63–70 ship as one branch and one PR, `fix/uiux-polish-wave-6`, a commit per ticket in number order. `Blocked by` is that commit order.

2026-12-14 (implemented): `Gemfile.lock` (GEM-section top-level specs) and a `Gemfile` fallback parse as `rubygems`
(Gemfile marks development/test groups as dev), and the empty state names an unsupported root manifest from
`unsupportedManifests`. No file under `docs/` lists the supported manifests, so none changed; the mock gained a Gemfile
group and `?state=unsupported|none` empty states.
