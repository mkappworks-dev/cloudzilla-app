# Charts, heatmaps and dependency provenance

Created: 2026-12-14
Category: enhancement
Status: needs-triage

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/counts-labels-and-legends` | `.worktrees/fix+counts-labels-and-legends` | — | polish (wave 7 findings) | S | Content +0.2, A11y +0.1 |

## Problem

1. Contributor sparklines, Pulse mini charts and the heatmaps have no date ends, scale, weekday labels or exact values; +/- are not labelled as lines (`contributors`, `pulse`, `home`, `repo`, `profile`; both).
2. Dependencies name the group "bundler" rather than the manifest, show a bare "—" for a missing version (ticket 78), mark dev tools "prod" and link nowhere (`repo-dependencies`; both).
3. The topic page's title is a small chip, not a heading, and the sole result shows a different owner from the viewed repo (`topic`; both).

Shot names refer to the wave 7 capture (spec.md, Comments, 2026-12-14).

## Scope

- Add axis ends, units and an exact value on focus or hover; weekday labels and a numeric legend on heatmaps.
- Name the manifest path, explain "any version" in text and link to the declaring file.
- A real heading with the chip as support, and a breadcrumb back to Explore.

## Acceptance criteria

- [ ] Each item in Scope done
- [ ] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 7 re-score): opened by ticket 22.
