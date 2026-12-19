# Actions with no workflows leads with Run workflow

Created: 2026-12-19
Category: bug
Status: ready-for-agent

From the wave 12 re-score (audit.md, "Wave 12 re-score"): Codex finding 52 and Claude shard 2 finding 7 (`actions`, `actions-filters`, `pull-checks`).

## Problem

A repository with no workflows still shows a primary Run workflow button and five filters with Apply above an empty state; the YAML example has no Copy.

## Scope

- With no workflows, hide Run workflow and the filters; the empty state leads with "Add a workflow" (new file at `.cloudzilla/workflows/ci.yml`) and a copyable example

## Acceptance criteria

- [ ] An empty repository's Actions page has one primary action that creates a workflow
- [ ] Repositories with workflows unchanged; mock and real match in both themes
