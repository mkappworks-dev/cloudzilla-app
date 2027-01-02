# Pages and API

Created: 2027-01-01
Category: enhancement
Status: done
Blocked by: 01, 02, 05

Part of [the spec](../spec.md).

The form, the sidebar row, the merge box and `allow_maintainer_edits`.

## Acceptance criteria

- [x] Create and `PATCH` take the field; `pulls:write` alone is refused
- [x] The JSON field is there only for those who may know
- [x] A private fork is named to base writers only while the switch is on
- [x] Real pages match the mocks in light and dark at 1440, 820 and 390
