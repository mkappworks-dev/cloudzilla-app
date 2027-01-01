# 05: Compare page, and expanders in the New pull request preview

Created: 2027-01-01
Category: enhancement
Status: ready-for-agent
Blocked by: 02, 03

Spec: [../spec.md](../spec.md)

## What to build

- The compare page uses the shared parts, without the 3,000-line limit.
- Expanders use the head's repository. Viewed marks are in the browser, by path and both blobs, for the 50 comparisons used last.
- The New pull request preview gets expanders and keeps its limit.
- The commit list becomes a button in the summary that opens the list. Each commit links to its page.

## Acceptance criteria

- [ ] A fork's head expands through the fork's route, and no object is copied into the base
- [ ] A private fork and a private branch answer as missing ones do
- [ ] A push that changes one viewed file reopens only that file
- [ ] Light and dark at 1440, 820 and 390
