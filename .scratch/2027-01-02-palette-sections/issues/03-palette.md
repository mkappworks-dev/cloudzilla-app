# 03: Sections in the palette

Created: 2027-01-02
Category: enhancement
Status: done
Blocked by: 01, 02

Spec: [../spec.md](../spec.md)

## What to build

- The sections in the page's HTML, left out when the viewer can't open them.
- Matching, ranking and opening in `command-palette.js`.

## Acceptance criteria

- [x] The view and router tests of the spec pass for every kind of viewer
- [x] No new query, and the worst case stays under 8 KB
- [x] On the same settings page the palette closes and the section switches
- [x] The real palette matches the mock in light and dark at 1440, 820 and 390
