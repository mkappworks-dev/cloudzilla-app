# 15. Actions are resolved by the server, and the Job is the security boundary

Status: accepted, 2026-12-25

## Context

`uses:` lets a Workflow run code its author did not write: an action on a Step, or a whole Workflow on a Job. That code
can change after the caller has read it, can come from another host, and runs beside the caller's secrets.

Every Step of a Job is a `docker exec` into one container as one user. A process that one Step leaves behind can read
the environment of the next. So nothing inside a Job can be kept from an action that runs in it.

## Decision

- **The Job is the boundary.** An action is handed only what its caller passes in `with:` and `env:`, and `secrets.*`
  and `github.token` fail the parse inside one. That prevents accidents. It does not contain a hostile action, and the
  docs say so. A called Workflow runs in Jobs of its own, so there the limit is real: the server sends those Jobs only
  the secrets the caller mapped.
- **Composite only.** An action is a list of shell Steps. Node and container actions fail with a message that names the
  runtime.
- **The server resolves, the runner runs.** The server fetches, parses and expands `uses:` when it creates the Run, and
  never executes any of it. The runner downloads an action's files from the server. One allowlist, one address guard and
  one stored copy cover every runner.
- **A bare name is never another host.** `owner/repo@ref` is a repository on this Instance. An outside source needs its
  `https://` address and a match in `ci.allowed_action_sources`, which only the operator sets and which is empty by
  default. In a file fetched from outside, a bare name means the host the file came from.
- **Pinning follows ownership.** A repository of the same owner as the Run's may be named by branch, tag or commit. Any
  other takes a full commit SHA that a branch or tag of the named repository reaches, at every level of nesting. The Run
  stores what it resolved, and a re-run uses it again after checking access again.
- **A Job with an environment takes commits only.** An environment's branch rule checks the ref of the Run, so a tag in
  a sibling repository would be a way round it. There even the same owner's actions and Workflows need a full SHA.
- **Private stays with the owner.** A private repository's actions and Workflows work only in private repositories of
  the same owner, after an admin of the source turns that on.
- **Nothing raises access.** The calling Job's `permissions` are the ceiling of a called Workflow. One from another
  owner gets no `secrets: inherit`, no environment, and caches of its own.
- **The Workflow token cannot change an action file**, as it already cannot change a Workflow file.

## Considered options

- **Node actions.** They are most of what is published for GitHub. They need `node` in the Job's image, `GITHUB_ENV`,
  pre and post hooks and GitHub's tool and cache services. The common ones (checkout, cache, artifact upload) are built
  into Cloudzilla already. They can be added later without changing this decision.
- **Container actions.** The Dockerfile form means `docker build` on the runner host, whose `RUN` lines run as root
  without the Job container's flags. A Job can already choose its own image.
- **The runner fetches.** That needs no storage on the server, but every runner would need egress, an allowlist and a
  credential for private actions, and the server could not check or show the Steps before the Job starts.
- **A bare name means github.com**, as on GitHub. Workflows would paste over unchanged, but the Instance's own
  repositories would need the longer form, and every bare name would leave the Instance.
- **Tags for every source.** A tag moves. Its owner, or whoever takes over that account, could change what every caller
  runs with its secrets.
- **Any commit the host will serve.** A host can serve a fork's commit under its parent's name, so a pinned SHA would
  not prove whose code it is.

## Consequences

Few GitHub actions run unchanged, and outside sources serve composite actions and reusable Workflows. Updating a pinned
action is an edit to the Workflow. The server stores third-party files, bounded in size and age. The checks on a SHA can
need a repository's history, so a very large one may work only when pinned to the tip of a branch or tag.
