# 03: Private commits stay private

Created: 2027-01-01
Category: enhancement
Status: done
Blocked by: 02

Spec: [../spec.md](../spec.md) (Private branches)

## What to build

- `decideMove` asks about the picked commit too. Defaults that don't name a hidden pull request.

## Acceptance criteria

- [x] A pick of a private commit makes a private branch on its list, for a manager too
- [x] Merging it asks for the consent to publish
- [x] Two lists are refused
