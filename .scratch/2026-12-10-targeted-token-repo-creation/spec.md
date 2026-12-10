# Target-limited tokens create and move repositories only inside their targets

Created: 2026-12-10
Category: enhancement
Status: ready-for-agent

## Problem Statement

I limit a personal access token to one repository, expecting it to change nothing else. It can still create
repositories in my account, public ones included, from nothing, from a template or by forking, and then can't use what
it made. It can also transfer its target repository to my account, another user or an organization I didn't name.

## Solution

A target-limited token may create or move a repository only into an Organization that is itself a Target. A target on
`acme/site` alone doesn't make `acme` a target. Tokens without targets behave as before.

| Action                                   | Before                      | After                  |
| ---------------------------------------- | --------------------------- | ---------------------- |
| Create a repository in your own account  | allowed                     | refused                |
| Create from a template                   | allowed                     | refused                |
| Create in an organization                | organization must be target | unchanged              |
| Fork into your own account               | allowed                     | refused                |
| Fork into an organization                | organization must be target | unchanged              |
| Transfer to your account or another user | allowed                     | refused                |
| Transfer to an organization              | transfer rules only         | must also be a target  |
| Import                                   | closed to all scoped tokens | unchanged              |

## User Stories

1. As a token owner, I want a token limited to a repository to be unable to create repositories, so that a leaked or
   buggy job can't add to my account.
2. As a token owner, I want such a token to be unable to publish new public repositories under my name.
3. As a token owner, I want it to be unable to use my repository quota.
4. As a token owner, I want forking into my own account refused, so that forking isn't a way around the rule.
5. As a token owner, I want creating from a template refused, for the same reason.
6. As an organization owner, I want a token targeting my organization to create repositories in it, so that automation
   can provision them and then manage them.
7. As an organization owner, I want such a token to fork into the organization, so that automation can vendor
   repositories.
8. As an organization owner, I want a token targeting one repository in my organization to be unable to create others
   there.
9. As a token owner, I want a transfer out of my targets refused, so that a token can't move my repository somewhere I
   didn't name.
10. As a token owner, I want a refused transfer to leave no pending offer for the recipient.
11. As a token owner, I want a token targeting a repository and an organization to transfer that repository into the
    organization.
12. As an API client, I want the same `403` message as other target refusals, so that I can handle them the same way.
13. As a user of tokens without targets, and of browser sessions, I want nothing to change.
14. As a reader of the API documentation, I want the rule stated for every route that creates or moves a repository.

## Implementation Decisions

- Refusals answer `403 {"error":"this token isn't allowed for that repository or organization"}`.
- A destination is covered only by an organization target, matched ignoring case. The caller's own account is never
  covered, and no new kind of target is added to name it.
- The destination check sits wherever the destination is known. Routes that always create in the caller's account can be
  refused from the path alone; fork and transfer name their destination in the request body.
- Existing source checks stay: the repository named in the path must be covered.
- The refusal comes before anything is created, moved, offered or counted against quota.
- The rule applies to existing tokens. No migration, no opt-out.
- The token creation form already says the token can't touch anything else, so no UI change.

## Testing Decisions

- One seam: HTTP requests through the router with a target-limited token.
- Assert the status code and that nothing was created, moved or offered, not which function refused.
- Prior art: `TestForkAPI_TargetLimitedTokenStaysInItsOrgs`.

## Out of Scope

- A target that names the caller's own account.
- A separate permission for creating repositories.
- Opening import to scoped tokens.
- Accepting a transfer, which scoped tokens can't reach.

## Further Notes

- Current behaviour was read from the code, not tested.
- No ADR: the rule is cheap to reverse.
- Replaces the fork documentation's "the caller's own account always passes".
