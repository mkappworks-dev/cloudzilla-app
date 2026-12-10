# 01: A reused name matches an old token target

Created: 2026-12-10
Category: bug
Status: done

## Problem

`access_tokens.targets` (migration 098) stores names, `owner/repo` or `org`, as comma-separated text.
`model.TargetsCover` and `model.TargetsCoverOrg` compare them case-insensitively with the names in a request, so
whatever holds the name now is covered, not only what the creator picked.

PR #346 closed one case: `voidStaleOrgs` (`internal/service/token_targets.go`, called from
`AccessTokenService.Validate`) voids an organization target while no organization has that name. Two cases remain.
Both are read from the code, not tested.

1. **Organization target, name taken by a new organization.** The check is `OrgStore.GetByName`: any organization with
   that name passes, and the ID is never compared. After the targeted organization is deleted or renamed, a new one with
   its name gets the target: its routes, creating and transferring repositories into it, and every repository it owns.
   The voiding is done in memory on each use and not saved, so a target that covered nothing starts matching again.
2. **Repository target, path taken by another repository.** `voidStaleOrgs` skips any target containing `/`. After the
   targeted repository is deleted, renamed or transferred, a repository later created, renamed or transferred to the
   same `owner/repo` is covered. This includes an owner name that has passed to another user or organization. A redirect
   alias doesn't hold the old path: a live repository replaces it (`docs/repo-rename.md`, "Alias rules").

## Impact

A token can reach something its creator never chose. It gains no access beyond what its owner already has: services
still check the owner's permission on the repository or organization, and scopes still apply. What fails is the limit
the targets were meant to put on a leaked or over-trusted token.

## Docs

`docs/access-control.md`, under the token targets paragraph, says "a target that's renamed or transferred later no
longer matches". That holds only until the name is reused, so as written it is wrong. The paragraph after next ("A
target is only a name…") describes the organization check and doesn't mention either case above.

## Options (not decided)

- **Store IDs** (`repositories.id`, `organizations.id`) in place of names. A target would follow a renamed or
  transferred repository and die with a deleted one. Needs a migration, including a rule for existing targets whose name
  no longer resolves, or now resolves to something else than at creation. It must keep a token whose targets are all gone
  limited, since no targets means unlimited. `TargetAllows` only sees the request path, so names would have to be
  resolved from IDs at validation, or the match moved. The documented "renamed or transferred no longer matches" would
  change: following a transfer may not be wanted.
- **Keep names and drop or void targets when the name is released** (delete, rename, transfer). Every path that releases
  a name has to do it.
- **Keep names and correct the docs** to say a reused name is covered.

## Acceptance criteria

- [x] A new organization that takes a targeted organization's name isn't covered
- [x] A repository that takes a targeted repository's path isn't covered
- [x] Untouched targets of the same token still work, and a token with only dead targets stays limited
- [x] Existing tokens get IDs by migration 146
- [x] `docs/access-control.md` and `docs/api-reference.md` state the rule

## Comments

**Claude, 2026-12-10:** The maintainer asked for the fix on this branch, skipping triage. Built a variant of the first
option: names stay and IDs are stored beside them, so matching and the "renamed or transferred no longer matches" rule
are unchanged. Known limit: the migration can't detect an older repository renamed or transferred onto a targeted path
before the upgrade.
