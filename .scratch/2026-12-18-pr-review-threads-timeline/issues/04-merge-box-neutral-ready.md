# Neutral Ready variant of the merge box

Created: 2026-12-18
Category: enhancement
Status: done

Blocked by: 01

Spec: [../spec.md](../spec.md).

## Scope

- `components/mergeability_box.templ`: when the state is Ready and `readyRemainder` is not empty, the header uses
  `bg-muted/40` and the title `text-foreground`; icon and Merge button unchanged.
- `docs/pr-merge.md`: the Ready title paragraph names the neutral header.

## Acceptance criteria

- [x] Ready with notes renders the neutral header; Ready without notes stays green (component tests)
- [x] Checked at 1440, 820 and 390 in light and dark on a throwaway server

## Comments

**Claude, 2026-12-18.** Live: the owner of `brave-relay#2` sees "Ready to merge, 3 unresolved threads" in the neutral
header with the green icon and Squash and merge button, in both themes.
