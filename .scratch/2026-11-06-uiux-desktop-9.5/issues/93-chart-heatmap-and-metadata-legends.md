# Charts, heatmaps and dependency provenance

Created: 2026-12-14
Category: enhancement
Status: done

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

- [x] Each item in Scope done
- [x] Mocks updated in the same PR, checked at 1440 in light and dark

## Verification

Throwaway server at 1440×900 in light and dark, per the harness in [spec.md](../spec.md).

## Comments

2026-12-14 (wave 7 re-score): opened by ticket 22.

2026-12-14 (implemented): decisions, since the ticket left them open.

- Heatmaps: Mon/Wed/Fri labels beside the grid, and a numbered legend (0, 1–2, 3–5, 6–9, 10+ commits a day). Exact
  values stay on hover (`title`) and in the existing hidden table; the month row already marks the date ends.
- Pulse mini charts: a "5w ago" / "now" axis, the peak in the caption, and each bar's value on hover. Contributors:
  "oldest → latest week" under the column head, a "peak N per week" note beside each sparkline, and the +/- column is
  headed "Lines +/−".
- Dependencies: the rows don't record which file declared them, so the service reads the root tree and names the
  first present manifest of each manager (`ManifestPaths`); the heading links to it. Go's manifest has no dev/prod
  split, so its Type column is dropped rather than marking everything "prod". An empty version reads "any version"
  with a footnote.
- Topic: the topic name is the heading with a small "topic" chip, and an Explore breadcrumb sits above. The sole-result
  owner mismatch is data-dependent and not reproduced from the page code, so it is not changed.
