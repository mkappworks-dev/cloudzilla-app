# 02: Lift the 15 s server deadlines for git smart-HTTP and archive downloads

Created: 2026-12-11
Category: bug
Status: done

Spec: [spec.md](../spec.md) (Stream 1: lock the doors)

Type: bug · Effort: S · Evidence: verified in code and against net/http semantics; not reproduced live

## Evidence

- `cmd/server/main.go:184-185` sets `ReadTimeout`/`WriteTimeout` from config, `15s` by default (`internal/config/config.go:409-410`)
- LFS, registry, release assets, packages, CI logs/artifacts and exports lift them (`liftDeadlines` in `registry_blob_handler.go`, `extendDeadlines` in `release_asset_handler.go`)
- `internal/handler/git_http.go` (upload-pack, receive-pack), `DownloadArchive` in `repo_files_handler.go` and `GistArchive` in `gist_social_handler.go` never do

## User impact

An HTTP clone, fetch or push that takes more than 15 s is cut off, and a large zip download arrives truncated after a 200. SSH is unaffected, so this is easy to miss.

## What to build

- [x] One shared deadline helper replaces the two duplicates, and the git and archive handlers call it
- [x] A test clones and pushes through an `httptest.Server` with a 1 s `WriteTimeout`
- [x] `docs/git-transport.md` mentions which routes are exempt from `server.write_timeout`

## Comments

Claude, 2026-12-11: `liftDeadlines` (`internal/handler/deadlines.go`) runs after the access checks, so a refused
request keeps the server's deadlines. `info/refs` lifts them too, since a repo with many refs can take a while to
advertise.
