# Settings file

A repository's features, pull request options, labels, branch rules and environment rules as one JSON file. An
administrator exports it from one repository, reviews or edits it, and imports it into the same or another one.

- **Settings → General → Settings file** exports and imports everything the file can hold: `<repo>-settings.json`.
- **Settings → Branch protection** handles the branch rules alone: `<repo>-branch-rules.json`. Import there also takes a
  whole settings file and reads only its `branch_rules`.

Import shows every change first, and then applies all of them or none.

## The format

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

An export writes every field in a stable order, so two exports can be compared. An import needs `version` and the
sections it should touch:

- **A missing section** is left alone.
- **A field missing from an item that exists** keeps its value.
- **A field missing from a new item** takes the form's default: a branch rule blocks force pushes and ignores approvals
  of older commits, a label is `#e5e5e5`, and an environment allows only the default branch.
- **`restrict_pushes` and `restrict_merges`** may be left out when the list next to them names somebody: the rule is
  then restricted. `false` beside a list with names is refused.

An unknown field, a name or pattern given twice, text after the JSON and any `version` other than 1 are refused, so a
misspelled field can't pass unnoticed. The error names the line and the field. Values go through the same checks as the
forms.

The file never holds secrets or their names, deploy keys, webhooks, mirrors, runners, collaborators, the repository's
name, description, homepage, visibility or default branch, nor whether it is a template or archived.

## What matches what

| Section        | Matched by               | A change keeps                                  |
| -------------- | ------------------------ | ----------------------------------------------- |
| `labels`       | Name, including its case | The label on its issues, pulls and discussions  |
| `branch_rules` | Pattern, exactly         | The rule's place in the order                   |
| `environments` | Name, ignoring case      | Its stored name, its secrets and deploy history |

**Order matters for branch rules.** The first rule that matches a branch applies, and the order is the one they were
created in. The export keeps it. An import adds new rules after the existing ones and never reorders those. It warns
when an earlier rule already covers the branch a new one names, and when the file puts two overlapping rules in the
other order.

Items that are not in the file stay, unless "Remove … that are not in the file" is ticked. That covers only the sections
the file has, and the preview says what each removal costs: a label comes off everything that has it, and an environment
loses its secrets.

## People and teams

Names are usernames or `organization/team`. A user who doesn't exist here, a team of another organization, and a
reviewer who can't read the repository are left out with a warning that names them. The import still works.

**Leaving somebody out never opens anything.** A list that loses its last name stays closed to everyone but an
administrator with the bypass, and the preview says so. The forms are different: saving an empty list there lifts the
restriction.

A name that is already on the item's stored list is kept without this check, so importing a repository's own export
changes nothing.

## Applying

Apply sends the file again with a digest of the preview, and the server works the changes out again. If the settings
changed in between, nothing is applied and the new list is shown. The write is one transaction. After it:

- Runs held at a changed or removed environment are checked again;
- auto-merge is turned off on pull requests armed with a merge method that is no longer allowed;
- the audit log gets one `repo.settings.import` event with the counts per section and the names of removed items, not
  the file's content.

## Limits and access

A file can be 1 MB and hold 1,000 labels, 200 branch rules and 50 environments. The same limits apply to the repository
after the import. An export of a repository that already has more can be read, but not imported.

Export and import need `CanManage`, checked in `RepoSettingsFileService`. Both are page routes, so they take a browser
session and no access token.

| Route                                          | Answer                                           |
| ---------------------------------------------- | ------------------------------------------------ |
| `GET /{owner}/{repo}/settings/export`          | The file                                         |
| `POST /{owner}/{repo}/settings/import/preview` | The dialog's list of changes, or what is wrong   |
| `POST /{owner}/{repo}/settings/import`         | Applies the file, then reloads the settings page |

Each takes `?only=branches` for the branch rules alone.
