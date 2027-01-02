# Secret scanning and push protection

Cloudzilla scans what is pushed for secrets and refuses a push that adds one its rules block. It keeps an alert list on
each repository's Security tab. A Cloudzilla access token found in a repository is deleted on the spot. Scanning is on
for every repository; what each rule does is set per repository and for the instance (see
[Rule settings](#rule-settings)). Code: `internal/secretscan` (the scanner), `internal/service/secret_*.go`,
`push_scan_service.go`, `push_scan_web.go`, `push_scan_refs.go`, `push_vet.go`, and `internal/handler/security_*.go` and
`secret_rules_*.go`.

## Built-in rules

A `secretscan.Ruleset` holds the built-in rules, the custom rules, their modes and the path globs. It is immutable.
`Ruleset.Scan(path, content, maxBytes)` returns at most 50 findings of each rule per blob. Each finding has a type, a
line, a mode and the value (which never leaves memory). Content with a NUL in its first 8 KiB, and content over
`maxBytes`, yields nothing.

| Type                | Matches                                                                                                                                                   | Default       |
| ------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------- |
| `aws_access_key_id` | `AKIA` or `ASIA` plus 16 characters of `A-Z2-7`, except AWS's documentation keys, which end in `EXAMPLE`                                                  | block         |
| `private_key`       | a `-----BEGIN … PRIVATE KEY-----` header (RSA, EC, OpenSSH, PGP, plain) followed by at least 40 characters of key material, valued through its END marker | block         |
| `cloudzilla_token`  | `czp_` or `czs_` (SCIM) plus 64 hex; a finding only when its SHA-256 is in `access_tokens` or `scim_tokens` (see [Auto-revoke](#auto-revoke))             | block, always |
| `github_token`      | `ghp_`, `gho_`, `ghr_`, `ghu_` or `ghs_` plus 36 or more characters (`ghs_` may hold a JWT), or `github_pat_` in its 22 and 59 character parts            | block         |
| `gitlab_token`      | `glpat-` plus 20 or more characters                                                                                                                       | block         |
| `slack_token`       | `xoxb-` or `xoxp-` with its numeric parts and tail                                                                                                        | block         |
| `stripe_key`        | `sk_live_` or `rk_live_` plus 24 or more characters                                                                                                       | block         |
| `google_api_key`    | `AIza` plus exactly 35 characters                                                                                                                         | block         |
| `jwt_secret`        | `JWT_SECRET` / `jwt-secret` assignments with a literal of 16 or more characters; not a placeholder or a reference in code                                 | block         |
| `generic_api_key`   | `api_key` / `secret` / `token` assigned a quoted 20+ character literal of entropy ≥ 3.5                                                                   | alert         |

When two rules find the same value on one line, the finding with the stricter mode is kept. The GitHub, GitLab, Slack,
Stripe and Google rules reject filler such as `ghp_xxxx…` by its entropy. A `generic_api_key` value is rejected as a
placeholder when it contains `your`, `example`, `placeholder`, `changeme`, `xxxx`, `<` or `todo`. A `jwt_secret` value
can block, so it is rejected in two cases only:

- one of those is a whole word in it, and every other part is a plain word or number (`your-256-bit-secret`)
- it is all inside `<…>`

A `private_key` header with nothing key-like after it (a string constant, a test that checks for the header) is not a
finding. The material may be indented, commented, quoted, joined from string literals, wrapped to short lines or written
with escaped newlines. It may also follow `Proc-Type`, `DEK-Info` or PGP headers. An unquoted `jwt_secret` value that
reads as code (`cfg.Auth.JWTSecret,`, `secretKey,`, `loadSecret(ctx)`) is not a finding in a source file
(`sourceFileExts`). In any other file an unquoted value is a literal.

A closed alert's page finds the value again with `EachUnfiltered`, so the snippet still shows. `EachUnfiltered` ignores
modes and paths, keeps what `Scan` rejects and includes deleted custom rules.

`Mask` gives the hint stored with an alert: the first and last four characters (`AKIA…4WTB`), or `****` for a value of
12 characters or fewer. For a private key it is the key kind from its header, capped at 8 characters (`RSA`, `OPENSSH`).
A private key's value runs from its header through the `END` marker (at most 16 KiB; to the end of the blob if the
marker is missing). Two different keys of one type are therefore two alerts, and closing one allows only that key. The
dedupe key is `Hash(repoID, value)` = `sha256("<repo_id>:<value>")`.

## Rule settings

A repository admin (`CanManage`) sets them in the **Secret scanning** section of the repository's settings, and a
superadmin sets the instance's at `/admin/secret-scanning`. A writer, who cannot open Settings, reads the rules in
effect at `/{owner}/{repo}/security/rules`. `SecretRuleService.For` builds the ruleset from the database once per push.
If that fails, the push is checked against the built-in rules at their defaults. The failure is logged, and a history
scan with the real rules is queued. A history scan or re-check that cannot load them fails and is retried.

### Modes

| Mode    | What a finding does                                      |
| ------- | -------------------------------------------------------- |
| `block` | push protection refuses the push, and the alert is filed |
| `alert` | the push goes through, and the alert is filed after it   |
| `off`   | nothing                                                  |

The first of these that is set decides: the repository's mode, the instance's, the built-in default. An instance mode
can be **required**: a repository may then be stricter, never looser, and a weaker mode posted to it is a `422`. `off`
cannot be required. `cloudzilla_token` has no setting, because its finding deletes a live credential of this instance.
`secret_scanning.push_protection: false` still makes every `block` act as `alert`.

### Paths

A path entry is a glob and a mode, `alert` or `off`. The glob takes `*`, `?` and `**`, and is matched against the whole
path as in a Workflow's `paths`. A finding takes the weaker of its rule's mode and its path's, so a path never
strengthens a rule. The instance starts with these, all `alert`: `**/*_test.go`, `**/*.test.*`, `**/*.spec.*`,
`**/test/**`, `**/tests/**`, `**/__tests__/**`, `**/testdata/**` and `**/fixtures/**`. A repository's list is added to
the instance's, unless the repository opts out of it. Paths do not weaken a required rule or `cloudzilla_token`.

### Custom rules

A custom rule has a name, a description, a Go regular expression and a mode, and belongs to a repository or to the
instance. The first capture group is the secret, or the whole match if there is none. Matching is per line. An
expression has at most 500 characters and a cap on how complex it compiles to. It must not match an empty string, and a
value needs at least 8 characters. A repository can have 20 rules and the instance 50. The type is `custom:<id>`. Pages,
notifications and the refusal line show the name, which is limited to letters, digits, spaces, `-` and `_` because a
terminal prints it.

**Try it** runs the expression over the tip of the default branch, within `secret_scanning.push_timeout` and
`max_blobs`. It shows the number of matches, and the first 20 as path, line and masked hint. It files nothing. An
instance rule is tried on a repository the superadmin names. `block` needs a try of the exact expression being saved:
the server keeps the digest of what was tried, and answers `422` without one.

Deleting a rule keeps its row, so its alerts keep their name and snippet.

### Re-check

A change to modes, paths or rules queues a re-check of the open alerts of every repository it affects. Migration 205
queued one for all of them. The history scan's worker runs it. An alert closes as `rule_changed` when none of its
locations is a finding any more. It stays open if a location's commit or file is gone. Nobody is notified; the settings
page says how many it closed.

`rule_changed` is not Allow. The value is not silenced. When a later scan finds it again, the alert reopens, notifies as
a new one does, and blocks if its rule does. It has no **Reopen** button, since the next re-check would close it again.

A rule that is switched on, new or newly required also queues a history scan, and so does any change to the `off` paths.
The reason is that an alert does not list every path its value is at.

## Alerts

One alert per (repository, secret hash). A second sighting of the same value adds a location (commit, path, line) and an
event to the existing alert, open or closed.

Tables, by migration:

- 133: `secret_scan_alerts`, `secret_scan_locations` and `secret_scan_events`
- 134: widens `notifications_type_check`
- 135: `repo_secret_scans`, with a trigger that queues a row for every new repository
- 205: `secret_scan_rules`, `secret_scan_rule_modes`, `secret_scan_paths` and `secret_scan_rule_tries`

An alert is `open` or `closed`. A closed alert carries a resolution: `revoked`, `false_positive` or `used_in_tests`.
Number, resolver and time are stored with it. `auto_revoked` marks the instance's own revoke, and `incomplete` a finding
from a scan that ran out of budget. The instance alone uses a fourth resolution, `rule_changed` (see
[Re-check](#re-check)). A **blocked** alert is derived, not stored: every location sits on a commit no ref reaches yet
(`reached_ref = false`). The list splits the open alerts in two tabs. **Open** is the alerts a ref reaches, the number
the Security tab's badge shows. **Blocked pushes** (`?state=blocked`) is the blocked ones, with their own count. Closed
alerts are in neither. `SecretAlertService.SweepBlocked` deletes blocked-only alerts older than 7 days; once a ref
reaches the value, it is an ordinary open alert. A blocked, unclosed alert has one "Blocked push" badge on its page and
a warning icon in the list, never "Open". Its activity folds consecutive rejections by the same actor to the same ref
into one "rejected N pushes" line.

An alert's snippet is read from the stored commit at display time and masked server-side for everyone; there is no
reveal. If the commit is gone (a force push and `cz-admin gc`) the page says "commit no longer available" and the alert
and hint remain. A location in a commit that only a [deleted pull request](./deleting.md) held says "in a deleted pull
request", without its file, line or commit.

### Allow means close

A writer allows a value by closing its alert as `false_positive` or `used_in_tests`. On a blocked alert these two are
the **Allow…** menu, and **Close as** offers only `revoked`. On an alert already in history they are in **Close as**
beside `revoked`, so no reason appears in two menus. Choosing either reason opens a confirm dialog titled with it:

- **Allow value** for a blocked alert, saying the push goes through next time
- **Close alert** for one in history, saying nothing is removed from history

Both say that reopening undoes it. The blocked-alert dialog submits `POST …/allow` and the other `POST …/close`, both
with `resolution`. A value whose alert is closed, under any resolution but `rule_changed`, is never blocked or
re-alerted in that repository until the alert is reopened. There is no timer. A live Cloudzilla token cannot be allowed:
`allow` on it is `422`. Reopening blocks the value again only for commits not yet on the server. A commit a ref already
holds is not "added" by a later push, so it is not scanned.

## Push protection

Both transports build their `vet` hook with `PushVetService.Begin`, so branch protection,
[repository rules](./repo-rules.md) and the secret check cannot drift. The secret check runs last, so a push that a rule
refuses files no alert; see [git-transport](./git-transport.md#push-protection). The scan runs once per push, shared
across refs. It walks the commits the push adds (`gittransport.AddedCommits`) and reads only the blobs each commit
changed against its parents. It memoises by commit, so two refs sharing a commit scan once and produce one alert.
Branches and tags are scanned, deletes are not.

A refused ref reads as one status line, over HTTP and SSH alike. Since go-git advertises no side-band, there are no
`remote:` lines. HTTP stays `200` and SSH exit `0`:

```
 ! [remote rejected] feat-aws -> feat-aws (secret detected: aws_access_key_id in config.env:1; if it is not a live secret, a writer can allow it at http://127.0.0.1:18093/siteadmin/secretlab/security/secrets/1)
```

The type is the rule's name for a custom rule. With several findings, `:<line>` is followed by ` and N more`. A leaked
Cloudzilla token reads `secret detected: Cloudzilla access token in tok.env:1 (the token was revoked); see <url>`, and a
failed alert write reads `internal error checking for secrets` (the only fail-closed path: the match is already known).
The URL is built from `server.base_url`.

A closed alert met at check time only gains the location; the scan after the push adds the `found` event. An alert is
"scan incomplete" only for findings in commits the push-time scan did not reach.

A blocked push writes its alert at once, since the URL needs an id. The pusher's commit is on no ref, so the alert is
"blocked" until a ref reaches it.

### Fail open

The push-wide clock starts at the first ref. `secret_scanning.push_timeout` (10s), `secret_scanning.max_blobs` (5000) or
a scanner error stops the scan. The server then logs `push-protection: scan incomplete` and lets the push through. It
leaves the rest to the post-receive scan, whose alerts say "scan incomplete". A failed read in the check (the
closed-alert lookup, the token lookup) has the same effect: it is logged and the post-receive scan settles the finding.
A match of a `block` rule always blocks; only a failed write of the alert for a known match refuses the push.
`secret_scanning.max_blob_bytes` (1 MiB) skips larger blobs on the push path. A directory tree too large or too deep to
walk is skipped and queues a history scan. With `secret_scanning.push_protection: false` nothing blocks and every
finding is raised after the push. Keys are in [configuration](./configuration.md).

### After the push

`PushService.AfterPush` starts `PushScan.PostReceive`, which:

- scans what protection did not finish or what was allowed through (`alert` findings, an incomplete scan, protection
  off)
- writes `found` events
- flips `reached_ref` on every location whose commit now sits on an applied ref
- notifies repository admins
- revokes any live token

It remembers at most 1,000,000 files and 64 MiB of findings; past that it queues a history scan for the rest.

### Web editor

New file and edit run `PushScanService.CheckWebContent` on the new content before the commit. A blocking finding is a
`422` in the form's error with the same text and link, and no commit is made. The alert has no commit to name, so it is
blocked until something reaches the value. A scan that cannot finish commits, and `AfterWebCommit` scans the commit
afterwards. A live Cloudzilla token in the content is deleted as on a push, and its alert closes as `revoked`. The `422`
says the token was revoked, with no allow link. A web-edit alert has no commit: the pages show its file and line and say
the edit was refused before it was committed. Wikis, gists, issues and comments are not scanned.

### Branches and tags the server moves

A commit can enter a branch or tag without a push, and a commit a push was refused for stays on disk (see
[Accepted costs](#accepted-costs)). So the same scan runs wherever the server moves a ref to commits that no branch or
tag holds. Commits that only `refs/pull/*` reaches count as new.

| Path                                                                    | A blocking finding                                      |
| ----------------------------------------------------------------------- | ------------------------------------------------------- |
| Merging a pull request or a Stack, by hand or by auto-merge             | refuses the merge; a squash is judged on its net change |
| Merging a pull request from a fork                                      | the same, by the receiving repository's rules           |
| Turning on auto-merge                                                   | refuses it                                              |
| Creating a branch or tag, or a Release with a new tag                   | refuses it                                              |
| Restoring a merged pull request's branch, when its head was no branch   | refuses it                                              |
| Update branch, resolving conflicts, applied suggestions, profile README | refuses it                                              |
| Restack with answers from the browser                                   | refuses the answered file (`CheckWebContent`)           |
| Automatic restack                                                       | not judged: it replays the branch's own commits         |
| Sync fork, and Update branch on a pull request from a fork              | lets it through and alerts the fork's admins            |
| Resolving the conflicts of a pull request from a fork                   | refuses only a secret in a file that was edited there   |
| Import, mirror sync, a new repository, a fork                           | never blocked; the [history scan](#backfill) alerts     |

Sync fork doesn't refuse, because the secret is in the parent already and the fork couldn't sync again until someone
allowed it. A pull request whose commits are all on a branch or tag costs one walk and no scan.

A refusal is a `422` with the text a push gets, after `merge blocked: ` for a merge, and files the alert as blocked. The
profile README page shows a notice instead. Ref paths run `PushScanService.ForRef` as a `RefCheck`, after the push rules
and before the ref moves; `mergePull` and `mergeStack` run `ForMerge` on the pinned heads. Both fail open as a push
does. Once the ref has moved, `RefScan.Moved`, `MergeScan.Landed` or `AfterScannedCommit` starts `PostReceive`. It runs
on the commits that landed: the squash commit or the rebased copies, not the originals.

## Auto-revoke

A `czp_` finding is checked against `access_tokens`, and a `czs_` one against `scim_tokens`, by
`TokenRevoker.ResolveToken`. A SCIM token has no owner, so every active superadmin is emailed instead, without the
repository's name. Those who can read the repository get a notification:

| Outcome | What happens                                                                                                                   |
| ------- | ------------------------------------------------------------------------------------------------------------------------------ |
| unknown | not a finding: no alert, the push goes through                                                                                 |
| expired | no block; the alert opens closed as `revoked`, no user, without the "Auto-revoked" badge                                       |
| live    | token deleted; the alert closes as `revoked` with `auto_revoked` and no resolver; a blocked push is refused; the owner is told |

The audit entry `token.auto_revoke` is written by the system; a failed audit write never turns the revoke into a failed
push. OAuth-app tokens have no prefix and are not scanned for.

## Backfill

`SecretScanService.RunBackfill`, started in `cmd/server/main.go`, polls every 30 s. It claims one `repo_secret_scans`
row that is `pending`, `failed` for an hour, or unfinished with no lease. It then scans the history of every ref. It
never blocks and its alerts carry the detail `history scan`. Migration 135 queues every existing repository, and a
trigger queues new ones. Mirror syncs and imports call `MarkPending` when they finish. [**Scan again**](#scan-again)
queues one by hand. The same loop runs the blocked-alert sweep.

The history scan skips blobs over `secret_scanning.max_blob_bytes`, like the push path. A `czp_` finding is settled as
on the push path. A live token is deleted and its alert closes as auto-revoked, an expired one files a closed `revoked`
alert, and an unknown one is dropped.

**What it reads.** The commits go by committer date and then hash, oldest first. Of each it reads what differs from its
parents, so an alert's location is the commit that brought the secret in. A parent that cannot be read counts as absent,
and the commit is then read in full.

**A scan goes on where it stopped.** One run lasts at most `secret_scanning.backfill_timeout` (5m, after listing the
commits), `backfill_max_blobs` files (200,000) and 2,000,000 remembered files and folders. A run that reaches a limit,
or is interrupted, leaves its place in `scan_position`: the commit and the entry in its tree. It is saved every 10 s, so
a crash costs little. Every run gets past at least one entry, however small the limits are. The repository served
longest ago goes next, so others get their turn between two runs of a large one. Admins get one `secret_alert` digest
for each run that opened alerts.

**Refs may move in between.** Each run lists the commits anew, and their order does not depend on the refs. A commit
that is no longer on any ref is left out. A new one that sorts before the place reached is not read by this scan. A push
or a [ref move](#branches-and-tags-the-server-moves) scans it, or queues a history scan where it cannot finish.

**A scan queued during another** starts after that one is complete (`rescan`), and covers the whole history again.
Starting over at once would keep a large mirror that syncs often from ever being scanned to its end.

**What is left out:**

- a path over 4,096 bytes
- the rest of a commit after 10 million directories
- a place where the scan failed three times
- an object that cannot be read
- a folder that would take the folders open on the way to it past 256 MiB

The scan then finishes as incomplete, and the Security page says so, with the time that it ended. A missing parent and a
blob over the size limit do not count. A failed scan is tried again after an hour, from the place that failed.

**A run that ends with the server** counts as a failure too. Before a run reads anything it records that it began, and
takes that back when it ends, pauses or the server shuts down normally. After such a failure the next run saves its
place before every entry, so the third one skips only the entry it stops at. If listing the commits ends that way three
times, the scan finishes as incomplete.

**One repository at a time.** A server process runs one history scan or re-check at once, so their memory does not add
up. A run remembers a 16-byte key for each file and folder it has read, not the path, which takes about 230 MB at the
limit. The open folders and the list of commits come on top, and only the list grows with the history. With several
servers, each claim has a number, and one whose lease ran out can no longer write.

Migration 222 queues every repository whose scan had finished as incomplete, from before scans went on. They take turns
like any other, so on a large instance this can go on for hours, on one core per server.

### Scan again

The button on the Security page queues a full history scan. It needs `CanManage` and a browser session, like a change to
the rules, which queues the same scan. A scan can keep the instance's only scan worker busy for a long time, and it
notifies the admins. While a scan is queued or running the button is off and the request does nothing. After a failure
it does not wait for the hour to pass.

## Who sees what

Everything on the Security tab (list, alert page, rules in effect, close, reopen, allow) needs `CanWrite`. That is the
owner, an org owner, a `writer` or `admin` collaborator, or a team with write. Snippets are masked for all of them. A
reader or an anonymous visitor gets the missing-repository `404` and sees no tab or count.

An alert found only on [private branches](./private-branches.md) is shown to the people on their Invite lists and to
repository admins. Anyone else with write access gets the `404` of an unused number, and the lists, counts and the
issues page leave the alert out. Each location and event keeps the Invite list of the ref it was found on. When a merge,
**Make visible** or a revealed pull request publishes the commit, the list is cleared and every writer sees the alert.
Its events still don't name the private branch. A commit merged into a branch of another Invite list keeps its alert on
the first list until it is published.

The actions are plain form `POST`s that redirect (`303`) to the alert page, not HTMX swaps:
`POST …/security/secrets/{n}/close` (`resolution`), `…/reopen`, `…/allow` (`resolution`). Routes are in
`internal/router/router.go`; handlers in `security_handler.go` and `security_page_handler.go`.

Changing a repository's rules needs `CanManage`, and the instance's a superadmin, without admin mode. The routes take a
browser session only: no API token and no Workflow token can switch off the scan of its own pushes.

## Notifications and audit

- `secret_alert` goes to repository admins (`CanManage`, including team grants) when a post-receive or backfill scan
  opens an alert. It goes once more when a ref first reaches an alert that a blocked push or web edit created. A blocked
  push itself notifies no one.
- `secret_allowed` goes to them when a writer allows a value, skipping the allower.
- `token_revoked` goes to the token's owner.

Messages carry the type and alert number, never the hint. See [notifications](./notifications.md).

Audit actions: `secret_scan.close`, `secret_scan.reopen`, `secret_scan.allow`, `token.auto_revoke`; metadata holds the
repository and secret type, never the value or its hint. Settings changes are `secret_scan.mode`, `secret_scan.paths`,
`secret_scan.rule_create`, `secret_scan.rule_update` and `secret_scan.rule_delete`, with the old and new values.
`secret_scan.scan_again` is written only when the button queued a scan. There is no `secret_scanning_alert`
[webhook](./webhooks.md) event.

## Accepted costs

- **Guessable hashes.** `sha256(repo_id ":" value)` lets someone with database access confirm a guess of a low-entropy
  value; the hint already shows eight characters.
- **A refused push leaves objects.** go-git stores the pack before the hook runs, so the secret stays on disk as loose
  objects until `cz-admin gc` (14-day grace). Putting it on a branch or tag by its SHA runs the scan again.
- **An auto-merge the scan refuses waits quietly.** The refusal files the blocked alert, but the merge box doesn't name
  it: a scan on every page view would cost too much. Merging by hand shows the reason.
- **No side-band.** The pusher sees one status line, not a multi-line `remote:` block.
- **A custom rule can miss a match on a very long line.** Every line gets 50 matches, and more until the rule has used
  its budget for the file. A re-check never closes an alert in such a file.
- **Fail open.** A slow or huge push is let through and alerted afterwards.
- **A closed alert silences the value** for the repository; reopen it to block again. `rule_changed` does not.
- **A real key in a test file reaches history** before anyone sees its alert, since test paths default to `alert`.

## Cases that surprise

- An unknown `czp_` value is accepted with no alert. An expired `czp_` token is accepted too, and its alert opens closed
  as `revoked`, without the "Auto-revoked" badge.
- After an alert is reopened, pushing the already-pushed commit under a new name is accepted, because nothing is added.
  A new commit with the same value is refused.
- Allowing a live-token alert, or closing one with `resolution=revoked`, is `422`.
- Setting a rule to `off` closes the repository's open alerts of that type. Setting it back runs the history scan, which
  reopens the alerts whose value a ref still reaches.
- A repository that sets a required rule to `off` gets `422`, and so does a custom rule saved at `block` before a try.
- Settings can't be changed with an access token (`403`).
