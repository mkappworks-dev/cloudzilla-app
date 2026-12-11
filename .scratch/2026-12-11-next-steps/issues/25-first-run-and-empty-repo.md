# 25: First-run checklist and push instructions for an empty repo

Created: 2026-12-11
Category: enhancement
Status: ready-for-agent

Spec: [spec.md](../spec.md) (Stream 4: phones, touch and editors)

Type: QoL · Effort: S · Evidence: verified in code

## Evidence

- Home with no repos shows only `EmptyState("No repositories yet.")` (`home.templ:272`)
- Empty repo offers "Create your first file" (`repo.templ:212-218`) but no `git remote add` / push commands

## User impact

The most common first step, pushing existing code, has no guidance.

## What to build

- [ ] Empty repo shows HTTPS and SSH clone URLs and push commands with copy buttons
- [ ] Home first-run lists add an SSH key, create or import a repo, join an org
- [ ] Mocks updated
