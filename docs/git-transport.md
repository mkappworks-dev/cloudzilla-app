# Git Transport — HTTP Smart Protocol & SSH Server

## SSH Key Management

Users add SSH public keys for git operations via the API. These keys authenticate pushes and pulls only. Keys that sign
commits are a separate set with their own tables. Registering one never grants access, and an auth key never makes a
commit Verified. See [signed-commits](./signed-commits.md#signing-keys).

### API

```bash
# Add a key
curl -X POST http://localhost:8080/api/v1/user/keys \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"title": "laptop", "public_key": "ssh-ed25519 AAAA..."}'

# List keys
GET /api/v1/user/keys

# Delete a key
DELETE /api/v1/user/keys/{id}
```

### Storage

Public keys are stored in `ssh_keys` and looked up by MD5 fingerprint during the handshake.

### One fingerprint, one identity

A fingerprint belongs to either a user SSH key or deploy keys, never both. `SSHKeyService.AddKey` refuses a key already
in `deploy_keys` ("this key is already registered as a deploy key"). `DeployKeyService.Add` refuses one already in
`ssh_keys` ("this key is already registered as a user SSH key"). Both treat only `sql.ErrNoRows` as absent; any other
lookup error fails the add.

This matters because the SSH server's `publicKeyHandler` tries user keys first, then deploy keys. A key in both tables
would authenticate as the user, and the deploy key would never be used.

The check is in the services, not the schema, so it has two gaps:

- Rows added before both checks existed (`AddKey` had none) may already collide.
- Two concurrent adds of the same key, one to each table, can both pass. Closing that needs a trigger or a shared
  fingerprint table.

To find existing collisions:

```sql
SELECT s.fingerprint, s.id AS ssh_key_id, s.user_id, d.id AS deploy_key_id, d.repo_id
FROM ssh_keys s
JOIN deploy_keys d USING (fingerprint);
```

Resolve each by deleting whichever key the owner no longer wants; nothing removes them automatically.

---

## Git HTTP Smart Protocol

### Endpoints

- `GET /{owner}/{repo}/info/refs?service=git-upload-pack` — List refs (clone/fetch)
- `POST /{owner}/{repo}/git-upload-pack` — Upload pack (clone/fetch data)
- `POST /{owner}/{repo}/git-receive-pack` — Receive pack (push data)

### Authentication

- **Public repos**: No authentication required
- **Private repos**: Requires HTTP Basic Auth (PAT as password) or a Bearer token. The routes drop the `Cookie` header,
  so a browser session can't clone or push, and they are outside CSRF. The CSRF exemption matches these three route
  patterns exactly. A web route that merely ends in `info/refs` (a file of that name in the editor) therefore still
  needs its token
- **Tokens** (PATs, and OAuth-app tokens via `Authorization: Bearer`): need any repo scope to clone/fetch and
  `repo:write` to push. A PAT sent as the Basic password and lacking the scope gets a plain-text `403`, not `401`, so
  git keeps the stored credential; see [access-control](./access-control.md#token-scopes)
- **Per-job tokens** (`czj_…`, sent as the Basic password by a runner): fetch only, from the one repo the Job runs in.
  `git-receive-pack` answers `403`, another repo answers `404`, and the token stops working (`401`) when its Job leaves
  `running`. It bypasses user permissions on purpose and is accepted nowhere else; see [ci](./ci.md#runners)
- Permissions enforced: read access for clone/fetch, write access for push. A pull request that
  [allows edits by maintainers](#edits-by-maintainers) opens one branch of a fork to others

### Responses

A caller who can't read a repo gets exactly what a missing repo gets, so a private repo's existence is never confirmed.
See [Private Repos Look Missing](./access-control.md#private-repos-look-missing). The handlers check in this order, and
every check before the repo lookup answers the same whether the repo exists or not:

| Check                                                                      | Response                                                                                    |
| -------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------- |
| `info/refs` without a `service` of `git-upload-pack` or `git-receive-pack` | `400 invalid service`                                                                       |
| Owner or repo name invalid                                                 | `400 invalid repository path`                                                               |
| Basic PAT lacks the scope or is bound to a signing key                     | `403` naming the reason                                                                     |
| Former name of a repo the caller can read                                  | `301` on `info/refs`, `308` on a `POST` (see [Renamed repositories](#renamed-repositories)) |
| Repo missing, or the caller can't read it, anonymous                       | `401` with `WWW-Authenticate: Basic realm="git"`, so git prompts for credentials            |
| Repo missing, or the caller can't read it, signed in                       | `404 repository not found`                                                                  |
| Former name of a repo the caller can't read, or of a soft-deleted repo     | the two rows above: an alias never confirms a repo                                          |
| Push, anonymous                                                            | `401` challenge                                                                             |
| Push by a reader without write access                                      | `403 access denied`, not `401`, so git keeps the credential                                 |
| Push to an archived repo                                                   | `403`                                                                                       |

An invalid or expired PAT counts as anonymous. An `upload-pack` failure is logged and answers a plain
`500 upload-pack failed`. `TestGitHTTP_PrivateRepo_LooksLikeMissingRepo` compares the status, challenge and body for a
private and a missing repo on all three endpoints.

### Timeouts

`server.read_timeout` and `server.write_timeout` (15 s each) suit pages, not a clone. Once a request passes the checks
above, the three git endpoints lift both deadlines. A large clone, fetch or push therefore runs as long as it needs.
Repository and gist zip downloads do the same, as do the LFS, registry, package, release asset, CI log and artifact, and
account export transfers. A refused request still runs under the server's deadlines. `git-upload-pack` lifts them only
after it has read the client's wants and haves, so a client that never finishes its request is still cut off.
`TestGitHTTP_OutlivesServerDeadlines` clones, pushes and downloads a zip through a server whose 1 s deadlines pass
before each response starts.

### Renamed repositories

A path that misses `RepoService.Get` is tried as a former name (`ResolveAlias`). Only a caller who can read the target
repo is redirected. Anyone else gets the missing-repo reply from the table above, so an alias never confirms a private
repo. The check runs after the same pre-lookup checks, so those answer identically. A former username or organization
name resolves the same way, to the renamed owner's live repo of that name ([users](./username-rename.md),
[organizations](./organizations.md#rename)).

| Request                                   | Old path, caller can read the repo |
| ----------------------------------------- | ---------------------------------- |
| `GET info/refs` (either service)          | `301` to the new `info/refs`       |
| `POST git-upload-pack`/`git-receive-pack` | `308` to the new path              |

The `.git` suffix and the query are kept. Git follows the `301` and rebases its remote for the rest of the operation
(`warning: redirecting to ...`), so clone, fetch and push work unchanged. The redirect precedes the push checks, so a
reader who can't write sees the usual `403` at the new URL. A former name of a soft-deleted repo doesn't resolve until
the repo is restored. Renames, transfers, delete and restore are covered in [repo-rename](./repo-rename.md).

### Example

```bash
# Clone a public repo
git clone http://localhost:8080/admin/my-project.git

# Clone a private repo: the password is a personal access token, and an account password counts as signed out
git clone http://admin:czp_yourtoken@localhost:8080/admin/private-repo.git

# Push requires write access
git push origin main
```

---

Large files travel outside these endpoints: see [git-lfs](./git-lfs.md).

## Thin packs

Native `git push` produces _thin packs_ by default — packs whose objects may be encoded as deltas against base objects
already on the server. The server is expected to "fix" the thin pack by appending the missing bases.

Both transports serve receive-pack through `gittransport.NewServer`. It takes the pack in itself and hands go-git only
the ref updates. If a delta's base is not in the pack, the server reads the base from the repository. It does so only
when the pusher may see that base.

**Trade-off:** received objects land loose under `objects/xx/yyy…` rather than packed. Native git treats this as
routine; reclaim unreferenced loose objects with `cz-admin gc` (see [Maintenance](#maintenance)).

**Observability:** each receive-pack that completes emits an `INFO` log line — `git-http: receive-pack complete` over
HTTP, `ssh: receive-pack complete` over SSH — with `pack_bytes`, `duration_ms`, and `refs_ok`/`refs_failed` counts.
"Complete" means the pack was ingested without a transport error; `refs_failed > 0` flags a push where some ref updates
were rejected.

**Pack size:** `git.max_pack_bytes` (default 2 GiB; `0` disables) limits the size of a pushed pack. The server counts
the pack as Git builds it, after it undoes the HTTP request's own gzip. The objects inside are still compressed. If a
push is over the limit, the server stops reading it and answers HTTP `413` or an SSH error.

If a [storage quota](./configuration.md#quotas) is set, the server also lowers the limit for one push to the space the
owner has left. It does so once it has read the ref commands. A push that only deletes refs has no size limit.

**Stored size:** a pushed object is stored as a file of its own, so a push takes more space than its pack. The server
compares what it will store with the quota before it stores anything. If the objects don't fit, it stores none of them
and answers as for a pack over the quota.

With or without a quota, the objects of one push may take 4 times `git.max_object_bytes` or 100 times the pack's size,
whichever is more. With the default settings, that is at least 400 MiB. If a push is over this limit, push the history
in smaller parts. The limit also holds for the objects that a fork sync or a cross-repository pull request copies. There
it is measured against the size of the source repository. `git.max_object_bytes: 0` turns this limit off, but not the
quota.

**Object size:** `git.max_object_bytes` (default 100 MiB; `0` disables) limits what one object unpacks to. An object is
a file, a directory, a commit or a tag. The limit holds for pushes, imports with their wikis, pull mirrors and fetched
CI actions. While it is on, the server also limits each pack as a whole:

- The objects of one pack may unpack to 64 times the object limit or 1000 times the pack's size, whichever is more.
- The server keeps the packs of imports, mirrors and CI actions as they arrive. The exception is a pack that holds a
  file as a series of changes, and these unpack to more than twice the object limit. The server stores the objects of
  such a pack as files of their own, and the limits under **Stored size** apply. This happens with files near the object
  limit that change a lot between versions.
- One pack may hold about 6.7 million objects. A larger `git.max_pack_bytes` raises this number. The history of the
  Linux kernel needs that.

If a push is over one of these limits, the server stores nothing and Git prints the reason:

```
error: remote unpack failed: a file is larger than this server's limit of 100 MiB; remove it from the commits or use Git LFS
```

Remove the file from every commit in the push. A later commit that deletes it is not enough. For files over the limit,
see [git-lfs](./git-lfs.md).

The server doesn't check objects it already stores, so a repository keeps its larger files. A push can send a file as a
change to a stored version that is over the limit. The server refuses that push and advises `git push --no-thin`, which
sends the file whole.

The server works on one pack with files over 16 MiB at a time. If others wait, packs take turns of about a quarter of a
second. A user has one pack among them at a time. Give the server process several times the object limit in memory. Add
about 130 MB for every million objects in the packs it takes in at once.

**Fetches** go through `gittransport.LimitPacks` and normally stay packed. go-git's client strips `thin-pack` from what
it asks for, so the packs it fetches are self-contained. `TestMirrorSync_GoGitNeverRequestsThinPacks` fails if that
changes.

---

## Concurrent ref updates

go-git's receive-pack writes each pushed ref without comparing it to the command's old value. A branch can move after
the client read the ref advertisement, by a web commit (merge, applied suggestion, file or wiki edit) or another push.
On its own, go-git would overwrite it: an unchecked force push that also skips `block_force_push`.

`gittransport.NewServer` turns each ref write into a compare-and-swap against the old value the client pushed from
(`gitref.Move`, which web commits use too; see [pr-merge](./pr-merge.md)). A ref that moved is refused in the report
status, and the rest of the push still applies:

```
 ! [remote rejected] main -> main (ref changed since it was read; fetch and push again)
```

`gitref.Move` replaces the whole ref file while it holds go-git's lock on it. So a clone or a page that reads the branch
at that moment gets the old or the new commit. A [pull mirror](./repo-mirrors.md) still writes its refs with go-git,
which empties the file first.

Before the vet function runs, `NewServer` also refuses what git would. That is a new value whose history the repo
doesn't wholly hold (see [Connectivity](#connectivity)), and a branch that doesn't point at a commit.

Branch protection is enforced at the same point, before the write. Both transports pass `NewServer` a vet function that
calls `BranchProtectionService.CheckPushCommand`. go-git writes refs only after it has stored the pack, so the check can
read the pushed commits to tell a force push from a fast-forward. It reads them only when a `block_force_push` rule
matches the branch. It then reads only the history since the old and new values diverged (`isAncestor`, git's merge-base
walk). It fails closed: under `block_force_push`, a push that it can't prove keeps every commit on the branch is refused
as a force push. That includes deleting the branch, since delete-then-push is a force push in two steps. The web and API
branch delete refuses it too (`BranchProtectionService.CheckDelete`, 422). A refused ref never moves, and the status
carries the reason:

```
 ! [remote rejected] main -> main (force push blocked by branch protection)
```

A rule with `require_pull_request` refuses every update of its branches: create, fast-forward, force push and delete
alike. Only the check for changed [workflow files](./access-control.md#workflow-token), which applies to a Workflow
token, runs before it, so it reads no history. Changes reach the branch only by merging a pull request, which doesn't go
through receive-pack. The status names the rule:

```
 ! [remote rejected] main -> main (pull request required by branch protection: rule "main")
```

The rest of a rule's push checks run after `require_pull_request`, in this order, and each names the rule or commit:

- **Push allowlist.** The users and teams (of the repository's organization) a rule lists under `push` are the only ones
  who may update its branches. A rule saved with no list leaves it to anyone with write access. Saving a non-empty list
  sets `restrict_pushes`, which stays set if deleting the listed users or teams empties the list. The branch then admits
  nobody but an admin bypass, not everyone. `CheckPushCommand` takes the pusher's user ID from the transport (0 for a
  deploy key, which is never on a list):
  `you are not on the push allowlist of this branch protection rule: rule "main"`. The same check guards browser
  commits, branch creates and branch deletes.
- **`block_force_push`**, as above.
- **`require_signed_commits`.** Every commit the push adds must have signature status `verified`
  ([signed-commits](./signed-commits.md)); the status names the first unverified commit, oldest first:
  `signed commits required by branch protection: commit <sha> is not verified`. The commits are those reachable from the
  new value and not from the old one. A new branch is measured against the branch `HEAD` names, so a commit only another
  branch holds counts as new; this fails closed. A delete adds no commits. Browser commits are made by the server and
  signed with the instance key. They pass while a signature can be made (`security.secret_key` set and the key readable)
  and are refused otherwise.

Creating a branch through the web or API (`BranchProtectionService.CheckCreate`) runs the same checks as a receive-pack
create at the commit it starts from. A protected name therefore can't be made from a commit that a push of it would
refuse.

With `allow_admin_bypass` on, a repository admin (`CanManage`) skips every check above for that rule. The bypass is
asked for only after a check has refused, so a push that would have passed leaves no trace. Each use is written to the
audit log as `branch_protection.bypass`. The actor is the admin, the target the repository, and the metadata the branch,
the rule and what it had refused. When a superadmin passes through admin mode, it is also marked as used there. With the
flag off, rules bind admins too.

Tag rules (who may create, move or delete a matching tag) and push rules (file size, protected paths, commit message)
are checked at the same point, for branches and tags alike. See [repo-rules](./repo-rules.md).

The status is sent to the pusher, so an error from the server itself goes only to the server log. A failed rule lookup
refuses the ref with `internal error checking branch protection`. A failed ref write (a storer error, which names paths
on the server) refuses it with `failed to update ref`.

A pack that can't be stored fails the whole push (HTTP 500, SSH error) with `failed to store pushed objects`. When the
fault is in the pack itself, go-git's reason is kept: a malformed or truncated pack, or a thin pack whose base the repo
lacks. A corrupt zlib stream gets the generic reason, because go-git words it like a failed read of the repo's own
packs.

The response is still HTTP 200 / SSH exit 0; the per-ref status is what tells the client. Webhooks, activity events, and
post-receive run only for the refs that applied (`gittransport.AppliedCommands`).

**report-status:** go-git returns no status to a client that didn't request `report-status`, and it turns a refused ref
into an error for the whole push. The session always requests it internally, so the handlers still know which refs
applied. It sends the status only to clients that asked for it. A client without it gets no per-ref result.

**Gap:** go-git can't create or delete a ref conditionally, so creates and deletes check the ref just before writing,
not atomically with the write.

---

## Connectivity

go-git's receive-pack stores whatever pack it gets and writes the ref. A pack could leave out the pushed commit or any
of its parents, trees, or blobs. Clone, fetch, the code browser, post-receive stats, and indexing would then fail with
"object not found". `NewServer` runs git's `check_connected` itself: every object a create or update's new value reaches
must be in the repo, or the ref is refused:

```
 ! [remote rejected] feature -> feature (missing necessary objects)
```

The walk stops at history that the repo's refs already reach, so it costs what the push added, not the repo's size:

- Commits are walked newest first from the new value and from every ref (`git rev-list <new> --not --all`), until
  nothing new is left.
- Each new commit's tree is compared with its parents' trees, so only the paths it changed are read.
- Submodule entries are skipped, since their commits live in another repo.
- When the push builds on the value its ref holds, and its pack carries every commit in between (a plain fast-forward),
  the walk ends there without reading the other refs.

The walk doesn't stop at an object only because it's present. Since go-git stores a pack before any ref is checked, a
refused push leaves its objects behind. A later push could otherwise build on them. For the same reason, only the value
a ref holds counts as a fast-forward's base, not whatever old value the client names.

A branch must point at a commit, as in git:

```
 ! [remote rejected] feature -> feature (trying to write non-commit object to branch)
```

Tags and other refs may point at any object.

Folders may be nested at most 4,096 levels deep, more than a path on Linux or macOS can hold. A ref whose new commits go
deeper is refused. A repository that already has deeper folders keeps working, as long as a push doesn't change them.

---

## Push protection

Both transports build their `vet` hook with `PushVetService.Begin`, so the checks cannot drift between them.
`PushVet.Check` first asks for the grant of a pusher who can't write to the repository ([below](#edits-by-maintainers)).
Then it runs branch protection, tag rules, push rules ([repo-rules](./repo-rules.md)) and the LFS pointer check, then
`PushScan.Check`, which refuses a ref that reaches a blocked secret. Refs the server moves without a push run the same
checks.

What the scan covers, its budget, the refusal text, alerts and the accepted costs are in
[secret-scanning](./secret-scanning.md).

---

## After a push

Both transports hand the refs that applied to `PushService.AfterPush(repo, gitRepo, actor, commands, scan, private)`. It
starts each of these in the background:

- the `push`, `create`, `delete` and `pull_request` webhooks
- a push activity event
- closing keywords in commits that fast-forward the default branch
- `OnPostReceive` (contributor stats, open PRs' head SHA, primary language)
- push mirrors
- Stack sync
- the code-search re-index
- the dependency parse
- workflow Runs

`private` names the branches whose moves no webhook, mirror or feed may hear of. An actor with no `Username` (a deploy
key) records no activity and closes no issues.

go-git's `Repository` isn't safe for concurrent use, so every job but the secret scan opens its own. The scan keeps the
repository its commits were read from, which can be the caller's `gitRepo`. `AfterPush` reads `gitRepo` for the webhook
payloads before the scan starts, and the caller must not use it afterwards.

A commit that is only on a private branch isn't in the contributor stats. It is counted once, when a merge or **Make
visible** publishes it.

`WorkflowRunService.OnPush` creates the workflow Runs: see [ci](./ci.md). A deploy-key push has no user, so its commit
statuses are attributed to the repository owner.

`OnPostReceive` also follows a push to a head branch into the open pull requests of other repositories (a fork pull
request, by `head_repo_id` and branch). It copies the new commit into each base's object store, moves
`refs/pull/<n>/head` and updates `head_sha`. A delete closes them. A copy that fails is logged and leaves the pull
request on its old head. `refs/pull/*` and a merge queue's `refs/queue/*` are hidden from every ref advertisement
(`gittransport.HideServerRefs`, HTTP and SSH, upload and receive). A push that names one is refused (`ErrPullRefPush`,
`ErrQueueRefPush`), because the server writes those refs. The names `refs/pull` and `refs/queue` themselves are refused
too. When an older version accepted such a ref, the server removes it once it needs the folder, and logs its commit. A
fork or a template copy gets no `refs/queue/*`. Pull requests whose author is [banned](./contributions.md#bans) from the
base are skipped until the ban is lifted.

A commit made in the browser reaches the same method through `AfterWebCommit`, with one create or update command built
from the `RefUpdate` the commit returned. It therefore fires everything a push of that commit would. Pull mirrors and
the seeder keep their own variants (no actor, so no events). A pull request merge (UI, API, auto-merge or
[merge queue](./merge-queue.md)) doesn't call `AfterPush`. It starts `WorkflowRunService.OnPush` for the new base tip,
so `on: push` workflows run for the merge result, and it queues the push mirrors. A merge that publishes a
[private branch](./private-branches.md) also sends the `push` webhook (`DispatchPrivateMerge`). Wiki commits don't call
`AfterPush` yet.

---

## Delete-only pushes

git sends no pack when every command is a delete (`git push origin :branch`). The receive-pack of go-git parses a pack
whenever the request carries one, and decoding a request always attaches the rest of the stream. `NewServer` therefore
drops it for a delete-only push. Otherwise the HTTP body fails as `empty packfile` (HTTP 500). An SSH push hangs, since
the client holds the stream open until it reads the status. Branch protection still vets each delete.

---

## Maintenance

### Loose-object GC

receive-pack writes objects loose (see [Thin packs](#thin-packs)); rejected or churny pushes leave unreferenced objects
that nothing reclaims automatically. The `cz-admin gc` command prunes them:

```bash
cz-admin gc                    # prune every repository under git.repos_root
cz-admin gc --repo owner/name  # prune a single repository
cz-admin gc --dry-run          # report what would be pruned, delete nothing
cz-admin gc --grace 336h       # change the age threshold (default 14 days)
```

A loose object is removed only when it is unreachable from every ref **and** older than `--grace`. The grace period
avoids racing a push that has written objects but not yet updated its ref. Packed objects are never touched. Safe to run
on a schedule (e.g. cron). The command also removes `tmp_pack_*` files older than `--grace`, which a stopped server
leaves behind.

When the database is reachable, a real (non `--dry-run`) run also re-measures each repository it pruned, so
[storage quotas](./configuration.md#quotas) see the space it freed. If it can't connect, it says so and the sizes stay
as they were.

---

## SSH Server

### Configuration

In `config.yaml`:

```yaml
git:
  repos_root: ./git-repos
  ssh_port: 2222 # SSH server port
  ssh_host_key: ./cloudzilla_host_key # Host key file (auto-generated if missing)
  ssh_max_session: 2h # Absolute connection lifetime (0 disables)
```

With the [IP allowlist](./access-control.md#ip-allowlist) on, `publicKeyHandler` refuses every key from an address no
enabled rule covers, before it looks the key up. It sees the TCP peer: there is no PROXY protocol support.

A connection idle for 60s is closed; `ssh_max_session` is the absolute cap that also bounds a slow client trickling
bytes to defeat the idle timeout.

### SSH Git Operations

```bash
# Add an SSH key first (see above)

# Clone via SSH
git clone ssh://git@localhost:2222/owner/repo.git

# Standard git operations
git push origin main
git fetch
git pull
```

### How SSH Auth Works

The server looks the key's MD5 fingerprint up among user keys, then among deploy keys. A deploy key is bound to its one
repo (see [Repository Permission Rules](#repository-permission-rules)). A path that misses is tried as a former name of
a repo the key can see (see [Errors](#errors)).

Fetching then needs read access and pushing needs write access.

### Errors

Errors go to stderr, with exit status 1:

- an unsupported command
- a bad path
- a missing repository or no access to it
- a deploy key used outside its repository or to push read-only
- a push to an archived repository
- a failure during the transfer

The git client prints stderr as-is. Stdout carries only the pack protocol, where git would read a message's first four
bytes as a pkt-line length.

A former name is served from the real repo, and `warning: repository moved to <owner>/<name>; update your remote` goes
to stderr once access is granted, before the transfer starts. Access is checked against the real repo (`canSee`, deploy
key binding by `repo.ID`). A refusal for an alias is therefore the same as for the live path. Branch protection, quota,
webhooks, activity and the receive-pack log line all use the real repo's id, owner and name.

Each message goes to:

- `repository not found`, the same as for a missing repo: a user who can't read the repo, and a deploy key for another
  repo that isn't public
- `access denied`: a reader who may not push, and nobody else
- `You can't contribute to this repository.`: a reader who is [banned](./contributions.md#bans)
- `deploy key not authorized for this repository`: a deploy key for another repo, only when that repo is public

When git needs nothing, it sends a lone flush-pkt instead of a request. That is so for `ls-remote`, a fetch or push
that's already up to date, and a clone of an empty repository. Since go-git rejects that as malformed, the server checks
for it first and exits with status 0. Over HTTP, git posts the same flush-pkt to test its credentials before a push
larger than `http.postBuffer` (1 MiB by default). It gets an empty `200`.

## Repository Permission Rules

HTTP and SSH ask the same `CanRead` and `CanWrite` as the web, so owners, organization owners, roles and team grants all
count: see [access-control](./access-control.md#authorization-checks-in-code). On top of that:

- A public repository needs no sign-in to fetch, except its [private branches](./private-branches.md): an invited person
  has to [log in first](./private-branches.md#fetching-over-https)
- A deploy key reads its one repository, and writes only when it is read-write

- A [ban](./contributions.md#bans) refuses anyone but an owner, whatever their role; it doesn't touch deploy keys
- A pull request from a fork can open its head branch to the base's writers: see [below](#edits-by-maintainers)

**Deploy keys belong to one repo.** The SSH handshake authenticates a deploy key before the command names a repository.
The key is therefore bound to its repo then, and the command is checked against that binding. For this reason
`DeployKeyService.Add` refuses a key that is already a deploy key on any repo, this one included ("this key is already
registered as a deploy key"). For access to several repos, use a separate deploy key per repo, or a user key.

The rule is in the service, not the schema: migration 028 only makes `(repo_id, fingerprint)` unique. Rows added before
the rule may therefore share a fingerprint, and two concurrent adds of the same key can both pass.
`DeployKeyStore.GetByFingerprint` resolves a shared fingerprint to the oldest row (`ORDER BY id`). The key keeps working
on the repo it was first added to, with that row's `read_only`. It is refused elsewhere, as if the later adds had been
refused. To find shared fingerprints:

```sql
SELECT fingerprint, array_agg(repo_id ORDER BY id) AS repo_ids, array_agg(id ORDER BY id) AS deploy_key_ids
FROM deploy_keys
GROUP BY fingerprint
HAVING count(*) > 1;
```

The first repo listed is the one the key authenticates to. Resolve each by deleting the later rows and giving those
repos their own keys; nothing removes them automatically.

### Edits by maintainers

A pull request can let the writers of its base push to one branch of a fork: see
[pr-merge](./pr-merge.md#edits-by-maintainers). `CanWrite` stays false for them, and both transports ask
`HeadGrantService` too:

1. `HeadGrant.Any` lets the connection in when a grant on some branch of the fork holds.
2. `HeadGrant.TransportView` decides what Git shows. A person who can't read the fork gets only the granted branches.
3. `PushVet.Check` asks `HeadGrant.Check` for each ref, before any other rule. A pack can take minutes to arrive, so
   this second answer is the one that counts.

- Only an update of the granted branch passes. Any other command is refused with
  `you may push only to the branch of a pull request that allows edits by maintainers`. The other refs of the same push
  are judged on their own.
- A push that passed the check lands, even if the pull request closes a moment later.
- `git push -o private` is refused.
- A person with no grant gets the answer of a missing repository for a private fork.
- `AfterPush` runs as for any push, except that it starts no Run in the fork ([ci](./ci.md#fork-pull-requests)).

### Admin mode

Admin mode (see [access-control](./access-control.md#admin-mode)) never applies to git. The smart-HTTP routes use an
auth middleware without it, and SSH never sets it. A superadmin clones and pushes with their ordinary rights.
