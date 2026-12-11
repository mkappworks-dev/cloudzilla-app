# 33: Keep `docker pull` working after an org rename

Created: 2026-12-11
Category: bug
Status: needs-triage

Spec: [spec.md](../spec.md) (Stream 5: scale and forge depth)

Type: bug · Effort: M · Evidence: verified in docs and code

## Evidence

- `docs/package-registry.md:116`: "An owner rename breaks pulls under the old name ... there are no owner aliases"
- Org rename has shipped since (`internal/service/org_rename.go:24`)

## User impact

One org rename breaks every image and generic package path, and the CI pipelines that pull them. Repos get alias redirects, so this is unexpected.

## What to build

- [ ] `/v2/<old>/...` and generic-package paths resolve through the existing alias table
- [ ] Test: rename, then pull by old and new name
