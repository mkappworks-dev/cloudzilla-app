# No Runs in the fork

Created: 2027-01-01
Category: enhancement
Status: done
Blocked by: 03

Part of [the spec](../spec.md).

A push by grant starts no Run with the fork's secrets.

## Acceptance criteria

- [x] No `push` Run and no Run of a pull request inside the fork
- [x] The base still gets a `waiting` Run
- [x] Checks the same for web commits
