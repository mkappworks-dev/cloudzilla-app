# 18: Parse template front matter and find templates at the usual paths

Created: 2026-12-11
Category: bug
Status: ready-for-agent

Spec: [spec.md](../spec.md) (Stream 3: tell the right people)

Type: bug · Effort: S · Evidence: verified by reading code; not run live

## Evidence

- `GetIssueTemplates` (`internal/service/code_service_refs.go:142-193`) uses the raw file as the body, so GitHub front matter (`name`, `about`, `labels`, `title`) lands verbatim in the issue
- `GetPRTemplate` (`:196-215`) tries only `.github/PULL_REQUEST_TEMPLATE.md`; this repo's own `.github/pull_request_template.md` would not be found

## User impact

Repos imported or mirrored from GitHub get a YAML block in every new issue and lose label presets; most PR templates never appear.

## What to build

- [ ] Front matter parsed: name and about shown in the chooser, title/labels/assignees prefilled
- [ ] PR template lookup is case-insensitive across `.github/`, root, `docs/`, `.gitea/` and `.forgejo/`
- [ ] Tests on a fixture repo; YAML issue forms stay out of scope
