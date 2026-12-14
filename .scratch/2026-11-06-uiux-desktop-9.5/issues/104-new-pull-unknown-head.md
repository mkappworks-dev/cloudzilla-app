# New pull request with a head branch that doesn't exist

Created: 2026-12-14
Category: bug
Status: ready-for-agent

| Branch | Worktree | PR title | Wave | Effort | Score gain |
| --- | --- | --- | --- | --- | --- |
| `fix/wave-9-pr-compare-and-diff` | `.worktrees/fix+wave-9-pr-compare-and-diff` | — | polish (wave 9 findings) | S | Edge +0.1, Content +0.05 |

## Problem

`/siteadmin/swift-tracker/pulls/new?base=main&head=chore/apply-session` names a branch this repository doesn't have (a
stale link, or a branch deleted after a push). The page says "Comparing chore/apply-session → main" while the Head select
shows `chore/merge-record`, says "The comparison couldn't be loaded. You can still create the pull request.", and leaves
Create pull request enabled (`pull-new-compare`). The form would submit a head the page doesn't show, and the message
reads like a transient load failure.

## Scope

- When `head` (or `base`) isn't a branch of the repository, say so by name ("There's no branch chore/apply-session in
  this repository") with the select showing no choice or the requested name marked missing, and disable Create and Save
  as draft with that reason, as the "nothing to compare" state already does.
- Keep "couldn't be loaded" for real comparison errors.

## Acceptance criteria

- [ ] An unknown head or base names the missing branch and disables both submit buttons
- [ ] The select and the "Comparing" line never disagree
- [ ] `pull_new.html` in `mockups/` gains the missing-branch state, listed in `COVERAGE.md`, checked at 1440 in light
      and dark

## Verification

Open the URL above on the seeded throwaway server in both themes.

## Comments

2026-12-14 (wave 9 re-score): opened by ticket 22. Wave 7's harness linked `chore/apply-session` because its seed had
that branch; the wave 9 seed doesn't, which is how the state turned up.
