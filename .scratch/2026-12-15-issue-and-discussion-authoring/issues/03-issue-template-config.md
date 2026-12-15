# Issue template config: blank issues and contact links

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent

Spec: [../spec.md](../spec.md).

## Scope

- `CodeService.GetIssueTemplateConfig(owner, repo, defaultBranch)` reads `.github/ISSUE_TEMPLATE/config.yml` (name
  matched in any case, as `GetIssueTemplates` does), parsed with `go.yaml.in/yaml/v3`: `blank_issues_enabled` (default
  true) and `contact_links` (`name`, `url`, `about`). A missing, oversized or malformed file reads as the defaults; a
  link with a non-`http(s)` URL or no name is dropped.
- `PageNewIssue`: with `blank_issues_enabled: false` and at least one template, the chooser omits Blank issue and
  `?blank=1` shows the chooser instead of the form. With no templates the form shows regardless (a repository cannot
  lock itself out of issues). `POST /issues/new` and the JSON API are unaffected.
- The chooser draws a second section, "Other ways to get help", one card per contact link
  (`target="_blank" rel="noopener noreferrer"`, an external-link icon, "(opens in a new tab)" for screen readers).
  `IssueNewData` carries the config; the error re-render (`issue_page_handler.go`) passes it too.
- Standing mock: `issue_new.html?chooser=1&config=1`, `COVERAGE.md`.
- Docs: where `.github/ISSUE_TEMPLATE` is documented (add a short section to `docs/code-browser.md` if none), noting that
  YAML issue forms are not read.

## Acceptance criteria

- [ ] `config.yml` with blank issues off hides Blank issue on the chooser and for `?blank=1`; the API still creates a
      blank issue; with no templates the form still shows
- [ ] Contact links render, open in a new tab, and a `javascript:` URL is dropped; tests for the parser (defaults,
      malformed, any-case name) and the handler
- [ ] Standing mock updated; verified at 1440 in light and dark
- [ ] `npm run fmt:check` passes
