# 05: Tree toolbar and side tree default

Created: 2026-12-11
Category: enhancement
Status: ready-for-agent

Spec: [spec.md](../spec.md) (Tree page)

**What to build:** the repo home toolbar on tree pages, and a side tree collapsed by default there.

**Blocked by:** 06 (both edit `repo.templ`).

- [ ] Repo home's toolbar row (ref picker, Go to file, Add file for writers, Code menu) extracted into one component,
      used by `repo.templ` and `tree.templ`
- [ ] `file_tree_handler.go`: `treeHidden(r, defaultHidden bool)`; absent cookie → default, `1` → hidden, `0` →
      shown. Tree page (`repo_page_handler.go` tree call site) defaults hidden, blob page shown
- [ ] `cmd/server/frontend/static/file_tree.js`: `showTree` writes `cz_tree_hidden=0`; its site-wide comment
      updated
- [ ] Tests: toolbar on a tree page, Add file only with write access, the cookie matrix on both pages;
      `file_tree_sidebar_test.go` still passes
- [ ] Mocks: tree, blob. Checked at 1440×900 in light and dark, mock and real page, screenshots of both in the PR
