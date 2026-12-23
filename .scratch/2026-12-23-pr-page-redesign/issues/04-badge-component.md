# One meaning per badge colour: the shared component

Created: 2026-12-23
Category: enhancement
Status: ready-for-agent
Blocked by: 02

Spec: [../spec.md](../spec.md).

## What to build

A badge's colour means the same thing on every page, as on `mockups/badges.html`. This ticket covers
`components.Badge` and its callers, about 90 places.

## Scope

- `badge.templ`: variants by meaning. Success, done (purple), destructive, warning, changed (solid blue), new (solid
  black or white), neutral and outline. `BadgeMerged` becomes done; `BadgeSecondary`, `BadgeDraft` and `BadgeMuted`
  become neutral.
- Facts lose their colour and become outlines: Public, Private, Template, Superadmin, Read-only, Read-write, branch
  rules, dependency kinds.
- P1 is amber, P2 grey, P3 an outline; P0 stays red.
- Closed as completed is purple, not red. Closed without merging stays red on a pull request.
- Repository labels keep the colour their owner picked.

## Acceptance criteria

- [ ] Two sizes only: 22px beside titles and in rows, 18px in tabs and comment headers
- [ ] Every badge passes 4.5:1 in both themes
- [ ] A component test pins each variant, and tests that name an old class are updated
- [ ] No caller of an old variant is left, and the old variants are deleted
