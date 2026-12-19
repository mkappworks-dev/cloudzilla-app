# Repository and organization settings forms differ; Rename inside Save

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 14 re-score (audit.md, "Wave 14 re-score"): Codex findings 70 and 71; Claude shard 1 (finding 37), shard 3 (27) and shard 4 (24). States `repo-settings`, `repo-settings-selects`, `org-settings`, `org-settings-selects`, `settings-tokens` at 390.

## Problem

Repository General has an inline Rename beside the Save changes panel, so two commit paths share one card. Org settings has a breadcrumb, subtitle and Cancel + Save; repository settings has neither and Save only. At 390 the tokens heading wraps beside Generate token.

## Scope

- Rename gets its own section (it changes URLs)
- One settings page layout for repositories and organizations
- Header buttons drop below the heading at 390

## Acceptance criteria

- [ ] One commit path per card
- [ ] The two settings pages share a layout
- [ ] Mock and real match in both themes
