# No Runs in the fork

Created: 2027-01-01
Category: enhancement
Status: ready-for-agent
Blocked by: 03

Part of [the spec](../spec.md).

A push by grant starts no Run with the fork's secrets.

## Acceptance criteria

- [ ] No `push` Run and no Run of a pull request inside the fork
- [ ] The base still gets a `waiting` Run
- [ ] Checks the same for web commits
