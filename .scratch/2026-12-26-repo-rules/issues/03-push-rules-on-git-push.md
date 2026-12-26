# 03: Push rules on git push

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: None

Spec: [../spec.md](../spec.md) (Push rules, What a push is judged on, Refusals; Q3, Q5)

## What to build

- Migration, model and store for `repo_push_rules` and `repo_push_rule_allowances`.
- `PushRuleService` with one checker per push, wired into `PushVet` after the tag rules.
- `AddedCommits` over `HidePullRefs`.

## Files

- `internal/service/push_vet.go`, new `push_rule_service.go` and `push_rule_check.go`
- `internal/gittransport/connectivity.go`

## Acceptance criteria

- [ ] Size, path and message are each refused over HTTP and over SSH, naming the commit
- [ ] A file added and removed again within one push is still refused for size
- [ ] Adding, editing, renaming in or out, deleting and a mode change of a protected path are all refused
- [ ] Merging the default branch into a topic branch passes when it brings somebody else's protected change
- [ ] A merge commit that drops or rewrites a protected change is refused
- [ ] Commits another branch already holds are not judged again; commits only `refs/pull/*` holds are
- [ ] A tag of a blob over the limit is refused
- [ ] A read error and a tree over the limits refuse the ref; the pusher learns nothing about the server
- [ ] A refused push files no secret alert
- [ ] With no rule set, a push does no extra walk
- [ ] Time on the 100k-commit repository, first push and a one-commit push, before and after, noted here
