# Settings as JSON: export and import a repository's rules and settings

Created: 2026-12-25
Category: enhancement
Status: done

Not a roadmap stream: asked for by the maintainer while stream 06 was built. Docs to read first:
[access-control](../../docs/access-control.md), [pr-merge](../../docs/pr-merge.md), [ci](../../docs/ci.md)
(environments), [htmx-patterns](../../docs/htmx-patterns.md).

| Branch               | PR title                                                           |
| -------------------- | ------------------------------------------------------------------ |
| `feat/settings-json` | `feat(repos): export and import repository settings as a JSON file` |

The approved mock is on this branch: `mockups/settings.html` with `mockups/settings-json.js`. Its states are
`?json=branches-choose|branches-preview|branches-error#branches` and `?json=repo-choose|repo-preview|repo-error#general`.

## Problem Statement

- Branch rules are added one at a time in a dialog, and again in every repository.
- Nothing copies the settings of one repository to another, or keeps them in a file that can be reviewed.

## Solution

Export and Import in two places in repository settings. **Branch protection** handles the branch rules alone.
**General** has a Settings file card for features, pull request options, labels, branch rules and environment rules.
Import shows every change first and applies them all or none.

## User Stories

1. As a repository admin, I want to add many branch rules from one file.
2. As a repository admin, I want to copy the settings of one repository to another.
3. As a repository admin, I want to see what a file would change before it changes anything.
4. As a repository admin, I want rules that the file doesn't name to stay unless I say otherwise.
5. As a repository admin, I want a mistake in the file explained by line or field.
6. As a security reviewer, I want no secret in the file, and no import that quietly opens a branch or an environment.
7. As an auditor, I want an import in the audit log.

## Implementation Decisions

### The file

```json
{
  "version": 1,
  "features": { "issues": true, "discussions": true, "projects": true, "wiki": true },
  "pull_requests": {
    "allow_fast_forward": true,
    "allow_merge_commit": true,
    "allow_squash_merge": true,
    "allow_rebase_merge": false,
    "delete_branch_on_merge": true
  },
  "labels": [{ "name": "bug", "color": "#d73a4a", "description": "Something is not working" }],
  "branch_rules": [
    {
      "pattern": "main",
      "require_review_count": 1,
      "require_status_checks": ["ci/build"],
      "block_force_push": true,
      "require_pull_request": true,
      "ignore_stale_approvals": true,
      "require_resolved_threads": false,
      "require_signed_commits": false,
      "require_code_owner_review": false,
      "allow_admin_bypass": false,
      "restrict_pushes": true,
      "push_allowlist": ["ada", "acme/release-managers"],
      "restrict_merges": false,
      "merge_allowlist": []
    }
  ],
  "environments": [
    {
      "name": "production",
      "wait_minutes": 10,
      "require_review": true,
      "reviewers": ["ada"],
      "block_self_approval": true,
      "allow_admin_bypass": false,
      "restrict_refs": true,
      "branch_patterns": ["main"],
      "tag_patterns": []
    }
  ]
}
```

- Its own structs, not the database models: those carry IDs and timestamps, and a model field added later must not appear
  in the file unnoticed.
- Export writes every field, in a stable order, so two exports can be compared. Import needs only `version` and the
  sections it should touch.
- A missing section is left alone. A field missing from an item that already exists keeps its value. In a new item it
  takes the default the form uses, so a new environment is limited to the default branch.
- An unknown field, a repeated pattern or name, trailing data and a `version` other than 1 are refused. A misspelled
  `require_signed_commit` must not pass silently.
- Names: `<repo>-branch-rules.json` and `<repo>-settings.json`.
- **Never in the file:** secrets (nor their names), deploy keys, webhooks, push mirrors, runners, collaborators,
  visibility, name, description, homepage, default branch, template and archive state.

### Matching

