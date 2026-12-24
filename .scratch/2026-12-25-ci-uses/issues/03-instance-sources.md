# 03: Resolve sources on this Instance

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: 02

Spec: [../spec.md](../spec.md) (Pinning, Private repositories on this Instance)

## What to build

- The resolver for `./` and `owner/repo`: refs by owner, full SHAs, reachability from branches and tags, renamed
  repositories.
- The rules for private sources and the switch: migration, store, service, the control under Settings, CI/CD, and an
  audit row when it changes.
- One access check that later tickets call again at re-run, approval, claim and download.
- One wording for every refusal of a private source and a missing repository.

## Files

- `internal/service/`: new `action_source_service.go`; `code_service_refs.go`, `merge_base.go`
- `internal/db/migrations/` (take the next number at that time)
- `internal/view/pages/ci_settings.templ`, `mockups/repo_settings_ci.html`

## Acceptance criteria

- [ ] Table test: owner by ref kind by nesting level
- [ ] A SHA reachable only from `refs/pull/<n>/head` is refused, and one on a tag only is accepted
- [ ] A branch named like a commit SHA is never used as a branch
- [ ] Table test: owner, caller visibility, switch, fork author; the message never tells a private source from a missing
  one
- [ ] Only `CanManage` can change the switch, it is off by default, and it is not reachable with a Workflow token
- [ ] The settings control matches its mock in light and dark at 1440, 820 and 390
