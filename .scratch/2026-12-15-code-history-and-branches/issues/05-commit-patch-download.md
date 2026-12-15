# 05: Download a commit as .patch or .diff

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent
Blocked by: —

Spec: [../spec.md](../spec.md) (Commit page). Mock: [commit.html](../../../mockups/commit.html) (Download menu).

## What to build

- Routes `GET /{owner}/{repo}/commit/{sha}.patch` and `.diff` (`optAuthMW`), `RawCommitPatch` beside `DownloadArchive`.
  Check chi stops `{sha}` at the `.` and that `PageCommit`'s `{sha}` route isn't shadowed; check no repository or page
  route claims the suffix. Same readable-repo 404 as the commit page; a full 40-character SHA only.
- `CodeService.WriteCommitPatch(ctx, owner, repoName, sha string, format PatchFormat, w io.Writer)`: the first parent's
  diff (root commit: against the empty tree), written with go-git's `object.Patch.Encode`. `.patch` wraps it in the
  `git format-patch` mail shape (`From <sha> Mon Sep 17 00:00:00 2001`, `From:`, `Date:` as RFC 2822, `Subject: [PATCH]
  <subject>`, the body, `---`, a diffstat, the diff, `-- `); `.diff` is the diff alone. Verify the `.patch` against
  `git am` and `git apply --check` in a test that shells out only if `git` exists, and otherwise against a golden file.
- Response: `text/plain; charset=utf-8`, `Content-Disposition: attachment; filename="<repo>-<short sha>.patch"` (or
  `.diff`), `X-Content-Type-Options: nosniff`, `Content-Security-Policy: default-src 'none'; sandbox`, as raw files. Classify
  the path as the `archive` rate-limit resource in `internal/middleware/api_rate_limit.go` and add the test beside the
  existing archive case; use `liftDeadlines(w)` as the zip does.
- A Download menu (`.patch`, `.diff`) in the commit header, an `<details>` with two links, working without JavaScript.
- Update `mockups/commit.html`, `mockups/COVERAGE.md` and the `Raw Files`/commit section of `docs/code-browser.md`
  (including that a binary file is a `Binary files … differ` line, so such a patch is for reading, not `git apply`).

## Acceptance criteria

- [ ] `.patch` applies with `git am` on a clone of the parent for a text-only commit (a modification, an add, a delete and
      a rename), and `.diff` with `git apply`
- [ ] A merge commit's patch is its first-parent diff; a root commit's patch adds every file
- [ ] An abbreviated SHA, an unknown SHA and an unreadable repository are 404; a private repository is 404 anonymously
- [ ] A binary file appears as `Binary files a/x and b/x differ` and the response still succeeds
- [ ] The path counts against the `archive` limit (test)
- [ ] The download is `attachment` with the headers above; an uploaded `.html` in a patch can't run
- [ ] Real page checked at 1440 in light and dark with the menu open, with the mock beside it
