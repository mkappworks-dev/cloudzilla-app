# Files disclosure and blob overflow menu

Created: 2026-12-18
Category: enhancement
Status: ready-for-agent

Spec: [../spec.md](../spec.md).

## Scope

- `internal/view/components/file_tree_sidebar.templ`: `fileTreePanel` gains a `mobileOpen` flag; the sidebar's
  `max-md:hidden` applies only while closed; open, it renders inline above the content with a bounded height
  (about 60vh). A new `FileTreeMobileToggle` button ("Files", `aria-expanded`, `aria-controls`, `md:hidden`) sits in
  the tree and blob headers next to `FileTreeShowButton`. A hidden tree (`SidebarHidden`) still opens from it on phones.
- `internal/view/pages/blob.templ`: below `sm` Blame, Edit and Delete are `max-sm:hidden` and a "More actions" menu
  (`sm:hidden`, an existing dropdown pattern) lists them; Delete in the menu opens the same `blob-delete-dialog`.
- `cmd/server/frontend/static/file_tree.js` if the panel state lives there.
- Mocks: `tree.html`, `blob.html`.

## Acceptance criteria

- [ ] At 390 the tree and blob pages show a Files button; clicking it shows the tree above the listing or file, and
      clicking a file navigates
- [ ] At 390 the blob header does not overflow its card; Blame, Edit and Delete are reachable from More actions and
      Delete opens the confirm dialog
- [ ] At 820 and 1440 the tree and blob pages are unchanged (1440 pixel-identical before/after)
- [ ] Mocks match, verified at 1440, 820 and 390, light and dark
