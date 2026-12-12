# 39: Push mirrors

Created: 2026-12-11
Category: enhancement
Status: done

Spec: [spec.md](../spec.md) (Stream 5: scale and forge depth)

Type: gap · Effort: L · Evidence: verified

## Evidence

- `docs/repo-mirrors.md:5`: "push mirrors are not built yet"; the mirrors spec sketches them under "Later: push mirrors"

## User impact

Teams that keep a GitHub copy or an off-site backup have to script it.

## What to build

- [x] Reuse the pull-mirror scheduler, lease and encrypted credentials
- [x] Settle the spec's open question on divergent refs first

## Design (triage, 2026-12-12)

Follows "Later: push mirrors" in [the mirrors spec](../../2026-10-06-repo-mirrors/spec.md).

- **Divergent refs (the open question): a per-mirror `keep_divergent_refs` toggle, off by default.** Off is `git push
  --mirror` for branches and tags: `+refs/heads/*`, `+refs/tags/*`, `Prune: true`, so the remote always equals Cloudzilla.
  On pushes without `+` and without prune: a remote ref that isn't an ancestor of ours is left alone, the rest still
  update, and the sync records "N refs diverged: a, b" in `last_error` without counting as a failure. A mirror is a
  backup copy, so overwrite is the safe default; the toggle serves remotes where someone else also pushes.
- **Table** `push_mirrors`: `id`, `repo_id` (CASCADE), `remote_url`, `auth_username`, `auth_token_enc`,
  `keep_divergent_refs`, `sync_on_push`, `interval_seconds`, `next_sync_at`, `lease_until`, `last_sync_at`,
  `last_success_at`, `last_error`, `consecutive_failures`, `created_by`, timestamps. Several per repo (cap 10).
- **Reuse** the pull-mirror scheduler (lease, backoff), the SSRF guard on the URL, `secretbox` token sealing and the
  `mirror.*` limits. HTTPS remotes only, as for pull mirrors.
- **Triggers** with `sync_on_push`: receive-pack (HTTP/SSH), web commits, PR merges, and a pull-mirror sync set
  `next_sync_at = NOW()`; the scheduler does the push, never the request path.
- **UI**: a "Push mirrors" card in repo settings (admins): add, edit, "Sync now", delete, last status. Mock updated.
- **Out of scope**: LFS objects, wiki, SSH remotes, notes and other refs, pack-size caps (go-git builds the pack in
  memory: documented).
