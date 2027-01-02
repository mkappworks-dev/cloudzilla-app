# cz: the remote client

`cz` is a command-line client for a Cloudzilla host. It is a plain HTTP client over `/api/v1/**`. It never opens the
database or reads `config.yaml`, so it runs on any machine that can reach the server. `cz-admin` is the separate
operator tool that runs on the server host (see [configuration](./configuration.md)).

## Install

Each release attaches a standalone `cz_<tag>_<os>_<arch>.tar.gz` (with a `.sha256`) for every platform the server
release covers, next to the `cloudzilla_<tag>_<os>_<arch>.tar.gz` server archive. The `cz` archive holds one binary;
unpack it onto your `PATH`.

From a checkout, `make build` writes `dist/cz`, or `make build-cz` builds only it. `cz` is cgo-free and needs no CSS or
templ step.

The server archive and Docker image don't include `cz`.

`cz` from v0.12.0 on needs a server from v0.12.0 on, the first with [`/api/v1`](./api-reference.md#versions). Against an
older one it says so and exits non-zero. An older `cz` keeps working against a newer server until 1.0, so upgrade the
server first.

## Logging in

```bash
cz auth login --host https://git.example.com                   # approve in the browser
cz auth login --host https://git.example.com --scope repo:read # ask for less
echo "$TOKEN" | cz auth login --host https://git.example.com --with-token
cz auth status
cz auth logout
```

`login` runs the device flow (RFC 8628) by default:

1. `cz` prints a one-time code and the URL `<host>/login/device`.
2. You sign in there in a browser (2FA and passkeys work) and type the code.
3. `cz` verifies the personal access token the server then issues with one call to `GET /api/v1/user`, as the
   `--with-token` path does.
4. `cz` stores the token and prints the host, the user and where the token went.

What `cz` shows and does:

- The code (`XXXX-XXXX`) and the URL go to stderr, always. The code is never part of a URL. You read it from your
  terminal and type it, so a link someone sends you can't skip that check.
- The code is copied to the clipboard where a tool exists (`pbcopy`, `wl-copy`, `xclip`, `xsel`, `clip.exe`), silently
  otherwise.
- The plain URL is opened in your browser only when stdin and stdout are both terminals and `--no-browser` isn't set.
- Nothing is read from stdin, so it works headless and over SSH: open the URL on any machine, sign in, and type the
  code. `cz` polls until you approve, deny or the code expires (15 minutes), or you press Ctrl-C. Nothing is stored
  unless the login succeeds.

The token is a normal personal access token named `cz (<hostname>) · <date>`, with no expiry. It appears under Settings,
Access tokens, where you can revoke it. It asks for `repo:write` by default, the scope that admits merging, creating and
forking repositories and pushing. The approval page lets you untick scopes but never add any. `repo:admin` can't be
requested this way: create that token under Settings and use `--with-token`.

To log in without a browser:

1. Create a personal access token under your account settings, with the scopes from
   [the table below](#scopes-per-command).
2. Pipe it to `--with-token`.

| Flag                 | Effect                                                                                                                                                             |
| -------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `--host URL`         | The Cloudzilla URL; `CZ_HOST` is used when omitted                                                                                                                 |
| `--scope S`          | Scope to request: `repo:read`, `repo:write`, `issues:write`, `pulls:write`, `packages:read`, `packages:write`. Repeatable or space-separated; default `repo:write` |
| `--no-browser`       | Print the URL and code without opening a browser                                                                                                                   |
| `--with-token`       | Skip the browser: read a personal access token from stdin                                                                                                          |
| `--insecure-storage` | Store the token in a `0600` file instead of the OS keychain                                                                                                        |

`cz auth status` fails when nobody is logged in.

### Environment variables

| Variable   | Effect                                         |
| ---------- | ---------------------------------------------- |
| `CZ_TOKEN` | Token to use instead of the stored one, for CI |
| `CZ_HOST`  | Host to use instead of the stored one          |

With both set, nothing is read from storage. With `CZ_HOST` alone, `cz` refuses to send the stored token to a different
host than the one it was saved for. It asks you to set `CZ_TOKEN` too. `CZ_TOKEN` alone needs a stored login to supply
the host.

### Where the token lives

The token goes to the OS keychain. When none is available, or with `--insecure-storage`, it goes to `credentials.json`
in a `cz` directory under `os.UserConfigDir()` (`~/.config/cz/credentials.json` on Linux,
`~/Library/Application Support/cz/credentials.json` on macOS), mode `0600`. `cz auth status` names the one in use.

## Output

On a terminal, commands print human-readable text. `--json`, or a stdout that isn't a terminal, prints JSON instead;
[logs](#runs) are the exception. Errors go to stderr prefixed `cz:`, with a non-zero exit. An unreachable host, a bad
token (`401`, run `cz auth login`) and a missing scope each get their own message. A `429` reports the `Retry-After`
wait.

A bad token is not an error on a public read. `repo list`, `issue list`, `pr list` and the like on a public repository
succeed with public data. The server treats a token it can't verify as anonymous on those routes. If a listing shows
only public repositories, run `cz auth status`: it verifies the token and fails when it is bad.

### Control characters

Titles, names, logs and error messages are written by other people. So on a terminal `cz` removes everything in them
that could drive it: whole escape sequences (colours, cursor moves, window titles, the clipboard) and every control
character but newline and tab. This covers stdout and stderr of every command, `cz api` included. `git` and your editor
write to the terminal themselves.

A pipe or a file gets the text as the server sent it.

## Scopes per command

A token acts as its user but only on the routes its scopes admit ([Token Scopes](./access-control.md#token-scopes)).
When the server answers `403 insufficient_scope`, `cz` prints the scope from the `WWW-Authenticate` header.

| Command                                  | Scope needed                                                                    |
| ---------------------------------------- | ------------------------------------------------------------------------------- |
| `cz auth login`, `status`                | any scope (calls `GET /api/v1/user`)                                            |
| `cz auth logout`                         | none; removes the local login only                                              |
| `cz repo list`, `view`                   | `repo:read`                                                                     |
| `cz repo create`, `fork`                 | `repo:write`                                                                    |
| `cz repo clone`                          | `repo:read` (git fetch)                                                         |
| `cz issue list`, `view`                  | `repo:read`                                                                     |
| `cz issue create`, `comment`, `close`    | `issues:write` (or `repo:write`)                                                |
| `cz pr list`, `view`                     | `repo:read`                                                                     |
| `cz branch list`, `tag list`             | `repo:read`                                                                     |
| `cz branch invites`                      | `repo:read`                                                                     |
| `cz branch create`, `invite`, `uninvite` | `repo:write`                                                                    |
| `cz branch make-private`, `make-visible` | `repo:write`                                                                    |
| `cz pr checkout`                         | `repo:read`, on the fork too when it is private                                 |
| `cz pr create`, `close`, `review`        | `pulls:write` (or `repo:write`)                                                 |
| `cz pr merge`                            | `repo:write`. `pulls:write` can't merge or enable auto-merge                    |
| `cz pr reveal`                           | `repo:write`. `pulls:write` can't reveal                                        |
| `cz stack create`                        | none; local only                                                                |
| `cz stack view`                          | `repo:read`                                                                     |
| `cz stack submit`, `sync`                | `repo:write` (they push)                                                        |
| `cz run list`, `view`, `watch`           | `repo:read`                                                                     |
| `cz run rerun`, `cancel`                 | `repo:write`                                                                    |
| `cz workflow run`                        | `repo:write`                                                                    |
| `cz release list`, `download`            | `repo:read`; drafts also need write access to the repository                    |
| `cz release create`, `upload`, `publish` | `repo:write`                                                                    |
| `cz api <METHOD> <path>`                 | whatever the request needs                                                      |
| (no command) `docker`, `curl`            | `packages:read` to pull or download, `packages:write` to push, upload or delete |

## Packages

`cz` has no package commands and no OCI code; it only mints the token (see [package-registry](./package-registry.md)).
`cz auth login --scope packages:write` stores a personal access token that the registry accepts, and `docker` or `curl`
then use it as the password:

```bash
cz auth login --host https://git.example.com --scope packages:write --insecure-storage
docker login git.example.com -u <username>   # the password is the token in credentials.json
docker push git.example.com/<owner>/<image>:1.0.0
```

`cz` has no command that prints the token. `--insecure-storage` puts it in [`credentials.json`](#where-the-token-lives),
where you can read it; from the OS keychain you have to fetch it with the system tool. To skip that, create a token with
the scope under Settings, Access tokens.

`packages:read` pulls images and downloads generic files; `packages:write` also pushes, uploads and deletes. The two
scopes stand alone: a `repo:*` scope never admits a package route, and a package scope admits nothing else. See
[Token Scopes](./access-control.md#token-scopes) for the exact routes.

## Repositories, issues and pull requests

Commands that take a repository read it from `-R owner/repo`, or from the `origin` remote of the current checkout. A
remote on another host is refused with a message saying so. HTTPS, `ssh://` and `git@host:owner/repo` remotes work.

Body text comes from `--body`, `--body-file` (`-` reads stdin), or `$VISUAL`/`$EDITOR` when run on a terminal with
neither.

```bash
cz repo list [--owner alice]
cz repo view alice/site
cz repo create site [--org acme] [--private] [-d text] [--readme] [--gitignore Go] [--license mit]
cz repo fork alice/site
cz repo clone alice/site [directory] [-- git-clone-flags]

cz issue list [-R alice/site] [--state open|closed]
cz issue view 12
cz issue create -t "Broken link" [-b text] [-l bug] [-a bob]
cz issue comment 12 -b text
cz issue close 12

cz pr list [--state open|closed|merged|all]
cz pr view 7
cz pr create -t "Fix links" [-H branch] [--head-repo owner/name] [-B main] [-b text] [--draft]
cz pr checkout 7 [--branch name]
cz pr merge 7 [--ff | --merge | --squash | --rebase] [--publish] [--match-head-commit <hash>]
cz pr close 7
cz pr reveal 7 [--publish]
cz pr review 7 --approve | --request-changes -b text | --comment -b text

cz stack create feat/api
cz stack submit [--draft] [--private]
cz stack sync
cz stack view

cz branch list [-R alice/site]
cz branch create feat/quiet [--from main] [--private]
cz branch invite feat/quiet bob [more people...]
cz branch uninvite feat/quiet bob
cz branch invites feat/quiet
cz branch make-private feat/open
cz branch make-visible feat/quiet [--publish]
cz tag list [-R alice/site]
```

- `repo list --owner` filters on the client, because the API has no owner filter.
- `issue list` and `pr list` send `--state` to the server and read every page (100 at a time, following the `Link`
  header). So a tracker of any size comes back whole. They also filter on the client, so a server from before the
  `state` parameter still gives the right rows.
- `branch list` and `tag list` read `GET /api/v1/repos/{owner}/{repo}/branches` and `/tags`; `--json` prints the
  server's objects.
- `issue create` looks up each `--label` by name before creating anything, so an unknown label fails with no issue
  created. If a label or assignee step fails after the issue exists, the error gives its number and URL.
- `pr create` defaults `--head` to the current branch and `--base` to the repository's default branch. It checks that
  the head branch is on the remote and refuses if it isn't; the server would accept any head name.
  `--head-repo owner/name` opens the pull request from a branch of that fork, and the branch is looked for there.
- `pr merge` needs `repo:write`. A `pulls:write` token is told so. Conflicts, requested changes, branch protection and
  required checks come back as the server's reason with a non-zero exit. Merging a [stacked](#stacks) pull request
  merges the ones below it too, and the output names each one.
- `pr merge --match-head-commit` takes the full hash of the commit you looked at, and refuses when the head has moved. A
  merge that would also merge pull requests below it is refused too, because the flag names one commit. The same holds
  for the merge queue. It needs a server from v0.15.0 on: an older one ignores the flag on a direct merge.
- On a branch with a [merge queue](./merge-queue.md), `pr merge` adds the pull request to the queue and says so. It
  doesn't wait for the merge, and it never uses an admin bypass. `--ff` is refused there. A pull request from a fork
  needs an approved Run of its head first.
- `pr close` refuses a pull request that is no longer open.
- `pr review --request-changes` and `--comment` need a body.
- A repository can limit who opens issues and pull requests and who comments ([contributions](./contributions.md)). `cz`
  prints the server's sentence and exits non-zero.

### Stacks

`cz stack` keeps a chain of local branches in step with a Stack of pull requests ([stacked-prs](./stacked-prs.md)). It
works on the checkout's `origin`, so it takes no `-R`.

```bash
cz stack create feat/store   # on main; commit, then
cz stack create feat/api     # on feat/store; commit, then
cz stack submit              # two linked pull requests
cz stack sync                # after a merge, a restack or new commits below
```

- `create` switches to a new branch on top of the current one and remembers the parent under `branch.<name>.czParent`
  and `czParentSha` in `.git/config`.
- `submit` pushes every branch from the bottom up and opens the missing pull requests, each titled after its branch's
  first commit. A rewritten branch is force-pushed, but only over commits that were in the local branch before: a
  restack the server did meanwhile is never overwritten.
- `sync` fetches, then goes from the bottom up. It deletes branches whose pull request merged, resets the ones the
  server restacked to `origin`, rebases the rest onto the branch below and pushes them. The lowest one is rebased onto
  the branch the stack lands on. So when that has moved, every branch is rewritten and its checks run again.
- `sync` changes nothing when a branch has commits that aren't on `origin`, or the working tree has uncommitted changes.
  A merged branch with commits its pull request didn't include is kept, as is the branch of a closed one.
- On a conflict `sync` stops in the middle of the rebase. Resolve it, run `git rebase --continue`, then `cz stack sync`
  again; `git rebase --abort` goes back.
- `view` shows each pull request's state, reviews and checks, with the checked-out branch marked.

### Private branches

```bash
cz branch create feat/quiet --private   # or: cz stack submit --private, or: git push -o private origin feat/quiet
cz branch invite feat/quiet bob
cz pr merge 7 --publish
```

- `branch create` makes the branch on the server, not in the checkout. [Private branches](./private-branches.md) need a
  server from v0.14.0 on: against an older one, `--private` creates and pushes nothing.
- `stack submit --private` makes the branches that aren't on `origin` yet private. A branch on top of a private one is
  private without the flag, so `stack create`, `submit` and `sync` need nothing more after that.
- `branch invite` prints every branch the person can see now, because branches that build on each other share one Invite
  list.
- `branch invites` lists the people on that Invite list, with who invited them. It marks a person who can't read the
  repository now.
- `branch make-private` also hides [the branches above](./private-branches.md#making-one) the one you name. It prints
  every branch that it hid.
- `branch make-visible` shows every branch on the Invite list and its open pull requests, with their Runs. `pr reveal`
  shows one merged or closed pull request with its whole conversation.
- **Both show private work to everyone who can read the repository, and you can't undo that for people who have seen
  it.** `cz` lists what becomes visible and asks first. If standard input or output isn't a terminal, `cz` changes
  nothing without `--publish`.
- When the server refuses, `cz` prints the server's reason. For a branch or pull request that you can't see, it prints
  the same message as for a missing one.
- `branch list`, `pr list`, `pr view` and `stack view` say `private`. The JSON has `"private": true`.
- A merge that shows private commits to more people stops and asks for `--publish`.
- **Fetching over HTTPS.** Git asks a public repository for its branches without a login first, and gets no private one.
  `cz` sends the token with its first request. For your own `git fetch`, `repo clone` sets `http.<host>.proactiveAuth`
  in the clone when you see a private branch, and `stack submit --private` sets it too. It takes Git 2.46, and with it
  every fetch in that clone needs a login. If you were invited after cloning, set it yourself, or use SSH.

### Checking out a pull request

`cz pr checkout 7` fetches the branch of a pull request and switches to it. It works for a pull request from a fork, and
in a clone of your own fork with `-R upstream/repo`. Run it again to get what was pushed since.

- The local branch has the name of the pull request's, or `owner/branch` for a fork, so a fork's `main` never meets
  yours. `--branch` picks another name.
- **Nothing local is overwritten.** `cz` refuses during a rebase, merge, cherry-pick, revert or bisect. It also refuses
  when another worktree has the branch, and when a branch of that name tracks something else. Uncommitted changes stay,
  and git refuses the switch when they, or an ignored file, are in the way.
- A branch with commits of your own only ever moves forward. When you are ahead of the pull request, `cz` just switches.
  When both sides have new commits it refuses: rebase or merge yourself, or take `--branch`.
- A pull request can be rewritten by a force push or a Stack restack. Then the branch follows if it is still at the
  commit `cz` left it at. `cz` keeps that commit in `.git/config` as `branch.<name>.czPrHead`.
- The branch tracks the pull request's, so `git pull` works with credentials of your own. For a fork the remote is its
  HTTPS URL, without the token. `git push` works too when you can write to the fork, or when the pull request
  [allows edits by maintainers](./pr-merge.md#edits-by-maintainers).
- The commits come from the fork, because the base repository doesn't serve them. `cz` refuses a fork you can't read,
  one that was deleted and a branch that is gone. The refusal has a link to the pull request or the name of the branch.
- When the branch is no longer at the pull request's commit, as after pushes to a closed one, `cz` says so.
- With [Git LFS](./git-lfs.md) installed, the large files come from the repository that holds the branch, unless
  `lfs.url` is set. It can be set in your git config or in `.lfsconfig`. They are downloaded before the switch, so a
  failed download changes nothing; `GIT_LFS_SKIP_SMUDGE=1 cz pr checkout 7` checks out the pointers instead.
- The switch itself runs without the token, because a hooks path inside the repository (`core.hooksPath`) would let a
  fork's hook read it. As with `git switch`, such a hook does run.

### Runs

```bash
cz run list [--workflow ci.yml] [--branch main] [--status failure] [--event manual] [--limit 20]
cz run view 128 [--job build] [--log | --log-failed]
cz run watch 128 [--exit-on-wait]
cz run rerun 128 [--failed]
cz run cancel 128
```

- The number is the one on the [Run](./ci.md)'s page. `--job` takes a Job's name or its id, and its JSON is that Job
  alone.
- `--log` prints the whole log, and `--log-failed` only those of the Jobs that failed. Both print **plain text in a pipe
  too**, so `cz run view 128 --log | grep error` works; `--json` gives JSON. Colours and other escape sequences are
  always removed, also in a pipe, because `| less -R` ends on a terminal as well. Of a line that was rewritten, like a
  progress bar, the last state is kept.
- A Run can wait for a person: a fork's pull request needs a writer's approval, and a Job can be held at an
  [environment](./ci.md#waiting-and-deciding). `list`, `view` and `watch` say so and print the Run's URL. **`cz` can't
  approve either one**: only a signed-in session may, because a token stored as a secret would let a Workflow approve
  itself ([ADR 0014](./adr/0014-a-deployment-waits-like-a-fork-run-and-only-a-session-approves-it.md)).

`watch` prints a line whenever a Job changes and never moves the cursor, so its output can be kept as a log. In a pipe
the lines go to stderr and the finished Run to stdout as JSON. It asks every 3 seconds, or every 15 while the Run waits.
It waits out a rate limit and gives up after 5 failed connections in a row. Ctrl-C stops watching, not the Run.

| Exit code | Meaning                                                                                |
| --------- | -------------------------------------------------------------------------------------- |
| `0`       | The Run succeeded                                                                      |
| `1`       | It failed or was cancelled, or `cz` couldn't go on watching                            |
| `2`       | With `--exit-on-wait`: it waits for an approval or a timer and nothing else is running |
| `130`     | Ctrl-C                                                                                 |

Without `--exit-on-wait`, `watch` stays until somebody decides, which can take as long as 30 days.

### Starting a Workflow

```bash
cz workflow run deploy.yml [--ref main] [-f version=1.2 -f dry_run=true]
```

It takes the file name of a Workflow with the [`workflow_dispatch`](./ci.md#inputs) trigger and prints the number of the
new Run. `--ref` is a branch or a tag by its short name, and the default branch when left out. The server refuses a
commit SHA and `refs/…`. Each `-f name=value` is sent exactly as typed, and the server reads it as the type the Workflow
declares. So `version=007` stays `007` (`cz api` would send a `7`). Every input the server refuses is named in the
error, and no Run starts.

### Releases

```bash
cz release list
cz release create v1.2.0 [files...] [-t title] [-b text | -F file] [--target main] [--draft] [--prerelease]
cz release upload v1.2.0 files...
cz release publish v1.2.0
cz release download [v1.2.0] [--pattern '*.tar.gz'] [--dir out] [--clobber]
```

- `create` wants a tag that exists. A missing one is refused, so a typo doesn't become a new public tag; `--target` with
  a branch, tag or commit creates it there. A tag made that way starts no `on: push: tags` Workflow, so push the tag
  yourself when a release build has to run.
- With files, `create` makes a draft, uploads them and publishes at the end. So nobody finds the release without them,
  and the `release` [webhook](./webhooks.md) fires once. After a failed upload the draft stays, and the error prints the
  commands that finish it. `--draft` leaves it a draft for `publish` later.
- `upload` checks that it can read every file before it sends the first. The server cleans names to `[A-Za-z0-9._-]`,
  and `cz` prints the one it stored. A file of that name in the release is never replaced.
- `download` without a tag takes the latest release, and without `--pattern` every file. It refuses to overwrite unless
  `--clobber` is given. Each file is written under a temporary name and gets its own only when its SHA-256 matches.
- Files are streamed, without a time limit.
- With a [Workflow token](./ci.md#the-workflow-token) as `CZ_TOKEN`, publish in one step. `create` with its files works,
  but `upload` and `publish` can't find a draft, because the release list hides drafts from that token.

### How `cz` gives git the token

`repo clone`, `pr create`, `pr checkout` and `stack` run the system `git`. The token is handed to a URL-scoped
credential helper through the `CZ_GIT_TOKEN` environment variable of the git child process, and `GIT_TERMINAL_PROMPT=0`
is set. It never appears in the URL, the arguments, `.git/config` or shell history. Other processes of the same user can
still read a running process's environment (for example with `ps eww` on some systems). So don't run `cz` on a machine
where you don't trust those users.

## cz api

```bash
cz api GET /api/v1/repos/alice/site/issues -f state=open
cz api POST /api/v1/repos/alice/site/issues -f title="Broken link" -f priority=2
cz api POST /api/v1/repos/alice/site/issues --input issue.json
```

- `-f key=value` (repeatable) goes in the query string for `GET` and `HEAD`, and otherwise in a JSON body. `true`,
  `false` and integers are sent as that JSON type.
- `--form` sends the fields as `application/x-www-form-urlencoded` instead of JSON.
- `--input FILE` sends a file as the JSON body (`-` reads stdin). It can't be combined with `-f`.
- The path must start with `/` and is sent to the logged-in host.

## Safety behaviour

- Redirects are never followed. A bad token on a page route redirects to the HTML login, and the `Authorization` header
  must not travel further; `cz` reports the redirect instead.
- The token is sent only to the host it was stored for (see the host-mismatch refusal above).

## What cz can't do

- These are closed to tokens whatever their scopes: admin routes (`/api/v1/admin/*`, except the audit log for an
  `audit:read` token), account routes (`/api/v1/user/*` such as SSH keys, tokens and 2FA), notifications, gists and
  OAuth apps.
- `repo:admin` tokens (collaborators, deploy keys, webhooks, transfer, delete) need every request signed with an SSH
  key. `cz` doesn't sign requests.
- Approve a fork's Run or a deployment: that takes a signed-in session ([Runs](#runs)).
- Repository imports aren't available over token auth.
- Change a repository with `PATCH /api/v1/repos/{owner}/{repo}`: rename it, edit its description, or turn
  [code navigation](./code-navigation.md#turning-it-off) on or off. No token scope admits that request, `repo:admin`
  included. Use the repository's settings page. An old `owner/repo` still resolves through `cz`, which reports the
  `301`/`308` instead of following it (see [Safety behaviour](#safety-behaviour)).
- Instance operation (migrations, backup, password resets) belongs to `cz-admin`, which needs the server's config and
  database.
