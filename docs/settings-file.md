# Settings file

A repository's features, pull request options, labels, branch, tag, push and environment rules, and who can contribute,
as one JSON file. An administrator exports it from one repository, reviews or edits it, and imports it into the same or
another one.

- **Settings → General → Settings file** exports and imports everything the file can hold: `<repo>-settings.json`.
- **Settings → Branch protection** handles the branch rules alone: `<repo>-branch-rules.json`. Import there also takes a
  whole settings file and reads only its `branch_rules`.

Import shows every change first, and then applies all of them or none.

## The format

```json
{
  "version": 1,
  "features": { "issues": true, "discussions": true, "projects": true, "wiki": true, "code_navigation": true },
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
      "merge_queue": true,
      "merge_queue_builds": 3,
      "merge_queue_timeout_minutes": 60,
      "restrict_pushes": true,
      "push_allowlist": ["ada", "acme/release-managers"],
      "restrict_merges": false,
      "merge_allowlist": []
    }
  ],
  "tag_rules": [
    {
      "pattern": "v*",
      "restrict_creation": true,
      "create_allowlist": ["acme/release-managers"],
      "allow_workflows": true,
      "move_allowlist": [],
      "allow_admin_bypass": false
    }
  ],
  "push_rules": {
    "max_file_bytes": 52428800,
    "protected_paths": [".cloudzilla/**"],
    "allowlist": ["acme/platform"],
    "commit_message_pattern": "^(feat|fix): ",
    "allow_admin_bypass": false
  },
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
  ],
  "contributions": {
    "pull_requests": "approved",
    "issues": "everyone",
    "discussions": "writers",
    "comments": "everyone",
    "deletion_requests": true,
    "approved_contributors": ["ada", "acme/docs"]
  }
}
```

An export writes every field in a stable order, so two exports can be compared. An import needs `version` and the
sections it should touch:

- **A missing section** is left alone.
- **A field missing from an item that exists** keeps its value.
- **A field missing from a new item** takes the form's default:
  - A branch rule blocks force pushes and ignores approvals of older commits. It has no merge queue, and the queue's
    numbers are 3 and 60.
  - A tag rule lets writers create the tags and nobody move or delete them.
  - A label is `#e5e5e5`.
  - An environment allows only the default branch.
- **`restrict_pushes`, `restrict_merges` and `restrict_creation`** may be left out when the list next to them names
  somebody: the rule is then restricted. `false` beside a list with names is refused.
- **`merge_queue`** needs at least one name in `require_status_checks`. `merge_queue_builds` is from 1 to 10, and
  `merge_queue_timeout_minutes` from 5 to 1440.
- **`max_file_bytes`** is in bytes, up to 2 GB, and 0 is no limit. An empty `commit_message_pattern` takes any message.

- **`contributions`** takes `everyone`, `approved` or `writers` for each action. `approved_contributors` replaces the
  stored list. `deletion_requests` says whether authors may [ask for a deletion](./deleting.md#requests).

`tag_rules` and `push_rules` are described in [repo-rules](./repo-rules.md), and `contributions` in
[contributions](./contributions.md). A Cloudzilla older than these sections refuses a file that has them.

An unknown field, a name or pattern given twice, text after the JSON and any `version` other than 1 are refused. So a
misspelled field can't pass unnoticed. The error names the line and the field. Values go through the same checks as the
forms.

The file never holds:

- bans;
- secrets or their names;
- deploy keys, webhooks, mirrors, runners or collaborators;
- the repository's name, description, homepage, visibility or default branch;
- whether it is a template or archived.

## What matches what

| Section         | Matched by               | A change keeps                                  |
| --------------- | ------------------------ | ----------------------------------------------- |
| `labels`        | Name, including its case | The label on its issues, pulls and discussions  |
| `branch_rules`  | Pattern, exactly         | The rule's place in the order                   |
| `tag_rules`     | Pattern, exactly         | The rule's place in the order                   |
| `push_rules`    | One per repository       | Nothing else hangs off them                     |
| `environments`  | Name, ignoring case      | Its stored name, its secrets and deploy history |
| `contributions` | One per repository       | The bans                                        |

**Order matters for branch and tag rules.** The first rule that matches applies, and the order is the one they were
created in. The export keeps it. An import adds new rules after the existing ones and never reorders those. It warns
when an earlier rule already covers everything a new one names, and when the file puts two overlapping rules in the
other order.

Items that are not in the file stay, unless "Remove … that are not in the file" is ticked. That covers only the sections
the file has. The preview says what each removal costs: a label comes off everything that has it, and an environment
loses its secrets.

## People and teams

Names are usernames or `organization/team`. These are left out, with a warning that names them: a user who doesn't exist
here, a team of another organization, and a reviewer or approved contributor who can't read the repository. So is an
approved contributor who is banned here. The import still works.

**Leaving somebody out never opens anything.** A list that loses its last name stays closed to everyone but an
administrator with the bypass, and the preview says so. The branch rule form is different: saving an empty list there
lifts the restriction.

A name that is already on the item's stored list is kept without this check, so importing a repository's own export
changes nothing.

## Applying

Apply sends the file again with a digest of the preview, and the server works the changes out again. If the settings
changed in between, nothing is applied and the new list is shown. The write is one transaction. After it:

- Runs held at a changed or removed environment are checked again;
- auto-merge is turned off on pull requests armed with a merge method that is no longer allowed;
- people new on the approved list are notified, as they are when added in Settings;
- the audit log gets one `repo.settings.import` event with the counts per section and the names of removed items, not
  the file's content.

## Limits and access

A file can be 1 MB and hold 1,000 labels, 200 branch rules, 200 tag rules and 50 environments. The same limits apply to
the repository after the import. An export of a repository that already has more can be read, but not imported.

Export and import need `CanManage`, checked in `RepoSettingsFileService`. Both are page routes, so they take a browser
session and no access token.

| Route                                          | Answer                                           |
| ---------------------------------------------- | ------------------------------------------------ |
| `GET /{owner}/{repo}/settings/export`          | The file                                         |
| `POST /{owner}/{repo}/settings/import/preview` | The dialog's list of changes, or what is wrong   |
| `POST /{owner}/{repo}/settings/import`         | Applies the file, then reloads the settings page |

Each takes `?only=branches` for the branch rules alone.
