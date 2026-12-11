# 18: Parse template front matter and find templates at the usual paths

Created: 2026-12-11
Category: bug
Status: done

Spec: [spec.md](../spec.md) (Stream 3: tell the right people)

Type: bug · Effort: S · Evidence: verified by reading code; not run live

## Evidence

- `GetIssueTemplates` (`internal/service/code_service_refs.go:142-193`) uses the raw file as the body, so GitHub front matter (`name`, `about`, `labels`, `title`) lands verbatim in the issue
- `GetPRTemplate` (`:196-215`) tries only `.github/PULL_REQUEST_TEMPLATE.md`; this repo's own `.github/pull_request_template.md` would not be found

## User impact

Repos imported or mirrored from GitHub get a YAML block in every new issue and lose label presets; most PR templates never appear.

## What to build

- [x] Front matter parsed: name and about shown in the chooser, title/labels/assignees prefilled
- [x] PR template lookup is case-insensitive across `.github/`, root, `docs/`, `.gitea/` and `.forgejo/`
- [x] Tests on a fixture repo; YAML issue forms stay out of scope

## Comments

- 2026-12-11: Template code moved to `code_service_templates.go`. `labels` and `assignees` take a YAML list or a
  comma-separated string, as on GitHub; front matter that is unclosed or not valid YAML stays in the body. Labels and
  assignees match by name in any case, and names that aren't a label or collaborator here are dropped. They prefill
  only for writers, since only writers see the sidebar pickers. `.github/` and `ISSUE_TEMPLATE` now match in any case
  too. Checked live on a scratch repo: chooser shows `about`, `?template=` fills title, body and labels, and a
  lowercase `.github/pull_request_template.md` fills the PR body. Mocks: `issue_new.html?chooser=1` and
  `?template=bug_report`. Not done: `.gitea/`/`.forgejo/` issue template dirs, a `PULL_REQUEST_TEMPLATE/` directory of
  several PR templates, `config.yml` (`blank_issues_enabled`, contact links).
