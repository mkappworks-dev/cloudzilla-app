# Blame: commit subject at desktop, legend for phones

Created: 2026-12-22
Category: enhancement
Status: done

From the wave 15 re-score (audit.md, "Wave 15 re-score"): Codex findings 8 and 61; Claude shard 1 (16). States `blame`.

## Problem

The 1440 gutter shows hash, author and date but no subject, which the phone layout shows. At 390 the legend explains a
vertical bar the phone does not draw. Nothing titles the page "Blame".

## Scope

- The subject in the desktop gutter
- A legend for the stacked layout, or none, below `sm`
- The page says Blame

## Acceptance criteria

- [x] At 1440 each group names its commit subject
- [x] Mock and real match in both themes

## Comments

Claude (2026-12-22): from `lg` the gutter is 440px and each run of lines opens with hash, subject, author and date;
between `sm` and `lg` it stays at 280px with the subject as the hash's tooltip. The legend hides below `sm`, where each
run has a named header row and no bar. The file header reads "Blame <path>".
