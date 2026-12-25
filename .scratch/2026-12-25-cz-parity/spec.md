# cz: runs, dispatch, releases and pr checkout

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent

Stream 07 of v0.12.0 ([roadmap page](../../docs/roadmap/streams/07-cz-parity.md)). Docs to read first:
[cli](../../docs/cli.md), [ci](../../docs/ci.md), [api-reference](../../docs/api-reference.md),
[access-control](../../docs/access-control.md#token-scopes),
[ADR 0014](../../docs/adr/0014-a-deployment-waits-like-a-fork-run-and-only-a-session-approves-it.md).

| Branch           | Worktree                    | PR title                                                    |
| ---------------- | --------------------------- | ----------------------------------------------------------- |
| `feat/cz-parity` | `.worktrees/feat+cz-parity` | `feat(cli): cz commands for runs, releases and pr checkout` |

**No feature code before stream 05 (`/api/v1`) has merged.** What to check then is under
[After stream 05](#after-stream-05).

## Problem Statement

`cz` covers repositories, issues, pull requests and Stacks, but a developer still has to open the browser to:

- see why CI failed, re-run it, or start a Workflow by hand,
- publish a release from a script, or download its files,
- get somebody else's pull request, above all one from a fork, into a local checkout.

`cz api` reaches the JSON routes behind the first two, without paging, log following or file transfers. One thing no
command can do today: a token cannot download a release file at all (see [Server additions](#server-additions)).

## Solution

```bash
cz run list [--workflow ci.yml] [--branch main] [--status failure] [--event push] [--limit 20]
cz run view 128 [--job build] [--log | --log-failed]
cz run watch 128
cz run rerun 128 [--failed]
cz run cancel 128

cz workflow run deploy.yml [--ref main] [-f version=1.2 -f dry_run=true]

cz release list
cz release create v1.2.0 [files...] [-t title] [-b text | -F file] [--target main] [--draft] [--prerelease]
cz release upload v1.2.0 files...
cz release publish v1.2.0
cz release download [v1.2.0] [--pattern '*.tar.gz'] [--dir out] [--clobber]

cz pr checkout 7 [--branch name]
```

All take `-R owner/repo` and `--json` like the existing commands.

## Scopes

No scope is missing. Every route below is already open to these:

| Command                                | Scope needed                                                  |
| -------------------------------------- | ------------------------------------------------------------- |
| `cz run list`, `view`, `watch`         | `repo:read`                                                   |
| `cz run rerun`, `cancel`               | `repo:write`                                                  |
| `cz workflow run`                      | `repo:write`                                                  |
| `cz release list`, `download`          | `repo:read` (drafts also need write access to the repository) |
| `cz release create`, `upload`, `publish` | `repo:write`                                                |
| `cz pr checkout`                       | `repo:read` (git fetch), on the fork too when it is private   |

## Server additions

1. **A token can't download a release file.** The API hands out
   `download_url: /{owner}/{repo}/releases/download/{tag}/{name}`, a web route that `gitTransportScopes`
   (`internal/middleware/scope.go`) doesn't list, so any scoped token gets `403 insufficient_scope`, even on a public
   repository. Open `GET` and `HEAD` on that route to the read scopes, as generic package downloads already are. The
   handler still checks `CanRead` and hides drafts, a token's targets apply, and a Workflow token needs
   `contents: read`.
2. **A Run doesn't say what it waits for.** `status: waiting` stands for a fork pull request's Run and for a held
   deployment. Add to the Run `waiting_for`: `fork_approval` or `environment`, left out otherwise. Add to a Job
   `environment`, its resolved name. The Job's `message` ("Waiting for review: production", "Waiting until 14:30 UTC")
   is there already, and `cz` prints it without parsing it.

Not needed: a route for a release by tag (the list holds every release the caller may see), one for a Workflow's
declared inputs (the server checks them and answers per input), and the whole-log download (the paged log API is enough).

## Implementation Decisions

### Output and the terminal

- **Everything `cz` writes to a terminal goes through one filter**, on stdout and stderr, so the existing commands, `cz
  api` and error messages are covered too. It removes whole escape sequences (CSI, OSC, DCS and the like), every other
  C0 and C1 control character except newline and tab, and DEL. Today an issue title with `ESC ]0;…` in it reaches the
  terminal.
- **Log text is filtered wherever it goes**, because `cz run view --log | less -R` ends on a terminal as well. Colours go
  too: a log could otherwise print black on black. Of a line rewritten with `\r`, the last state is kept, as on the web
  page.
- JSON keeps the text as it is: control characters are escaped there. A pipe gets the exact bytes from `cz api`.
- `git` and `$EDITOR` keep the real terminal. Behind the filter they would see a pipe, and vim and git's progress would
  break.
- File transfers stream. The client's 30 s total timeout and 32 MiB response cap stay for JSON calls only.

### Runs

- `list` follows `has_more` up to `--limit`. `--workflow` takes the file name or the full path. `--event` takes the
  API's names, `manual` included.
- `view` shows the Run, its Jobs with status and duration, and each Job's message. `--job` takes an id or a name and
  narrows the log. `--log-failed` prints the failed Jobs only.
- `watch` prints a line whenever a Job changes, and never moves the cursor. It asks every 3 s, and every 15 s while the
  Run is held, one request each time (the budget is 5,000 an hour per user). It waits out a `429` and retries a dropped
  connection five times. It exits `0` for a successful Run and `1` for a failed or cancelled one. Ctrl-C stops watching,
  not the Run.
- **A Run that waits says so**, in `list`, `view` and `watch`, also when other Jobs of it are still running:

  ```text
  deploy   waiting   Waiting for review: production
  Decide in a browser: https://git.example.com/acme/site/actions/runs/128
  ```

  A fork pull request's Run says "needs a writer's approval" the same way. `cz` has no approve command, flag or prompt,
  and `docs/cli.md` says why.
- `rerun` and `cancel` print the server's reason for a refusal.

### `cz workflow run`

- `--ref` defaults to the repository's default branch. A commit SHA or a name starting with `refs/` is refused by the
  server, and `cz` prints its reason.
- `-f name=value` is sent as a string, always. `cz api`'s guessing would turn `version=007` into `7`. The server types
  the values by the Workflow's declaration, and `cz` prints its message for each bad input.
- It prints the new Run's number, its URL and the `cz run watch` command.

### Releases

- `list` marks the latest release, drafts and pre-releases.
- `upload` sends one file per request, checks that every file can be read before the first, and prints the name the
  server stored (it cleans names).
- `download` without a tag takes the latest release, and without `--pattern` every file. It refuses before the first
  byte when a target exists, unless `--clobber`. A file is written under a temporary name, checked against the API's
  SHA-256 and then renamed. A server's file name with a path separator, or `.` or `..`, is refused.

### `cz pr checkout`

- It fetches the head branch: from `origin` when that is the head's repository, else by URL over HTTPS with the token,
  handed over as [cli](../../docs/cli.md#how-cz-gives-git-the-token) describes. So it works from a clone of your own fork
  with `-R upstream/repo`.
- Why not from the base repository: `refs/pull/<n>/head` holds a copy of a fork's commit there, but it is hidden from
  every ref advertisement, and the server offers no fetch by commit id.
- **Nothing local is overwritten.** Every check runs before anything changes. A branch that doesn't exist is created; one
  that exists only moves forward, apart from [decision 5](#5-the-pull-request-was-rewritten-since-the-last-checkout).
  It refuses during a rebase or merge, and when another worktree has the branch checked out. Uncommitted changes stay,
  and git refuses the switch if it would touch them (`git switch -C`, never `--force`).
- The branch tracks the head branch, so `git pull` works. The token is never written to `.git/config`.
- When the fetched tip isn't the pull request's `head_sha` (a closed one whose branch moved on), it says so.
- Branch names come from the server: they are checked with `git check-ref-format --branch` and passed as full refs.

## Decisions (maintainer, 2026-12-25)

The open questions, all answered as recommended.

### 1. Server additions

**Problem.** `cz release download` can't work without a server change, and `cz` can't name what a Run waits for except
by reading message text. **Example.** `curl -H "Authorization: Bearer czp_…"` on a file of a public release answers
`403`, while the same call without a token works. **Decided.** Make both additions above. The alternative for the
download was a new JSON route by asset id, which would leave the `download_url` the API returns broken for tokens.

### 2. Watching a Run that waits for a person

**Problem.** A deployment can wait for up to 30 days. **Example.** A script runs `cz run watch 128 && ./announce.sh`, and
the Run stops at `production` on Friday evening. **Decided.** Keep watching and print what it waits for and where
to decide. `--exit-on-wait` ends with exit code `2` instead, for scripts. The alternative was to always stop there.

### 3. Logs in a pipe

**Problem.** `cz` prints JSON whenever stdout isn't a terminal. **Example.** `cz run view 128 --log | grep error` would
search one line of JSON. **Decided.** `--log` prints plain text in a pipe too, and JSON only with `--json`. It is
the one exception to the rule, like the raw body of `cz api`. `watch` in a pipe prints its progress on stderr and the
finished Run as JSON on stdout.

### 4. A fork you can't read, or that is gone

**Problem.** The head can only be fetched from the fork. **Example.** Bob opens a pull request from a private fork, or
deletes the fork afterwards; the web page still shows the diff, but `cz pr checkout 7` has nothing to fetch.
**Decided.** Refuse and say which of the two it is. The alternative was to advertise `refs/pull/*` to git clients,
as GitHub does. It always works, but undoes a deliberate choice, adds a line per pull request to every fetch, and changes
what a mirror clone copies, so it deserves its own ticket.

### 5. The pull request was rewritten since the last checkout

**Problem.** After a force-push or a server restack, the local branch can't fast-forward. **Example.** You check out #7,
Ada squashes it, and you run `cz pr checkout 7` again. **Decided.** `cz` remembers the commit it left the branch
at (`branch.<name>.czPrHead`). If the branch is still exactly there, you added nothing, so it moves. If you committed on
it, it refuses and suggests `--branch`. The alternative was to always refuse.

### 6. The local branch name for a fork

**Problem.** People often open pull requests from their fork's `main`. **Example.** Checking out Bob's `main` as `main`
would land on your own. **Decided.** `bob/main` for a fork, always, and the plain branch name when the head is in
the repository itself. `--branch` picks another. Alternatives were `pr/7`, or GitHub's rule (the plain name unless it is the
default branch), which also mixes Bob's `fix` with yours.

### 7. `cz release create` with files

**Problem.** Creating a release publishes it at once and sends the `release` webhook, before any file is there.
**Example.** An install script asks for `releases/latest/download/app.tar.gz` during a 200 MB upload and gets a `404`; if
the upload fails, the release stays public without its files. **Decided.** With files, create a draft, upload, then
publish. A failed upload leaves the draft, and the error names the two commands that finish it. That needs
`cz release publish`, which the roadmap page doesn't list. The alternative was to publish first and upload after.

### 8. A release for a tag that doesn't exist

**Problem.** The server creates a missing tag on the default branch without saying so. **Example.** You push `v1.2.0` and
type `cz release create v1.2.O`: the typo becomes a new public tag on `main`. A tag made this way also starts no
`on: push: tags` Workflow, so a release build never runs. **Decided.** Refuse a missing tag unless `--target` is
given, which says "create it there". The alternative was to create it and print a line about it.

## After stream 05

- Every new call uses the `/api/v1` prefix the way `cz`'s existing calls do by then.
- Addition 2 lands on whatever serves `/api/v1`; it only adds fields, so it fits the compatibility rule.
- Check that `pathSegments` and both scope tables read `/api/v1` paths, that runs still page with `has_more`, that the
  release list is still unpaged, and that `cz` still works against a server from before `/api/v1` if 05 promises that.

## Testing Decisions

- **Filter**: a table of CSI, OSC (ended by BEL, by ST and not at all), C1 as UTF-8 and as raw bytes, `\r`, a sequence
  split over two writes, and plain Unicode left alone. One test per path: title, error message, `cz api`, log.
- **Commands**: against `httptest` servers, as `cmd/cz` does now. `watch` uses the fake clock: held then released, held
  while another Job runs, a fork's Run, a `429`, a dropped connection, a re-run while watching, the exit codes.
- **`pr checkout`**: end to end with real git, as `stack_e2e_test.go`: same repository, fork, fork from `main`, `origin`
  is the fork, unreadable and deleted fork, second run after a push, after a rewrite with and without own commits, dirty
  tree with and without overlap, branch in another worktree, during a rebase, detached HEAD. Each refusal leaves refs, index and
  files as they were.
- **Server**: the download route with each scope, a token limited to another repository, a draft, an encoded tag and a
  Workflow token with and without `contents: read`; `waiting_for` for a fork Run, a review and a timer.
- **By hand**: the real `cz` against a throwaway server with a scratch database and a `cz-runner`, never the dev one.

## Out of Scope

- Approving a fork Run or a deployment (ADR 0014).
- `cz run download` for artifacts, `cz workflow list`, prompting for inputs, and choosing a Run without its number.
- Editing and deleting releases, and replacing an uploaded file.
- Pushing to a fork's branch, which is stream 19, and checking out submodules.

## Tickets

| Ticket                                    | Covers                                               | Blocked by |
| ----------------------------------------- | ---------------------------------------------------- | ---------- |
| [01](./issues/01-server-additions.md)     | Token downloads, `waiting_for` and `environment`     | stream 05  |
| [02](./issues/02-safe-output-streams.md)  | The terminal filter, streamed transfers              | stream 05  |
| [03](./issues/03-run-commands.md)         | `cz run list`, `view`, `rerun`, `cancel`             | 01, 02     |
| [04](./issues/04-run-watch.md)            | `cz run watch`                                       | 03         |
| [05](./issues/05-workflow-run.md)         | `cz workflow run`                                    | 03         |
| [06](./issues/06-release-commands.md)     | `cz release`                                         | 01, 02     |
| [07](./issues/07-pr-checkout.md)          | `cz pr checkout`                                     | 02         |
| [08](./issues/08-docs-and-end-to-end.md)  | Full doc pass, real server run, roadmap page         | 03 to 07   |

## Comments
