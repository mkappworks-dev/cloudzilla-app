# 27: Site-wide keyboard shortcuts and a `?` help dialog

Created: 2026-12-11
Category: enhancement
Status: ready-for-agent

Spec: [spec.md](../spec.md) (Stream 4: phones, touch and editors)

Type: gap · Effort: M · Evidence: verified in code

## Evidence

- No `g`-chord navigation; `?` help and `j`/`k` exist only in the notifications inbox (`notifications.templ:555-569`)
- `t` file finder only on repo home and tree (`repo.templ:126`, `tree.templ:18`), not blob or blame

## User impact

Power users have no keyboard path between issues, PRs, notifications and code, and no list of the shortcuts that do exist.

## What to build

- [ ] One shortcut module with a site-wide `?` dialog
- [ ] `g i`/`g p`/`g n`, `j`/`k` on issue and PR lists, `t` on blob and blame
- [ ] Shortcuts off inside inputs; respects a user setting to disable
