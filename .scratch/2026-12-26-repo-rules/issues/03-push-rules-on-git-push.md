# 03: Push rules on git push

Created: 2026-12-26
Category: enhancement
Status: done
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

- [x] Size, path and message are each refused over HTTP and over SSH, naming the commit
- [x] A file added and removed again within one push is still refused for size
- [x] Adding, editing, renaming in or out, deleting and a mode change of a protected path are all refused
- [x] Merging the default branch into a topic branch passes when it brings somebody else's protected change
- [x] A merge commit that drops or rewrites a protected change is refused
- [x] Commits another branch already holds are not judged again; commits only `refs/pull/*` holds are
- [x] A tag of a blob over the limit is refused
- [x] A read error and a tree over the limits refuse the ref; the pusher learns nothing about the server
- [x] A refused push files no secret alert
- [x] With no rule set, a push does no extra walk
- [x] Time on the 100k-commit repository, first push and a one-commit push, before and after, noted here

## Timings

A 100,000-commit repository (505,038 objects), one check each:

| Rules set          | First push | One-commit push |
| ------------------ | ---------- | --------------- |
| None: walk only    | 5.7 s      | 32 ms           |
| Largest file size  | 27.1 s     | 33 ms           |
| Protected paths    | 25.3 s     | 37 ms           |
| Message pattern    | 5.3 s      | 34 ms           |
| All three          | 37.7 s     | 35 ms           |

The secret scan already does the walk on every push, so a push to a repository without rules costs what it did before.
