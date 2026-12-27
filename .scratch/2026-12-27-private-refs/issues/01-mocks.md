# 01: Mocks

Created: 2026-12-27
Category: enhancement
Status: ready-for-agent
Blocked by: None

Spec: [../spec.md](../spec.md) (Creating, sharing and making visible; Pull requests and Stacks; Merging)

## What to build

- Standing mocks, shown to the user before any page is built: the New branch dialog with its Private switch, the
  Branches page with a private branch, the dialog that manages an Invite list (sleeping invites, the Stack it covers),
  the private marker on a pull request and in lists, the publishing merge dialog, Reveal, and the notes on the webhook
  and push mirror cards.
- Two or three layouts where there is a real choice: where the Invite list lives, and how a private branch is marked.

## Files

- `mockups/refs.html`, `pr.html`, `pulls.html`, `settings.html`, `actions.html`, `notifications.html`
- `mockups/COVERAGE.md`, `mockups/index.html`

## Acceptance criteria

- [ ] The user picked a layout for each choice
- [ ] Every state is there: creator, administrator, invited reader, sleeping invite, empty list
- [ ] Checked in light and dark at 1440, 820 and 390
