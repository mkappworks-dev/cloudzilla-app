# 07: Docs and end to end

Created: 2026-12-26
Category: enhancement
Status: done
Blocked by: 01, 02, 03, 04, 05, 06

Spec: [../spec.md](../spec.md)

## What to build

- `docs/repo-rules.md`: both kinds of rule, the table of paths, the refusals and the accepted costs. Listed in CLAUDE.md.
- `docs/git-transport.md`, `pr-merge.md`, `git-lfs.md`, `secret-scanning.md`, `ci.md`, `access-control.md` and
  `api-reference.md` updated where they describe what a push or a tag may do.
- `GLOSSARY.md`: Tag rule, Push rule.
- The roadmap's stream page: criteria ticked, Status `done`.

## Acceptance criteria

- [x] A run with the real `git` over HTTP and SSH against a throwaway server and a scratch database, its output noted here
- [x] `golangci-lint`, unit and integration tests and `npm run fmt:check` pass
- [x] `/code-review` and `/security-review` findings fixed or reported

## End to end

git 2.54.0 against a throwaway server on a scratch database, 2026-12-26. Run again after the review fixes with
the same result. Limit 1 MB, `deploy/**` protected, pattern
`^(feat|fix): `, tag rule `v*` with a create list that leaves the pusher out:

```
create repo 201
ok   http main v1 => accepted
push rules 200 tag rule 201
ok   http HEAD:refs/heads/t1-http => ! [remote rejected] HEAD -> t1-http (file too large: big.bin in 4ba50ef is 3 MB, over this repository's limit of 1 MB; remove it from the commit or use Git LFS)
ok   http HEAD:refs/tags/big-http => ! [remote rejected] HEAD -> big-http (file too large: big.bin in 4ba50ef is 3 MB, over this repository's limit of 1 MB; remove it from the commit or use Git LFS)
ok   http HEAD:refs/heads/t2-http => ! [remote rejected] HEAD -> t2-http (protected path: deploy/x.yml, changed in 33d53d1, matches "deploy/**")
ok   http HEAD:refs/heads/t3-http => ! [remote rejected] HEAD -> t3-http (commit message: 513dcd9 "stuff" doesn't match this repository's pattern ^(feat|fix): )
ok   http HEAD:refs/tags/v2-http => ! [remote rejected] HEAD -> v2-http (tag protected by rule "v*": you may not create it)
ok   http +HEAD:refs/tags/v1 => ! [remote rejected] HEAD -> v1 (tag protected by rule "v*": it can't be moved or deleted)
ok   http :refs/tags/v1 => ! [remote rejected] v1 (tag protected by rule "v*": it can't be moved or deleted)
ok   http HEAD:refs/heads/t4-http => accepted
ok   http HEAD:refs/tags/nightly-http => accepted
ok   ssh  HEAD:refs/heads/t1-ssh => ! [remote rejected] HEAD -> t1-ssh (file too large: big.bin in 7ce320c is 3 MB, over this repository's limit of 1 MB; remove it from the commit or use Git LFS)
ok   ssh  HEAD:refs/tags/big-ssh => ! [remote rejected] HEAD -> big-ssh (file too large: big.bin in 7ce320c is 3 MB, over this repository's limit of 1 MB; remove it from the commit or use Git LFS)
ok   ssh  HEAD:refs/heads/t2-ssh => ! [remote rejected] HEAD -> t2-ssh (protected path: deploy/x.yml, changed in 33d53d1, matches "deploy/**")
ok   ssh  HEAD:refs/heads/t3-ssh => ! [remote rejected] HEAD -> t3-ssh (commit message: 513dcd9 "stuff" doesn't match this repository's pattern ^(feat|fix): )
ok   ssh  HEAD:refs/tags/v2-ssh => ! [remote rejected] HEAD -> v2-ssh (tag protected by rule "v*": you may not create it)
ok   ssh  +HEAD:refs/tags/v1 => ! [remote rejected] HEAD -> v1 (tag protected by rule "v*": it can't be moved or deleted)
ok   ssh  :refs/tags/v1 => ! [remote rejected] v1 (tag protected by rule "v*": it can't be moved or deleted)
ok   ssh  HEAD:refs/heads/t4-ssh => accepted
ok   ssh  HEAD:refs/tags/nightly-ssh => accepted
web tag delete 422 {"error":"tag protected by rule \"v*\": it can't be moved or deleted"}
allow 200
ok   ssh  HEAD:refs/heads/t5 => accepted
bypass 200
ok   http HEAD:refs/heads/t6 => accepted
audit push_rules.bypass|commit message: 4fe61ec "no pattern" doesn't match this repository's pattern ^(feat|fix):
fsck 0
FAILURES 0
```

## Reviews

Every finding of `/code-review` and `/security-review` is fixed. The security review's one finding: a pull request whose
head is a commit or `refs/pull/N/head` merged without being judged.

`TestRun_FillsEveryRepository` in `internal/seed` is flaky on `main` too (4 of 12 runs): its query takes any pull request
with another base than `main`, and the stacked ones have no conflict. Not fixed here.
