# 09: Pages

Created: 2027-01-02
Category: enhancement
Status: ready-for-agent
Blocked by: 01, 08

Spec: [../spec.md](../spec.md) (Pages)

## What to build

The pages as mocked in ticket 01.

- Branch rules get an **Edit** button, which the user approved with the mocks. The API can already update a rule.
- The **Merge queue** button on the pull request list shows only when a branch has a queue.
- On a branch rule, the **Merge queue** label links to the queue when the rule names one branch. For a pattern such as
  `release/*` it is plain text.

## Acceptance criteria

- [ ] Each page matches its mock in light and dark at 1440, 820 and 390
- [ ] The pages work without JavaScript as far as their neighbours do
