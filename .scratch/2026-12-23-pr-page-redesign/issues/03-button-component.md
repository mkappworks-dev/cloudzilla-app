# One job per button style: the shared component

Created: 2026-12-23
Category: enhancement
Status: ready-for-agent
Blocked by: 02

Spec: [../spec.md](../spec.md).

## What to build

A button's look says what it does, as on `mockups/buttons.html`: solid for the one main action of an area, white with
an edge for everything else, plain for small tools and ways out, a red edge to ask and solid red to delete, and green
for merging only. This ticket covers every page that uses `components.Button`, about 200 places.

## Scope

- `ButtonOutline` gets the card fill in place of `bg-transparent`. `ButtonSecondary` callers (`login.templ`,
  `admin_users.templ`) become outline, and the variant goes if nothing is left.
- `ButtonSuccess` stays on merge actions only. Reopen, unarchive, unsuspend, and the approvals in `device_login.templ`
  and `oauth_authorize.templ` change to outline, or to solid where they are the main action of their page.
- Danger gets two variants: the red edge that asks, and solid red for the dialog that deletes.
- Cancel has an edge in a dialog and is plain at the end of a page form.
- Fix the comment on `ButtonSuccess` and the button rows of `docs/ui-overhaul-class-map.md`, which disagree today.

## Acceptance criteria

- [ ] `ButtonSecondary` is gone, and `ButtonSuccess` is used only for merging and enabling auto-merge
- [ ] No toolbar, card, header or dialog that uses the component has two solid buttons
- [ ] A component test pins each variant
