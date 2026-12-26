# 07: Form, status page, mocks and docs

Created: 2026-12-26
Category: enhancement
Status: ready-for-agent
Blocked by: 06

Spec: [../spec.md](../spec.md) (Access; Job, report and API)

## What to build

The option in the browser, and everything written about it.

- Form: Packages checkbox, hidden for GitHub on any host but github.com; token steps and links that change with it, in the retry form too; the hints on linked packages, `repo` and SAML; the confirmation text for a public Repository.
- Status page: rows, stage names, problems with package and tag, left-out lines.
- `mockups/repo_import.html`, `repo-import.js` and `COVERAGE.md` in the same commits.
- `docs/repo-import.md` (what arrives, security, tokens, configuration), `docs/package-registry.md`, `docs/api-reference.md`, `docs/configuration.md`, `GLOSSARY.md` (Import), README and the line in `CLAUDE.md`.

## Files

- `internal/view/pages/repo_import.templ`, `internal/view/viewmodels_import.go`, `internal/handler/repo_import_page_handler.go`, `mockups/`, `docs/`

## Acceptance criteria

- [ ] The steps name a fine-grained token without Packages and a classic one with it, in the form and the retry
- [ ] GitLab steps ask for `read_registry` only with Packages
- [ ] Without JavaScript the form still works and the service refuses what it must
- [ ] Mocks and real pages are checked in light and dark at 1440, 820 and 390
- [ ] By hand on a throwaway server: a public GHCR and a public GitLab.com image arrive, and `docker pull` by digest works
- [ ] `npm run fmt:check`, lint, unit and integration tests pass
