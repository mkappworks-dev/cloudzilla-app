# 27: Site-wide keyboard shortcuts and a `?` help dialog

Created: 2026-12-11
Category: enhancement
Status: done

Spec: [spec.md](../spec.md) (Stream 4: phones, touch and editors)

Type: gap · Effort: M · Evidence: verified in code

## Evidence

- No `g`-chord navigation; `?` help and `j`/`k` exist only in the notifications inbox (`notifications.templ:555-569`)
- `t` file finder only on repo home and tree (`repo.templ:126`, `tree.templ:18`), not blob or blame

## User impact

Power users have no keyboard path between issues, PRs, notifications and code, and no list of the shortcuts that do exist.

## What to build

- [x] One shortcut module with a site-wide `?` dialog
- [x] `g i`/`g p`/`g n`, `j`/`k` on issue and PR lists, `t` on blob and blame
- [x] Shortcuts off inside inputs; respects a user setting to disable

## Comments

- `static/shortcuts.js` owns every single-key shortcut; `layout/shortcuts.templ` renders one `?` dialog on every page,
  whose page groups (lists, code, notifications) show only where they apply. The notifications inbox keeps its own
  `j`/`k`/`x`/`e`/`u` but lost its separate dialog; its sidebar button opens the site one.
- `g i` and `g p` open the current repository's lists on a repository page and the account's lists elsewhere.
- `t` on blob and blame opens the tree at the same ref with the file finder focused (`?find=1`): those pages don't
  carry the file list the finder filters.
- The setting is `users.keyboard_shortcuts` (Settings → Keyboard shortcuts, default on). Off sets
  `<html data-shortcuts="off">`, which also stops the palette's `/` and the inbox keys; Ctrl/⌘ chords stay on. Signed-out
  viewers have no setting and keep the shortcuts.
