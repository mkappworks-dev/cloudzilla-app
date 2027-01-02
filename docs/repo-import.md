# Repository import

`/repos/import` copies a Git repository from another host into a new Cloudzilla repository: every branch and tag, with
HEAD on the source's default branch. [LFS objects](./git-lfs.md#import-and-pull-mirrors) are copied after the history.
From GitHub and GitLab it can also bring issues, pull requests, the wiki, releases and packages, and from GitHub
discussions. This page calls these the records. Nothing follows the source afterwards unless the copy is created as a
[pull mirror](./repo-mirrors.md), and a mirror brings no records.

## What arrives

| Option        | Brings                                                                                                                                                                                     |
| ------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| Issues        | Title, text, state, close reason, dates, labels, milestone, lock, up to 3 pins, comments. GitLab confidential issues become private issues                                                 |
| Pull requests | The same, with the diff, each reviewer's last verdict, review summaries and Review threads. GitLab merge requests become pull requests                                                     |
| Wiki          | The pages with their history, and up to two commits by the importer that [fit names and links](./wiki.md#imported-wikis)                                                                   |
| Releases      | Notes, tag, dates, draft and pre-release flags, and the files, within `release.max_asset_bytes`, `release.max_assets` and the owner's quota. A release without its tag here isn't imported |
| Discussions   | From GitHub only. Title, text, dates, labels, lock, replies and the accepted answer. See [below](#discussions)                                                                             |
| Packages      | Container images from github.com and GitLab, and generic packages from GitLab. See [below](#packages)                                                                                      |

With any of these, the About section arrives too: description and topics, and from GitHub the website and license. It
fills only what is empty here, once per repository, so a retry doesn't bring back what was removed. An import of the
code alone asks the source's API nothing and has no About section.

- **Numbers** are kept. `repositories.number_floor` holds the source's highest issue, pull request or discussion number.
  New ones start above it, so that an old `#41` never points at something new. People can open issues during the import.
- **References.** GitLab's `!12` and full URLs of the imported repository's issues, pull requests and discussions become
  local links, outside code. `#12` already works. Closing keywords in imported text close nothing.
- **Images** that the source hosts are copied into attachments, at most 100 per text. A link to a file of the repository
  is read from the clone, and in a pull request from its head when the branch is gone. Any other address in a text is
  left as it is and never requested.
- **Length.** A title over 256 characters or a text over 1 MiB is shortened, with a link to the original.
- **Side effects.** Records are written by `ImportItemStore`, not through the services that people's actions use. They
  cause no notification, email, mention, subscription, webhook, activity, contribution count or Run.
- **After the start.** What the source got after the import was started is left out, also by a retry. Image tags are the
  exception: a tag that moved has lost its old image, so the import brings what it finds.

### Pull requests

The clone also fetches `refs/pull/*/head` (`refs/merge-requests/*/head` on GitLab) into `refs/pull/<n>/head`. An open
pull request whose head branch arrived is an ordinary one, unless the branch is named like a commit SHA or a full ref.
Any other reads its head from that ref and shows the source's repository as a head that is gone. It can be reviewed,
merged and closed, but not pushed to or reopened, and it starts no Run. Imported pull requests join no Stack.

The base of an open pull request has to be a branch here, by the same rule for its name. One whose base is anything else
isn't imported, and the report names it. A merged or closed pull request arrives with any base.

Imported verdicts never count toward a merge, before or after a [claim](#outside-authors). Neither do verdicts from the
account offered a pull request's [Outside author](#outside-authors).

### Discussions

- **Categories** are the same for every repository here. One with the same name is used. Otherwise an answerable
  category becomes Q&A and any other becomes General, and a label carries the original name.
- **Closed.** A discussion can't be closed here. One that was closed at the source without an answer arrives locked.
- **Answer.** Only a top-level reply can be the answer here, so a nested one that was accepted moves to the top level.
- **Hidden and deleted comments** are not brought. One with replies under it, or that is the answer, keeps its place
  with a note instead of its text and author. Hidden comments are counted in the report.
- **Polls** lose their options and votes; the text arrives, and the report counts them.

### Packages

- **Images** arrive with every tag, newest first from GitHub, and with everything a tag's manifest names: each platform,
  attestations, and signatures that are published under tags. Bytes are stored as received, so the digests stay the
  same. An image arrives whole or not at all, and never replaces a tag that is here already.
- **Names.** `ghcr.io/acme/worker` becomes `{host}/ada/worker`, and GitLab's `group/app/worker` becomes
  `ada/app/worker`. When the first part is the source repository's name, it becomes the name of the Repository here. A
  name that is in use, or belongs to another Repository of the owner, is reported and nothing is renamed to make it fit.
- **Image dates.** The tag with the newest date shows as the latest. From GitHub, that is the date of the version.
  GitLab names the build date of a single-platform image and none for a multi-platform one. The multi-platform one gets
  the newest build date in the configs of its images. A build date before 2013 or in the future is ignored, because
  reproducible builds write 1970 or 1980. A tag left without a date gets the one of GitLab's image repository. A retry
  doesn't change the date of a tag that is already here.
- **Generic packages** of GitLab keep name, version, file names and dates, and are checked against the SHA-256 that
  GitLab names. Of several files with one name in a version, the newest arrives. Names here allow no `+` or `~`.
- **Which.** From GitHub, the packages of the repository's owner that are linked to the repository. One that isn't
  linked can't be told from the owner's other packages, so it is missing without a line in the report. From GitLab, all
  of the project's. The registry of GitHub Enterprise Server isn't supported.
- **Visibility.** A package is as visible as its Repository. One that isn't public at the source doesn't arrive in a
  public Repository. The exception is when the source repository is private too and the importer confirmed publishing
  it.
- **People and counts.** No publisher is shown, and download counts start at 0.
- **Not brought:** npm, Maven and other package types, which the report counts, and images that no tag leads to.
- **Limits.** Before the first download of an image its missing layers are checked against `import.max_package_bytes`
  and the owner's [package quota](./package-registry.md#quotas-and-limits). The first one that doesn't fit ends the
  import of packages, and a retry after raising the limit goes on. A layer over `registry.max_blob_bytes` and a file
  over `packages.max_file_bytes` don't arrive. With `registry.enabled: false` no images do.

### Outside authors

Someone from the source is an Outside author ([ADR 0017](./adr/0017-outside-authors-are-ghosts-until-claimed.md)). Their
work shows their login and "imported from github.com", without a link, whatever accounts exist here. The rows belong to
the [ghost user](./access-control.md#the-ghost-user), with `imported_author_id` pointing at `imported_authors`. A name
in the text such as `@alice` is not a mention.

- **Offer.** At the end of an import, a name is offered to the account that has verified the public email address of the
  source's profile. The importer is offered the name their token belongs to. The address is compared once and not kept.
  An address verified later matches nothing until a retry.
- **Claim.** Account settings → Imported contributions lists the offers, and the tag on a record says "This may be you".
  Claiming moves every record of that name in that repository to the account. It can be undone there. Offers are shown
  only while the account can read the repository.
- **Rights.** A claim gives an author's rights, which include reading that person's private issues. Its proof is the
  email address on the source's profile, which the source vouches for.
- **Own pull requests.** The account a name is offered to is the author of its pull requests from the offer on. That
  holds before a claim, after an undo and after a dismissal, which only hides the offer. The account can comment but not
  approve or request changes. Verdicts it gave before the offer stop counting, and a claim dismisses them on pull
  requests that aren't merged. An account offered a name by mistake loses its verdict on those pull requests too.
  Nothing here tells "not me" from an author who wants to approve their own work. Someone whose name was never offered
  can't be recognised.
- **Later.** Deleting the account gives the records back to the Outside author. Claims, dismissals and undos are in the
  audit log.

### Not imported

- Reactions, projects and polls
- Packages of other types
- CI runs, secrets and variables (workflow files come with the code)
- Assignees and requested reviewers
- Branch protection
- Forks, stars and collaborators
- GitLab internal notes, which are counted in the report

An existing repository can't be the target.

## Flow

1. The form posts to `/repos/import`, or a client to [`POST /api/v1/imports`](./api-reference.md#repository-imports).
   The job is a row in `imports`, and the browser goes to `/repos/import/{id}`.
2. **Check**, only with records: the token, whether the source is private, and its highest numbers. A token that may not
   read discussions, or packages on GitHub, fails it when they were asked for. A failure creates nothing. A private
   source with a public repository here pauses the job until someone confirms it.
3. **Clone** into `<git.repos_root>/.import-tmp/<job id>`: only branches, tags and the pull request heads are fetched,
   and the `origin` remote is removed.
4. **Publish.** `RepoService.CreateFromImport` re-checks the user's right to the owner, claims the name, inserts the row
   and renames the clone into place. From here on people can use the repository, and nothing that follows deletes it.
5. **Records**, in stages: labels, milestones, issues, pull requests, comments, reviews, discussions, discussion
   replies, releases, wiki, people, images, package files. The repository shows a banner meanwhile.

After the publish, every import goes on in the background. It fills the search index and the dependency graph, and
counts the commits of people who have an account here.

There are two ways back to the status page. `/repos` has an Imports button for the user's own unfinished and paused
imports. It also covers those that ended in the last 7 days, until the importer opens their status page
(`imports.seen_at`). The repository's About section says "Imported from …" to the importer and its admins, for good. The
duration on the status page is that of the last run: a retry sets `imports.started_at` again.

The status page polls every 2 s. It opens the repository by itself only when no records were asked for and nothing went
wrong. It is a 404 to anyone but the importer and the repository's admins.

### Jobs

- **Slots.** 3 imports run at once per server; the others are `queued`. A user may have 5 that are `queued`, `running`
  or `waiting`.
- **Lease.** A worker renews its lease every 10 s. After a restart, or a minute without renewal, another worker takes
  the job. A clone starts again, and records go on at the page the job had reached.
- **`import_items`** has a row per record, written in the same transaction. It keeps a resumed or retried job from
  writing anything twice, and from bringing back what was deleted here.
- **Rate limits.** The job waits as long as the source asks. For more than 30 s it is `waiting` and frees its slot. A
  `403` without any sign of a limit means the token may not read that, and goes into the report.
- **Paused** means that the job needs a person: the source refused the token or kept failing, the time ran out, or the
  importer lost write access. After 7 days it ends, and what arrived stays.
- **Cancel** before the publish creates nothing. Later it keeps what arrived.
- **Kept.** A job lives as long as its repository. Without one it is deleted a day after its end, and a user keeps at
  most 20 of those.

### Report and retry

The status page counts each kind, out of the total where the source names one. The check reads the totals, for display
only: one that can't be read is left out and holds nothing up. A row that is done drops its total, since records are
also left out on purpose or change at the source during the import.

| Total for                         | GitHub | GitLab                                 |
| --------------------------------- | ------ | -------------------------------------- |
| Labels, milestones, issues, pulls | yes    | yes, up to 10,000 (GitLab's `X-Total`) |
| Releases                          | yes    | yes                                    |
| Discussions                       | yes    | not imported                           |
| Image tags                        | no     | yes                                    |
| Everything else                   | no     | no                                     |

The page also lists what is missing, with the reason and a link to the source (the first 500). Anyone who can see a
paused, cancelled or incomplete import and has write access without admin mode can retry it, with a token of their own.
The retry reads the source again and adds only what is missing. It never overwrites an edit made here. Images in a wiki
are tried only once.

## Security

- Only `http` and `https` URLs are accepted. go-git treats a bare path or `file://` URL as a repository on the server's
  own disk.
- A URL longer than 2048 bytes, or with a query string, is refused. A URL with a query could never clone, because go-git
  appends `/info/refs` after the query. A `?token=` secret in it would reach the audit log, the logs and the status
  page. The job and its audit row keep the URL, so the length is bounded.
- **Token.** Credentials go in their own fields, never the URL. The token is sealed with `security.secret_key` for the
  life of the job, and erased by the same statement that ends, pauses or cancels it. Without a key it stays in memory,
  and a restart pauses the job. It is never logged or shown. With an `http://` source it is refused unless
  `import.allow_local_networks` is on.
- **Where the token goes.** Only to the origin of the clone URL and of the API: `api.github.com`, `<origin>/api/v3` or
  `<origin>/api/v4`, and with Packages to the registry's sign-in: `https://ghcr.io/token` or `<origin>/jwt/auth`. A
  redirect or a next page elsewhere doesn't get it, and neither does an address named in a text.
- **Registries** get no token of the person, only one that the sign-in answers: minutes long, for reading one image. The
  sign-in's address is never taken from an answer, and it follows no redirect. The registry of a GitLab server is the
  host its image list names, asked over `https` unless the source is `http`. Storage hosts that layers are redirected to
  get no token at all, and the `urls` of a layer are never requested.
- **Layers** are downloaded unless a package of the same Repository has them. A digest alone is not enough to get a
  layer that someone else stored on this instance.
- **Address guard.** The Git client, the API, images, release files and the wiki use the same guard, redirects included.
  The dialer resolves the host itself, refuses the addresses listed in [webhooks](./webhooks.md), then connects to the
  vetted IP. Those addresses are loopback, private, link-local, multicast, unspecified, reserved, CGNAT, and their NAT64
  and 6to4 forms (`blockedIP` in `internal/service/netguard.go`). API and file requests follow at most 5 redirects, and
  never from `https` to `http`. `import.allow_local_networks: true` turns the address check off, for importing from a
  server on your own network.
- Requests carry the user agent `Cloudzilla` and nothing about the instance, the user or the repository.
- Imports ignore `HTTP(S)_PROXY`.
- Response bodies are capped by kind, so one hostile source can't make an import hold gigabytes in memory. The pack is
  capped at `git.max_pack_bytes`, and each object in it, unpacked, at `git.max_object_bytes`. The `info/refs` ref
  advertisement is capped at 64 MiB and an API answer at 32 MiB. An image manifest is capped at 4 MiB, and all of one
  image's at 64 MiB. A non-2xx body is cut off at 64 KiB, since it is only used as error text. If you set either key to
  `0`, only its own cap is off. Crossing the pack, object or ref cap fails the import, and the message names the cap. So
  does a repository that takes more than the owner's [storage quota](./configuration.md#quotas) leaves.
- Each accepted import is written to the audit log as `repo.import` with the source URL, whether or not the clone later
  succeeds. A cancel is `repo.import.cancel` and a retry `repo.import.retry`.
- Personal access tokens and OAuth-app tokens are refused on every import route. Only a session (the cookie, or the
  login JWT as Bearer) can start, read, cancel or retry an import. The owner is in the request body, which the
  token-target check (based on the URL path) can't see.

## Tokens to create at the source

- **GitHub:** a fine-grained token with read access to Contents, Discussions, Issues and Pull requests of the
  repository, or a classic token with the `repo` scope. For a public repository, a classic token with no scopes is
  enough, or one with `public_repo` for discussions. With Packages only a classic token works, with `repo` and
  `read:packages`; for a public repository without `repo`. An organization with single sign-on has to authorize it.
- **GitLab:** a personal or project access token with the `read_api` and `read_repository` scopes, and `read_registry`
  with Packages.

The form and the retry form list the steps, with links that open the source's token page with the access filled in.

For any host other than `github.com` and `gitlab.com` the form asks which of the two it runs.

## Configuration

| Key                           | Default  | Meaning                                                                                |
| ----------------------------- | -------- | -------------------------------------------------------------------------------------- |
| `import.allow_local_networks` | `false`  | Allow sources on private networks                                                      |
| `import.timeout`              | `30m`    | Time limit for the check and the clone                                                 |
| `import.metadata_timeout`     | `24h`    | Time limit for the records, waits included (`0` = none). Past it the job pauses        |
| `import.max_records`          | `200000` | Most records one import reads, those it leaves out included (`0` = no limit)           |
| `import.max_package_bytes`    | 50 GiB   | What the packages of the Repository may hold, each layer counted once (`0` = no limit) |
| `git.max_pack_bytes`          | 2 GiB    | Also caps the pack one import downloads (`0` = no cap)                                 |
| `git.max_object_bytes`        | 100 MiB  | Largest file, unpacked, that an import accepts anywhere in the history (`0` = no cap)  |