| Section        | Matched by        | Note                                                  |
| -------------- | ----------------- | ----------------------------------------------------- |
| `labels`       | Name, as the database compares it | A change keeps the label on its issues |
| `branch_rules` | Pattern, exactly  | `UNIQUE (repo_id, pattern)`                           |
| `environments` | Name, ignoring case | A change keeps its secrets and its history          |

### Preview, then apply

- The preview is read-only. It gives each item one of New, Changed (with `old → new` per field), Unchanged and Not in
  file.
- "Remove ... that are not in the file" is off by default. It only touches sections the file has.
- The preview says what a removal costs: a label comes off its issues, pull requests and discussions, and an
  environment's secrets are deleted.
- Apply sends the file again with a digest of the plan. The server works the plan out again. If it differs, because
  somebody changed a rule in between, nothing is applied and the new preview is shown with a notice.
- One database transaction, so a failure leaves everything as it was. Work outside the database, such as waking held
  deployments, follows the commit.

### People and teams that don't exist here

- An unknown user or team is left out, with a warning on its row that names it. The import still works.
- **It must never open anything.** If a list loses its last member, `restrict_pushes`, `restrict_merges` or
  `require_review` stays on, closed to everyone but an admin bypass, and the row says so. Today
  `replaceAllowances` sets the restriction from `len(list) > 0`, which would open the branch.
- A reviewer who can't read the repository is treated the same way.
- A team counts only if it belongs to the organization that owns the repository, as in the forms.

### Limits and access

- `CanManage` is checked in the service, for export too, since the file names people and rules. Browser sessions only:
  the routes are page routes, outside `/api/v1`, and keep CSRF protection.
- 1 MB, 1,000 labels, 200 branch rules, and the existing environment limits, checked on the result as well as the file.
- Values go through the validation the forms use, moved into the services where it now sits in a handler (label color,
  review count). At least one merge method must stay on.
- File content is shown as text only. An error names the line for broken JSON and the field path for a bad value.
- One audit event, `repo.settings.import`, with the counts per section and the names of removed items. No file content.

### Routes

| Route                                             | Answer                                       |
| ------------------------------------------------- | -------------------------------------------- |
| `GET /{owner}/{repo}/settings/export?only=branches` | The file as a download; no `only` means all  |
| `POST /{owner}/{repo}/settings/import/preview`    | The dialog's preview or its error            |
| `POST /{owner}/{repo}/settings/import`            | Applies, then reloads settings with a toast  |

## Decisions (maintainer, 2026-12-25)

1. **Two places**, Branch protection and General, with a preview before anything is applied.
2. **The design in the mock is approved**, including keeping items that are not in the file by default and warning about
   unknown people and teams.

## Testing Decisions

- Export, import into an empty repository, export again: the two files are equal.
- Importing a repository's own export changes nothing.
- A list whose only member is unknown leaves the branch closed, checked with a push and a merge and not only the column.
- A failure in the last section rolls back the first.
- A rule changed between preview and apply stops the import.
- A writer, a reader and a signed-out visitor get no file and no import.
- An export of a repository that has secrets, webhooks, deploy keys and collaborators contains none of them.

## Out of Scope

- Reading rules from GitHub or GitLab. Organization-wide rules or applying one file to many repositories.
- `cz` commands and JSON API routes.
- Tag protection and push rules (stream 10), which add their own section when they land.

## As built

- The review count has no maximum, as in the forms. The first mock said 0 to 10.
- Branch rules keep their match order in the export, because the first match wins. New rules go after the existing ones,
  with a warning when an earlier rule already covers the branch.
- A name already on an item's stored list is kept without a lookup, so an own export changes nothing.
- `require_review` with no reviewers is accepted, though the form refuses it: such an environment can exist, and its
  export must import again. It stays closed, with a warning.
- An import that turns a merge method off disarms auto-merge, as the form does.
- Status check names with a space were read back with quotes around them and never matched. Fixed on the way, for names
  with a comma too.
- An import never reorders existing rules. It warns when the file has two overlapping ones in the other order.
