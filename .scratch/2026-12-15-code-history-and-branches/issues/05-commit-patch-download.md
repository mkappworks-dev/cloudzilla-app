# 05: Download a commit as .patch or .diff

Created: 2026-12-15
Category: enhancement
Status: done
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

- [x] `.patch` applies with `git am` on a clone of the parent for a text-only commit (a modification, an add, a delete and
      a rename), and `.diff` with `git apply`
- [x] A merge commit's patch is its first-parent diff; a root commit's patch adds every file
- [x] An abbreviated SHA, an unknown SHA and an unreadable repository are 404; a private repository is 404 anonymously
- [x] A binary file appears as `Binary files a/x and b/x differ` and the response still succeeds
- [x] The path counts against the `archive` limit (test)
- [x] The download is `attachment` with the headers above; an uploaded `.html` in a patch can't run
- [x] Real page checked at 1440 in light and dark with the menu open, with the mock beside it

## Comments

**Claude, 2026-12-15.** Done. Notes and deviations:

- `TestWriteCommitPatch_GitAppliesIt` shells out to `git` when it exists: `git am` of the `.patch` and `git apply --index`
  of the `.diff` on a clone of the parent rebuild the commit's tree for a modify/add/delete/rename commit, a merge (first
  parent) and a commit with a non-ASCII author, subject and body; `git am` also recreates author, date and message, and
  the mail header matches `git format-patch -1 --stdout` byte for byte. The root commit's `.diff` applies to an empty
  repository (its binary file added by hand). `TestWriteCommitPatch_MatchesGolden` always runs against
  `internal/service/testdata/patch/*.golden` (`-update-patch-golden` rewrites them).
- The diffstat is close to git's but not identical: a rename reads `old => new` (no `{a => b}` folding, no similarity
  percentage) and a binary row reads `Bin` without sizes. `git am` ignores that section. The signature after `-- ` is
  `Cloudzilla`, where git writes its version.
- The download headers are set on the first write (`patchResponse`), so a missing commit is a plain 404 with no
  `Content-Disposition`. The handler tests are in `internal/router/commit_patch_test.go`; the private-repo 404 is covered
  by `TestRepoPageRoutes_PrivateRepo_LooksLikeMissingRepo`, which walks every `/{owner}/{repo}/…` route, and the owner's
  200 by `TestRepoPages_PrivateRepoOwner_Renders`.
- `loadCommit` now shares `firstParentPatch` with `WriteCommitPatch`, so the page and the download can't disagree.
- Checked at 1440 in light and dark on a throwaway server with the menu open, beside `commit.html#menu=open`.
