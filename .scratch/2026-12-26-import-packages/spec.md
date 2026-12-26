# Import packages

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent

Follows [import-metadata](../2026-12-25-import-metadata/spec.md) and
[import-discussions](../2026-12-26-import-discussions/spec.md). Their rules for the job, address guard, side effects,
limits, report and retry apply unchanged; this spec lists only what differs. Docs:
[repo-import](../../docs/repo-import.md), [package-registry](../../docs/package-registry.md).

| Branch                 | Worktree                          | PR title                                                             |
| ---------------------- | --------------------------------- | -------------------------------------------------------------------- |
| `feat/import-packages` | `.worktrees/feat+import-packages` | `feat(import): bring container images and generic packages`          |

Written against `main` at `fe584d37`, which has import-discussions (#497). The next migration number is 205; check it
again when the work starts.

## Problem Statement

A project that moves from GitHub or GitLab leaves its container images and package files behind. Deployments keep
pulling from the old host, so the old project can't be closed.

## Solution

A sixth import option, Packages. It copies the container images of github.com (GHCR) and GitLab, with the same digests,
and GitLab's generic packages. The report counts every other package type as left out.

## User Stories

1. As an importer, I want my tagged images here under the same digests, so that deployments change only host and owner.
2. As an importer, I want my GitLab generic packages here, so that download scripts keep working after a URL change.
3. As an importer, I want to know which packages didn't arrive and why, so that I can move them by hand.
4. As an importer, I want to stop, resume or retry without duplicates or repeated downloads of finished layers.
5. As an importer, I want a private image never to become public unnoticed.
6. As an importer, I want my token sent only to the host I named and that host's own registry sign-in.
7. As an operator, I want a cap on what one import can store, and package quotas to hold.
8. As a user, I want nobody to reach my private layers by naming their digest in a fake source.

## Implementation Decisions

### Access

- **GitHub** needs a classic token: GitHub Packages takes no fine-grained one. A private source needs `repo` and
  `read:packages`; a public one needs `read:packages`, plus `public_repo` for discussions. There is one token field.
  Ticking Packages changes the steps and the link in the form, and a retry form of such a job shows the same steps.
  Without Packages the fine-grained token stays the recommendation. The form says that `repo` reaches every repository
  of that person, and that an organization with SAML has to authorize the token.
- **GitLab** needs `read_registry` besides `read_api` and `read_repository`.
- **Check.** With Packages ticked, the check asks for one page of container packages (GitHub) or registry repositories
  (GitLab). GitHub refusing it fails the import before anything is created, and the message names the scope. On GitLab a
  refusal can also mean that the registry is off, so it becomes a line in the report instead.

### Where the token goes

This extends the rule "only to the origin of the clone URL and of the API". The person's token goes to one more place,
an address that Cloudzilla knows itself and never takes from an answer:

| Source     | Sign-in that gets the person's token        | Registry that gets only the registry token              |
| ---------- | ------------------------------------------- | ------------------------------------------------------- |
| github.com | `https://ghcr.io/token`                     | `https://ghcr.io`                                       |
| GitLab     | `<origin of the clone URL>/jwt/auth`        | the host in the `location` of the project's image list  |

- The sign-in answers a **registry token**: minutes long, `pull` only, for one image. It stays in memory, is never
  logged, and is renewed before it expires and once after a `401`.
- The realm in a registry's `WWW-Authenticate` header is ignored. A realm is just an address in an answer, and following
  it would send the token wherever the registry says.
- The sign-in follows no redirect. The person's token is never sent to a GitLab registry host, not even to one that the
  GitLab API names.
- The registry token goes only to the exact origin (scheme, host, port) of the registry. Layers are served through
  redirects to storage hosts (`pkg-containers.githubusercontent.com` for GHCR); those get neither token. Go's own rule
  would still send it to a subdomain, so the import guard strips it, as it does for the API.
- Sign-in, registry and storage hosts go through the same guard: address check in the dialer, at most 5 redirects, never
  from `https` to `http`, capped bodies, no proxy. A registry host is contacted over `https` only, unless
  `import.allow_local_networks` is on and the source is `http`.
- Signed storage URLs count as secrets: no log, report or error text shows them.
- Each of the three has its own request context and its own list of origins that may get a token, so that no code path
  holds one list with all of them.

### Which packages

- **GitHub.** Packages belong to an owner. The import lists the packages of the source repository's owner and takes those
  whose `repository` has the source's ID. One that isn't linked to the repository isn't brought and can't be reported;
  the form and the docs say so. Only `github.com`: the container registry of GitHub Enterprise Server is a preview, so
  there the form hides the option and the API refuses it.
- **GitLab.** All registry repositories and packages of the project.
- **Left out.** npm, Maven, RubyGems, NuGet and `docker` packages of GitHub, and every GitLab type but `generic`, are
  one left-out line per type with a count, such as "3 npm packages". A type that can't be listed is a problem line.
- **Visibility.** Packages here have the visibility of their Repository. If the Repository here is public, a package that
  isn't public at the source is a problem ("It is private at the source and this repository is public") and doesn't
  arrive, unless the source repository itself is private and the importer confirmed making it public. GitHub names the
  visibility (`internal` counts as private). For GitLab, it is public if the same list answers without a token. The
  Repository's visibility is read again before each image and file.

### Names

- An image keeps its name under the new owner: `ghcr.io/acme/worker` becomes `{host}/ada/worker`. GitLab's
  `group/app` and `group/app/worker` become `ada/app` and `ada/app/worker`.
- If the first segment is the source repository's name, it becomes the name of the Repository here, so that an import
  renamed to `app2` doesn't claim `ada/app`. Names are lowercased.
- **Linking** follows [ADR 0005](../../docs/adr/0005-image-path-has-no-repository-segment.md), with the source's link in
  the place of the label: a Repository of the owner named like the first segment wins, so if that is another one, the
  image is a problem. A name that isn't under the Repository's own needs `CanManage`. The image's own label is ignored.
- A name that is taken, or not valid here, is a problem naming the path, and nothing is renamed to make it fit. The
  message is the same for a taken name and another Repository's name, since the importer may not be able to see it.
- An `import_items` row keeps the package's ID. A renamed Repository therefore doesn't lead a retry to a second package,
  and a package deleted or re-linked here isn't written to again.
- **Generic packages** keep name, version and file name. Our names allow no `+` or `~`, so such a file is a problem. A
  name that another Repository of the owner uses is a problem.

### Images

- **Every tag** arrives, with everything its manifest names: for an index, each platform and its attestations. Bytes are
  stored as received, and every digest is computed here and compared, so digests stay identical.
- **Signatures and other referrers.** GHCR and GitLab.com answer `404` to the referrers API, so clients publish them
  under tags (`sha256-<hex>`, `sha256-<hex>.sig`). They arrive as tags like any other, and those with a `subject` are then
  found through our referrers API too.
- **Untagged manifests** that no tag leads to aren't brought: GitLab can't list them, and GitHub's list doesn't tell
  them from the parts of a multi-platform image.
- **Order.** GitHub: newest version first. GitLab: `latest`, then names in descending order, because only a request per
  tag would tell the date. Dates are read as each tag is imported.
- **An image arrives whole or not at all.** Its manifests, tag and `import_items` row are written in one transaction,
  after all layers. A missing part at the source, a wrong digest or size, a digest that isn't sha256, a manifest over 4
  MiB or in another format (Docker schema 1), and a layer over `registry.max_blob_bytes` are problems of that tag.
- An image may have at most 1000 manifests, 64 MiB in total and 4 levels, since the source may be hostile.
- **Foreign layers**, which carry `urls`, aren't fetched, and those URLs are never requested. The manifest keeps them, as
  after a push.
- **Moving tags.** The rule that leaves out what the source got after the start doesn't apply to tags: a tag that moved
  meanwhile has lost its old image, so the import brings what it finds. A finished tag isn't read again.
- A tag that someone pushed here meanwhile stays. With another digest, the imported one is a problem.
- With `registry.enabled: false` images are one problem line; generic files arrive.

### Layers

- A layer streams to the registry's spool, is hashed there, and is put on the `Backend` only when digest and size match
  the manifest's. A broken transfer goes on with a `Range` request, up to 3 times; an answer without `206` starts
  the file again. After a restart a half-copied layer starts again, and finished ones are kept.
- **Dedupe.** A download is skipped only for a layer that a package of this Repository already links. One that exists
  elsewhere on the Instance is downloaded, checked and then stored once. Without this, a fake source could name the
  digest of someone's private layer and get it without having it.
- **Garbage collection.** A new image starts as a pending package of the importer, so a cancelled import leaves nothing
  but what the sweep removes. Its expiry is moved to at least 3 hours ahead at the start of each layer (a layer may take
  2). The transaction that writes an image locks its link rows and renews their grace; if the sweep took one, that layer
  is fetched again. The first image links the package; one of which nothing arrived is dropped at once.
- An import doesn't count toward a user's upload sessions, bytes in flight or pending packages, so it can't block their
  `docker push`. Its import slot is its limit: one layer at a time.

### Limits

- `import.max_package_bytes`, default 50 GiB, `0` = none: what the packages of the Repository may hold, each layer
  counted once. It is computed from the rows, so a retry goes by the same number.
- Before the first download of an image, its missing layers are added up and checked against this limit and against the
  package quota of the owner. The first image or file that doesn't fit ends the package stages with one line in the
  report. A retry after raising the limit goes on.
- `packages.max_file_bytes` bounds a generic file. `import.max_records` counts packages, tags and files.

### GitLab generic files

- They are read through the API, with the token stripped from redirects to object storage, and checked against the
  SHA-256 that the API names when it names one.
- GitLab allows several files of one name in a version. The newest arrives, the others are left out and counted.
- Hidden packages aren't listed and don't arrive. Files uploaded after the start are left out.
- A file that is here already with the same SHA-256 counts as arrived, which covers a stop between writing it and
  recording it.

### Dates, people, side effects

- Packages, manifests, tags, versions and files get the source's dates, never later than now. `package_blobs.created_at`
  must not: the sweep counts its grace from it.
- **No publisher.** Neither source names a person for a tag or file in a usable way, so publisher and uploader are empty,
  there is no Outside author and nothing to claim. The importer isn't shown as publisher.
- Download counts start at 0; no API names them. Reading during an import counts as no pull.
- No webhook, notification, activity or Run.

### Job, report and API

- Two stages at the end, after people, so that offers don't wait for downloads: `images`, `package_files`. The cursor is
  the page of the package list. Between images the job re-reads the Repository and the importer's rights.
- Item kinds `package`, `package_tag`, `package_file` and `package_limit`, and `package_link`, which keeps a package's ID
  and isn't reported. The status page shows "Image tags" and
  "Package files" rows. A problem names the package and tag.
- `include` of `POST /api/v1/imports` gains `packages`, `imports` gains `with_packages`, and the report gains these
  kinds. Nothing else changes ([ADR 0016](../../docs/adr/0016-api-v1-only-gains-and-removals-are-announced-two-releases-ahead.md)).
- Like the other options it needs a token and excludes a mirror.
- The confirmation for a private source and a public Repository names packages when they are ticked.

## Accepted costs

- With Packages, a GitHub import holds a classic token, sealed as before, that can write to all repositories of that
  person.
- A GitHub package that was never linked to the repository is missing without a line in the report.
- With a limit, GitLab tags are cut in name order, so `v10` can be missing while `v9` arrived.
- An index with one platform deleted at the source doesn't arrive, as our registry would refuse the same push.
- A large import holds one of the server's 3 import slots for hours.
- Semantic versions with a build part (`1.0.0+5`) don't arrive as generic packages.
- A repository already imported can't get its packages afterwards.

## Checked and not checked

Read in the official docs or tried without a login on 2026-12-26:

- GitHub Packages supports classic tokens only; listing needs one also for public packages (`401`). `package_type` is
  required; a package has `visibility` and `repository`, and no download count or author.
- GHCR: token from `https://ghcr.io/token`, layers by `307` to `pkg-containers.githubusercontent.com`, which answers
  `Range` with `206`; referrers `404`; layers up to 10 GB, twice our default limit.
- GitLab.com: realm `https://gitlab.com/jwt/auth`, `location` with the registry host, the image list of a public project
  without a token, referrers `404`. Registry tokens live 5 minutes on self-managed servers and 15 on GitLab.com.

Not checked, because they need an account or are not documented. The ticket that builds on one settles it first:

- Whether `ghcr.io/token` looks at the user name. The import sends the login that the token belongs to, as GitHub's docs
  do. GitLab ignores the name for a personal token (`lib/gitlab/auth.rb`), so `oauth2` stays.
- What GitHub answers to a fine-grained token on the package list, and whether `scopes` in the link to
  `/settings/tokens/new` still fills in the form.
- Whether GitHub's version list names every tag and is sorted by date. If it isn't sorted, sort here.
- Whether `read_api` is enough to download generic files: the scope page says so, the generic packages page names only
  `api`. Whether a project token with `read_api` may list registry repositories: the scope page speaks against it.
- Which of several files of one name GitLab serves by name. Compare with the SHA-256 of the newest.
- Rate limits of GHCR and the GitLab registry. The existing handling of `429` and `Retry-After` applies.

## Testing Decisions

Test what a user or client sees, at the seams the earlier imports use: the import service against fake servers and the
test database, with a fake registry added to them, and the router for form and API. The registry's own read path checks
that an imported image can be pulled. Fakes for API, sign-in, registry and storage run on different origins and record
the headers they get. No test uses the network.

Cover: digests of an index with attestations; a referrer found through our API; each token seen only where it may go,
with a lying realm, a redirecting sign-in and a private address as registry; a digest of someone else's private layer; a
private package into a public Repository; name conflicts; the sweep during an import with a short grace; a stop inside a
layer, between layers and before the item row, compared with an uninterrupted run; limits, quota and a retry after
raising them; unchanged counts in the side-effect tables; light and dark at 1440, 820 and 390 on mocks and pages. By
hand before the PR: a public GHCR and a public GitLab.com image, then `docker pull` by digest.

## Out of Scope

Other package types, GitHub Enterprise Server and GHE.com, a second token field, untagged manifests, choosing packages or
tags, keeping packages in sync, a server-to-server copy for existing repositories, showing signatures.

## Decisions (maintainer, 2026-12-26)

1. Packages are their own spec and PR, after discussions. Container images and GitLab generic packages only; other types
   are counted as left out.
2. One classic GitHub token when Packages is ticked, no second field.
3. An image keeps its name under the new owner.
4. All tags, up to `import.max_package_bytes`, 50 GiB by default.

## Tickets

One branch and one PR, with commits per ticket.

| Ticket                                                  | Blocked by |
| ------------------------------------------------------- | ---------- |
| [01](./issues/01-registry-writes.md) Registry writes    | none       |
| [02](./issues/02-registry-client.md) Registry client    | none       |
| [03](./issues/03-github-images.md) GitHub images        | 01, 02     |
| [04](./issues/04-gitlab-images.md) GitLab images        | 03         |
| [05](./issues/05-gitlab-generic.md) Generic packages    | 04         |
| [06](./issues/06-limits-and-retry.md) Limits and retry  | 05         |
| [07](./issues/07-pages-mocks-docs.md) Pages, mocks, docs | 06        |
