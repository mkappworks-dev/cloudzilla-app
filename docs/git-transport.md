# Git Transport — HTTP Smart Protocol & SSH Server

## SSH Key Management

Users add SSH public keys for git operations via the API. These keys authenticate pushes and pulls only. Keys that sign
commits are a separate set with their own tables; registering one never grants access, and an auth key never makes a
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

- Public keys stored in `ssh_keys` table with MD5 fingerprints
- Fingerprints used for fast public key lookups during SSH handshakes
- Users can have multiple keys with different titles

### One fingerprint, one identity

A fingerprint belongs to either a user SSH key or deploy keys, never both. `SSHKeyService.AddKey` refuses a key already
in `deploy_keys` ("this key is already registered as a deploy key"), and `DeployKeyService.Add` refuses one already in
`ssh_keys` ("this key is already registered as a user SSH key"). Both treat only `sql.ErrNoRows` as absent; any other
lookup error fails the add.

This matters because the SSH server's `publicKeyHandler` tries user keys first, then deploy keys: a key in both tables
would authenticate as the user, shadowing the deploy key.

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
  patterns exactly, so a web route that merely ends in `info/refs` (a file of that name in the editor) still needs its
  token
- **Tokens** (PATs, and OAuth-app tokens via `Authorization: Bearer`): need any repo scope to clone/fetch and
  `repo:write` to push. A PAT sent as the Basic password and lacking the scope gets a plain-text `403`, not `401`, so
  git keeps the stored credential; see [access-control](./access-control.md#token-scopes)
- **Per-job tokens** (`czj_…`, sent as the Basic password by a runner): fetch only, from the one repo the Job runs in.
  `git-receive-pack` answers `403`, another repo answers `404`, and the token stops working (`401`) when its Job leaves
  `running`. It bypasses user permissions on purpose and is accepted nowhere else; see [ci](./ci.md#runners)
- Permissions enforced: read access for clone/fetch, write access for push

### Responses

A caller who can't read a repo gets exactly what a missing repo gets, so a private repo's existence is never confirmed
(see [Private Repos Look Missing](./access-control.md#private-repos-look-missing)). The handlers check in this order,
and every check before the repo lookup answers the same whether the repo exists or not:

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
above, the three git endpoints lift both deadlines, so a large clone, fetch or push runs as long as it needs. Repository
and gist zip downloads do the same, as do the LFS, registry, package, release asset, CI log and artifact, and account
export transfers. A refused request still runs under the server's deadlines, and `git-upload-pack` lifts them only after
it has read the client's wants and haves, so a client that never finishes its request is still cut off.
`TestGitHTTP_OutlivesServerDeadlines` clones, pushes and downloads a zip through a server whose 1 s deadlines pass
before each response starts.

### Renamed repositories

A path that misses `RepoService.Get` is tried as a former name (`ResolveAlias`). Only a caller who can read the target
repo is redirected; anyone else gets the missing-repo reply from the table above, so an alias never confirms a private
repo. The check runs after the same pre-lookup checks, so those answer identically. A former username or organization
name resolves the same way, to the renamed owner's live repo of that name ([users](./username-rename.md),
[organizations](./organizations.md#rename)).

| Request                                   | Old path, caller can read the repo |
| ----------------------------------------- | ---------------------------------- |
| `GET info/refs` (either service)          | `301` to the new `info/refs`       |
| `POST git-upload-pack`/`git-receive-pack` | `308` to the new path              |

The `.git` suffix and the query are kept. Git follows the `301` and rebases its remote for the rest of the operation
(`warning: redirecting to ...`), so clone, fetch and push work unchanged; the redirect precedes the push checks, so a
reader who can't write sees the usual `403` at the new URL. A former name of a soft-deleted repo doesn't resolve until
the repo is restored. Renames, transfers, delete and restore are covered in [repo-rename](./repo-rename.md).

### Example

```bash
# Clone a public repo
git clone http://localhost:8080/admin/my-project.git

# Clone a private repo (with basic auth)
git clone http://user:password@localhost:8080/admin/private-repo.git

# Push requires write access
git push origin main
```

---

Large files travel outside these endpoints: see [git-lfs](./git-lfs.md).

## Thin packs

Native `git push` produces _thin packs_ by default — packs whose objects may be encoded as deltas against base objects
already on the server. The server is expected to "fix" the thin pack by appending the missing bases.

Cloudzilla's transport is pure-Go and uses `go-git`'s `server.ReceivePack`. go-git's filesystem-backed storer takes a
fast path inside `packfile.UpdateObjectStorage` that runs the pack parser **without** access to the storage, so
REF_DELTAs whose base is only on disk (not in the pack) cannot be resolved. The receive fails with
`reference delta not found` and a 500 is returned to the client.

To work around this without giving up the "no git binary required" invariant, both transports serve receive-pack through
`gittransport.NewServer`, which routes the storer through `gittransport.WrapForReceive`. The wrapper hides the storer's
`PackfileWriter` method via interface-embedding, which forces `UpdateObjectStorage` onto its slower
`NewParserWithStorage` branch. That parser _can_ see the storage, so external delta bases are resolved correctly.

**Trade-off:** received objects land loose under `objects/xx/yyy…` rather than packed. Native git treats this as
routine; reclaim unreferenced loose objects with `cz-admin gc` (see [Maintenance](#maintenance)).

**Observability:** each receive-pack that completes emits an `INFO` log line — `git-http: receive-pack complete` over
HTTP, `ssh: receive-pack complete` over SSH — with `pack_bytes`, `duration_ms`, and `refs_ok`/`refs_failed` counts.
"Complete" means the pack was ingested without a transport error; `refs_failed > 0` flags a push where some ref updates
were rejected.

**Size limit:** the post-decompression pack size is capped by `git.max_pack_bytes` (default 2 GiB; `0` disables).
Enforcing it after gzip inflation bounds both an oversized pack and a decompression bomb. An over-limit push is rejected
— HTTP `413`, SSH error — rather than parsed in full. With a [storage quota](./configuration.md#quotas) set, the cap for
one push is also lowered to the space the owner has left, once the ref commands are read; a push that only deletes refs
is never capped.

**Fetches** (pull mirrors) don't need the wrapper. go-git's client strips `thin-pack` from what it asks for, so the
packs it fetches are self-contained and keep the fast path. `TestMirrorSync_GoGitNeverRequestsThinPacks` fails if that
changes.

---

## Concurrent ref updates

go-git's receive-pack writes each pushed ref without comparing it to the command's old value. A branch that moved after
the client read the ref advertisement — a web commit (merge, applied suggestion, file or wiki edit) or another push —
would be overwritten: an unchecked force push that also skips `block_force_push`.

`gittransport.NewServer` turns each ref write into a compare-and-swap against the old value the client pushed from
(`gitref.Move`, which web commits use too; see [pr-merge](./pr-merge.md)). A ref that moved is refused in the report
status, and the rest of the push still applies:

```
 ! [remote rejected] main -> main (ref changed since it was read; fetch and push again)
```

`NewServer` also refuses what git would before the vet function runs: a new value whose history the repo doesn't wholly
hold (see [Connectivity](#connectivity)), and a branch that doesn't point at a commit.

Branch protection is enforced at the same point, before the write. Both transports pass `NewServer` a vet function that
calls `BranchProtectionService.CheckPushCommand`. go-git writes refs only after it has stored the pack, so the check can
read the pushed commits to tell a force push from a fast-forward. It reads them only when a `block_force_push` rule
matches the branch, and then only the history since the old and new values diverged (`isAncestor`, git's merge-base
walk). It fails closed: under `block_force_push`, a push that it can't prove keeps every commit on the branch is refused
as a force push. That includes deleting the branch, since delete-then-push is a force push in two steps; the web and API
branch delete refuses it too (`BranchProtectionService.CheckDelete`, 422). A refused ref never moves, and the status
carries the reason:

```
 ! [remote rejected] main -> main (force push blocked by branch protection)
```

A rule with `require_pull_request` refuses every update of its branches (create, fast-forward, force push and delete
alike) before anything else is checked, so it reads no history. The status names the rule; changes reach the branch only
by merging a pull request, which doesn't go through receive-pack:

```
 ! [remote rejected] main -> main (pull request required by branch protection: rule "main")
```

The rest of a rule's push checks run after `require_pull_request`, in this order, and each names the rule or commit:

- **Push allowlist.** Users and teams (of the repository's organization) a rule lists under `push` are the only ones who
  may update its branches; a rule saved with no list leaves it to anyone with write access. Saving a non-empty list sets
  `restrict_pushes`, which stays set if deleting the listed users or teams empties the list: the branch then admits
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
  signed with the instance key, so they pass while one can be made (`security.secret_key` set and the key readable) and
  are refused otherwise.

Creating a branch through the web or API (`BranchProtectionService.CheckCreate`) runs the same checks as a receive-pack
create at the commit it starts from, so a protected name can't be made from a commit a push of it would refuse.

With `allow_admin_bypass` on, a repository admin (`CanManage`) skips every check above for that rule. The bypass is
asked for only after a check has refused, so a push that would have passed leaves no trace; each use is written to the
audit log as `branch_protection.bypass` (actor the admin, target the repository, metadata the branch, the rule and what
it had refused), and a superadmin passing through admin mode is also marked as used there. With the flag off, rules bind
admins too.

Tag rules (who may create, move or delete a matching tag) and push rules (file size, protected paths, commit message)
are checked at the same point, for branches and tags alike: see [repo-rules](./repo-rules.md).

The status is sent to the pusher, so an error from the server itself goes only to the server log: a failed rule lookup
refuses the ref with `internal error checking branch protection`, and a failed ref write (a storer error, which names
paths on the server) with `failed to update ref`. A pack that can't be stored fails the whole push (HTTP 500, SSH error)
with `failed to store pushed objects`, unless the fault is in the pack itself: a malformed or truncated pack, or a thin
pack whose base the repo lacks, keeps go-git's reason. A corrupt zlib stream gets the generic reason, because go-git
words it like a failed read of the repo's own packs.

The response is still HTTP 200 / SSH exit 0; the per-ref status is what tells the client. Webhooks, activity events, and
post-receive run only for the refs that applied (`gittransport.AppliedCommands`).

**report-status:** go-git returns no status to a client that didn't request `report-status`, and it turns a refused ref
into an error for the whole push. The session always requests it internally, so the handlers still know which refs
applied, and it sends the status only to clients that asked for it. A client without it gets no per-ref result.

**Gap:** go-git can't create or delete a ref conditionally, so creates and deletes check the ref just before writing,
not atomically with the write.

---

## Connectivity

go-git's receive-pack stores whatever pack it gets and writes the ref. A pack could leave out the pushed commit or any
of its parents, trees, or blobs, and clone, fetch, the code browser, post-receive stats, and indexing would then fail
with "object not found". `NewServer` runs git's `check_connected` itself: every object a create or update's new value
reaches must be in the repo, or the ref is refused:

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

The walk doesn't stop at an object only because it's present. go-git stores a pack before any ref is checked, so a
refused push leaves its objects behind, and a later push could otherwise build on them. For the same reason, only the
value a ref holds counts as a fast-forward's base, not whatever old value the client names.

A branch must point at a commit, as in git:

```
 ! [remote rejected] feature -> feature (trying to write non-commit object to branch)
```

Tags and other refs may point at any object.

---

## Push protection

Both transports build their `vet` hook with `PushVetService.Begin`, so the checks cannot drift between them.
`PushVet.Check` runs branch protection, tag rules, push rules ([repo-rules](./repo-rules.md)) and the LFS pointer check,
then `PushScan.Check`: on the first ref it walks the commits the push adds (`gittransport.AddedCommits`, not
`forEachPushedCommit`), scans the blobs each changed against its parents once, and refuses a ref reaching a secret whose
rule is set to `block` with
`secret detected: <type> in <path>:<line>[ and N more]; if it is not a live secret, a writer can allow it at <base_url>/<owner>/<repo>/security/secrets/<n>`.
Other failures read `internal error checking for secrets`. A value with a closed alert is skipped. The
`secret_scanning.push_timeout`, `max_blobs` and a scanner error let the push through and log
`push-protection: scan incomplete`; with `secret_scanning.push_protection` off the walk still runs and nothing blocks.
`PushScan.PostReceive`, started by `AfterPush`, scans what the push did not finish, records `found` events (`incomplete`
when the budget ran out), notifies repo admins of new alerts and marks every applied commit as reached. A
`cloudzilla_token` finding is a finding only when `CloudzillaTokenResolver` says it is live (`TokenRevoker` deletes it);
without one it is dropped. Refs the server moves without a push run the same scan; see
[secret-scanning](./secret-scanning.md#branches-and-tags-the-server-moves).

Rules and their settings, alert model, allow semantics and the accepted costs are in
[secret-scanning](./secret-scanning.md).

---

## After a push

Both transports hand the refs that applied to `PushService.AfterPush(repo, gitRepo, actor, commands, scan)`, which
starts each of these in the background: the `push` webhook per updated branch, a push activity event, closing keywords
in commits that fast-forward the default branch, `OnPostReceive` (contributor stats, open PRs' head SHA, primary
language), the code-search re-index, the dependency parse and workflow Runs. An actor with no `Username` (a deploy key)
records no activity and closes no issues.

go-git's `Repository` isn't safe for concurrent use, so every job but the secret scan opens its own. The scan keeps the
repository its commits were read from, which can be the caller's `gitRepo`. `AfterPush` reads `gitRepo` for the webhook
payloads before the scan starts, and the caller must not use it afterwards.

A commit that is only on a private branch isn't in the contributor stats. It is counted once, when a merge or **Make
visible** publishes it.

`WorkflowRunService.OnPush` creates the Runs: for each branch or tag the push created or moved (a delete creates none)
it reads `.cloudzilla/workflows/` at the new commit, parses each file, keeps the workflows whose `on.push` filters match
the ref, and writes the Run, its Jobs and Steps and one `ci/<job id>` pending commit status per Job in one transaction.
The same push also makes a `pull_request` Run for each open pull request whose head branch moved, in this repository or,
for a fork pushed to, in the repository each pull request targets (a waiting Run). A file that does not parse makes a
failed Run with no Jobs and one failing `ci/<file name>` status. A deploy-key push has no user, so its statuses are
attributed to the repository owner. A repository with CI switched off, an archived one, a soft-deleted one and an
Instance with `ci.enabled` off create none. Nothing runs a Job until a Runner claims it, so the Jobs stay `queued`.

`OnPostReceive` also follows a push to a head branch into the open pull requests of other repositories (a fork pull
request, by `head_repo_id` and branch): it copies the new commit into each base's object store, moves
`refs/pull/<n>/head` and updates `head_sha`; a delete closes them. A copy that fails is logged and leaves the pull
request on its old head. `refs/pull/*` is hidden from every ref advertisement (`gittransport.HidePullRefs`, HTTP and
SSH, upload and receive) and a push that names one is refused (`ErrPullRefPush`): the server writes those refs. Pull
requests whose author is [banned](./contributions.md#bans) from the base are skipped until the ban is lifted.

A commit made in the browser reaches the same method through `AfterWebCommit`, with one create or update command built
from the `RefUpdate` the commit returned, so it fires everything a push of that commit would. Pull mirrors and the
seeder keep their own variants (no actor, so no events). A pull request merge (UI, API or auto-merge) calls only
`WorkflowRunService.OnPush` for the new base tip, so `on: push` workflows run for the merge result; it makes no other
`AfterPush` call. Wiki commits don't call `AfterPush` yet.

---

## Delete-only pushes

git sends no pack when every command is a delete (`git push origin :branch`). go-git's receive-pack parses a pack
whenever the request carries one, and decoding a request always attaches the rest of the stream, so `NewServer` drops it
for a delete-only push. Otherwise the HTTP body fails as `empty packfile` (HTTP 500), and an SSH push hangs, since the
client holds the stream open until it reads the status. Branch protection still vets each delete.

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
on a schedule (e.g. cron).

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

1. Client initiates SSH connection to port 2222
2. Server presents host public key
3. Client sends user's SSH public key
4. Server computes MD5 fingerprint and looks up matching SSH key in database
5. If found, extracts user ID from key owner
6. User is authenticated and context is populated; with no user key, a matching deploy key is bound instead, to its one
   repo (see [Repository Permission Rules](#repository-permission-rules))
7. `git-upload-pack` or `git-receive-pack` command is dispatched with user context; a path that misses is tried as a
   former name of a repo the key can see (see [Errors](#errors))
8. Repository permissions are checked (read for upload-pack, write for receive-pack)

### Errors

Errors go to stderr, with exit status 1: an unsupported command, a bad path, a missing repository or no access to it, a
deploy key used outside its repository or to push read-only, a push to an archived repository, or a failure during the
transfer. git prints stderr as-is; stdout carries only the pack protocol, where git would read a message's first four
bytes as a pkt-line length.

A former name is served from the real repo, and `warning: repository moved to <owner>/<name>; update your remote` goes
to stderr once access is granted, before the transfer starts. Access is checked against the real repo (`canSee`, deploy
key binding by `repo.ID`), so a refusal for an alias is the same as for the live path. Branch protection, quota,
webhooks, activity and the receive-pack log line all use the real repo's id, owner and name.

A user who can't read a repo, and a deploy key for another repo that isn't public, get `repository not found`, the same
as for a missing repo. `access denied` goes only to a reader who may not push,
`You can't contribute to this repository.` to one who is [banned](./contributions.md#bans), and
`deploy key not authorized for this repository` only for a public repo.

When git needs nothing — `ls-remote`, a fetch or push that's already up to date, a clone of an empty repository — it
sends a lone flush-pkt instead of a request. go-git rejects that as malformed, so the server checks for it first and
exits with status 0. Over HTTP git posts the same flush-pkt to test its credentials before a push larger than
`http.postBuffer` (1 MiB by default), and gets an empty `200`.

## Repository Permission Rules

All git operations (HTTP and SSH) respect the same permission rules.

**Read Access** (`git clone`, `git fetch`, `git pull`):

- Public repositories: Always allowed (no auth required), except their [private branches](./private-branches.md): an
  invited person has to [log in first](./private-branches.md#fetching-over-https)
- Private repositories: Requires authentication + one of:
  - User is the repository owner
  - User has a permission record with any role (`reader`, `writer`, or `admin`)
  - A deploy key with matching fingerprint exists for this repo

**Write Access** (`git push`):

- Requires authentication + one of:
  - User is the repository owner
  - User has a permission record with role `writer` or `admin`
  - A read-write deploy key with matching fingerprint exists for this repo
- A [ban](./contributions.md#bans) refuses anyone but an owner, whatever their role; it doesn't touch deploy keys

**Deploy keys belong to one repo.** The SSH handshake authenticates a deploy key before the command names a repository,
so the key is bound to its repo then, and the command is checked against that binding. `DeployKeyService.Add` therefore
refuses a key that is already a deploy key on any repo, this one included ("this key is already registered as a deploy
key"); a deploy key needing several repos should be a separate key per repo, or a user key.

The rule is in the service, not the schema (migration 028 only makes `(repo_id, fingerprint)` unique), so rows added
before it may share a fingerprint, and two concurrent adds of the same key can both pass.
`DeployKeyStore.GetByFingerprint` resolves a shared fingerprint to the oldest row (`ORDER BY id`), so the key keeps
working on the repo it was first added to, with that row's `read_only`, and is refused elsewhere, as if the later adds
had been refused. To find shared fingerprints:

```sql
SELECT fingerprint, array_agg(repo_id ORDER BY id) AS repo_ids, array_agg(id ORDER BY id) AS deploy_key_ids
FROM deploy_keys
GROUP BY fingerprint
HAVING count(*) > 1;
```

The first repo listed is the one the key authenticates to. Resolve each by deleting the later rows and giving those
repos their own keys; nothing removes them automatically.

Admin mode (see [access-control](./access-control.md#admin-mode)) never applies to git: the smart-HTTP routes use an
auth middleware without it and SSH never sets it, so a superadmin clones and pushes with their ordinary rights.

**Service API:**

- `RepoService.CanRead(ctx, repo, userID)` — checks public/private + permissions
- `RepoService.CanWrite(ctx, repo, userID)` — owner, org owner, or `writer`/`admin` role
- `RepoService.CanManage(ctx, repo, userID)` — owner, org owner, or `admin` collaborator (settings, collabs, branch
  protection)
- `RepoService.IsOwner(ctx, repo, userID)` — a personal repo's owner or an owner of an org repo's org, never an org
  repo's creator as such (transfer, delete, archive)
- `RepoService.TransferRepo(ctx, repo, requestingUserID, newOwnerName)` — moves the git and wiki dirs on disk, updates
  `owner_id`/`org_id`/`owner_name`; the new owner is an org the requester owns or the requester. For any other user it
  returns a pending `*model.RepoTransfer` and moves nothing until `AcceptTransfer`
- Bare repository created with `go-git.PlainInit()`, fully compatible with git CLI
