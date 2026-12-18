# Neutral Ready variant of the merge box

Created: 2026-12-18
Category: enhancement
Status: ready-for-agent

Blocked by: 01

Spec: [../spec.md](../spec.md).

## Scope

- `components/mergeability_box.templ`: when the state is Ready and `readyRemainder` is not empty, the header uses
  `bg-muted/40` and the title `text-foreground`; icon and Merge button unchanged.
- `docs/pr-merge.md`: the Ready title paragraph names the neutral header.

## Acceptance criteria

- [ ] Ready with notes renders the neutral header; Ready without notes stays green (component tests)
- [ ] Checked at 1440 and 390 in light and dark on a throwaway server
