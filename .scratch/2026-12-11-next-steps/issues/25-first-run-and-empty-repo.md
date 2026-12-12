# 25: First-run checklist and push instructions for an empty repo

Created: 2026-12-11
Category: enhancement
Status: done

Spec: [spec.md](../spec.md) (Stream 4: phones, touch and editors)

Type: QoL · Effort: S · Evidence: verified in code

## Evidence

- Home with no repos shows only `EmptyState("No repositories yet.")` (`home.templ:272`)
- Empty repo offers "Create your first file" (`repo.templ:212-218`) but no `git remote add` / push commands

## User impact

The most common first step, pushing existing code, has no guidance.

## What to build

- [x] Empty repo shows HTTPS and SSH clone URLs and push commands with copy buttons
- [x] Home first-run lists add an SSH key, create or import a repo, join an org
- [x] Mocks updated

## Comments

- Only a writer of a repository that accepts pushes gets the setup card; readers and mirrors keep the plain notice,
  since they can't act on push commands. The HTTPS/SSH switch drives the URL in the input and in both command blocks.
