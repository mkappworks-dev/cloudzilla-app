# Secret scanning: rule settings, ignored paths and custom rules

Created: 2026-12-26
Category: enhancement
Status: done

Follows
[spec-secret-scanning](../2026-11-06-security-signing-secrets/spec-secret-scanning.md), whose decisions 6 and 7 (a static
rule set, no per-repo switch) this spec replaces. Docs to read first: [secret-scanning](../../docs/secret-scanning.md),
[access-control](../../docs/access-control.md), [git-transport](../../docs/git-transport.md#push-protection).

| Branch                   | Worktree                            | PR title                                                             |
| ------------------------ | ----------------------------------- | -------------------------------------------------------------------- |
| `feat/secret-scan-rules` | `.worktrees/feat+secret-scan-rules` | `feat(security): secret scanning rule settings and custom patterns` |

## Problem Statement

- **Nobody can tune the scanner.** Five rules are compiled in. The only switch, `secret_scanning.push_protection`, stops
  blocking for the whole instance. A repository with a noisy rule can only close its alerts one at a time.
- **Test files are treated as production code.** A scan of this repository at f8205138 found 42 distinct values, none a
  production secret. `fix/secret-scan-false-positives` tightened the rules and left 19, most of them test fixtures.
- **Nobody can add a rule.** A company whose keys start with `acme_live_` needs a new Cloudzilla release to catch them.
- **Alerts outlive the rule that filed them.** Tightening a rule leaves its old false alerts open.

## Solution

A repository admin gets a **Secret scanning** section in the repository's settings: a mode for each rule, a list of paths
to treat differently, and custom rules that must be tried on the repository before they can block. A superadmin sets the
defaults for the instance and can enforce a rule so that no repository weakens it. Changing any of this re-checks the
open alerts and closes those that no longer match.

## User Stories

1. As a repository admin, I want to turn a rule off, make it alert only, or let it block a push.
2. As a repository admin, I want secrets in test files to alert without blocking.
3. As a repository admin, I want generated files left out of the scan.
4. As a repository admin, I want to add a pattern for our own key format, and see what it would match before I save it.
5. As a repository admin, I want alerts that a rule change made obsolete to close themselves, and to see why they closed.
6. As a superadmin, I want to set the defaults for every repository, and add a rule that applies to all of them.
7. As a superadmin, I want to enforce private key blocking so that no repository can turn it off.
8. As a pusher, I want the refusal to name the rule that refused me.
9. As a writer who is not an admin, I want to see which rules apply, without being able to change them.

## Implementation Decisions

### Modes

- A rule has one mode: `off` (no finding), `alert` (an alert after the push) or `block` (push protection refuses it).
  Mode replaces `Confidence` as what decides a block. The built-in defaults keep today's behaviour: `block` for the four
  high-confidence rules, `alert` for `generic_api_key`.
- **Resolution, first match wins:** the repository's mode, the instance's, the built-in default. If the instance enforces
  the rule, a repository mode weaker than the instance's is raised to it.
- An enforced mode is a floor: a repository may be stricter, never looser. An `off` rule cannot be enforced.
- `secret_scanning.push_protection: false` still wins over everything: every `block` acts as `alert`.
- **`cloudzilla_token` has no setting.** Its finding deletes a live credential of this instance, so it always runs, on
  every path.

### Paths

- A path entry is a glob and a mode, `off` or `alert`. A finding's mode is the lower of its rule's and its path's, so a
  path can weaken a rule and never strengthen one. When several globs match, the lowest mode applies.
- Globs are matched against the whole path, with `*`, `?` and `**` as in a Workflow's `paths`. Move `globRegexp` out of
  `internal/ci/workflow/trigger.go` into a shared package instead of writing a second one.
- The instance ships one editable default list, all `alert`: `**/*_test.go`, `**/*.test.*`, `**/*.spec.*`,
  `**/test/**`, `**/tests/**`, `**/__tests__/**`, `**/testdata/**` and `**/fixtures/**`. A repository's list is added to
  it, and a repository may opt out of the instance's.
- Paths do not apply to an enforced rule: renaming a file to `x_test.go` must not get around it.
- A value found on an `off` path files nothing there. The same value on another path is still a finding.

### Custom rules

- A custom rule has a name, a description, a regular expression and a mode. If the expression has a capture group, the
  first one is the secret; if not, the whole match is.
- Go's `regexp` runs in linear time, so an expression cannot hang a push. Limits: 500 characters, no match on an empty
  string, a value of at least 8 characters, 20 rules per repository and 50 per instance. Matching is per line, like the
  built-in rules.
- **Dry run.** The form runs the draft over the default branch's tip, within `secret_scanning.push_timeout` and
  `max_blobs`, and lists the number of matches and the first 20 as path, line and masked hint. It writes nothing. A run
  that hits its budget says so.
- **A rule starts as `alert`.** `block` needs a dry run of the saved expression, and editing the expression sets the mode
  back to `alert`. The server keeps the digest of the expression last run, so this does not rest on the form. An
  instance rule is tried on a repository the superadmin picks.
- `secret_type` for a custom rule is `custom:<id>`. Pages, notifications and the pusher's line show its name, which is
  limited to letters, digits, spaces, `-` and `_`, since it is printed in a terminal.
- Deleting a rule marks it deleted and keeps the row, so its closed alerts keep their name and their masked snippet.

### Scanner

- `secretscan` stays a pure package. `Scan` moves onto an immutable `Ruleset`: built-in rules, compiled custom rules,
  modes and globs. `Finding` gains the resolved mode; `Confidence` goes.
- `SecretRuleService.For(ctx, repoID)` builds the ruleset from the database each time. A load is a few small reads once per
  push, and a cache would go stale in any other process.
- All four callers take it: the push scan, the web editor check, the history scan and the snippet reader. The snippet
  reader uses the unfiltered form (`ScanUnfiltered` today), which also ignores modes and paths and includes deleted
  rules, so a closed alert still shows its line.
- A push loads its ruleset once, in `Begin`, so a change halfway through does not split a push. If the load fails, the
  push is checked against the built-in rules at their defaults, and the failure is logged.
- `PushScan.Check` blocks on `mode == block` where it tests `Confidence == High` today.
- The built-in list gains the issuer-prefixed tokens whose shape makes a false match unlikely, all `block`: GitHub
  (`ghp_`, `gho_`, `ghs_`, `github_pat_`), GitLab (`glpat-`), Slack (`xoxb-`, `xoxp-`), Stripe (`sk_live_`, `rk_live_`)
  and Google (`AIza`). Check each format against the issuer's current documentation when building.

### Re-check

- A change to modes, paths or rules queues a **re-check** of the repository's open alerts; an instance change queues one
  for every repository it affects. The history scan's worker and lease run it.
- It reads each open alert's locations again and closes the alert when none of them is still a finding, with a new
  resolution, `rule_changed`, no resolver, and an event. If a location's commit or file is gone, the alert stays open.
- **`rule_changed` is not Allow.** Today any closed alert silences its value for good. A `rule_changed` alert must not:
  `IsClosed` leaves it out, and a later sighting that is a finding again reopens the alert, notifies as a new one does,
  and blocks if its mode says so. Nobody reopens one by hand: the next re-check would close it again.
- A rule that is switched on, is new or becomes required, and any change to the `off` paths, also queue a history scan:
  an alert does not list every path its value is at. The scan files alerts and never blocks.
- The migration queues one re-check for every repository, which closes the false alerts that
  `fix/secret-scan-false-positives` left behind.
- Admins get no notification for alerts a re-check closes. The settings page says how many it closed.

### Data

Take the next free migration number when building (199 at the time of writing).

- `secret_scan_rules`: custom rules; repository (null for the instance), name, description, expression, dry-run digest,
  creator, deleted-at. Names are unique per scope, ignoring case, among rules not deleted.
- `secret_scan_rule_modes`: repository (null for the instance), rule key, mode, enforced (instance rows only).
- `secret_scan_paths`: repository (null for the instance), glob, mode. The migration inserts the default list.
- `repo_secret_scans` gains a flag for a pending re-check; `secret_scan_alerts.resolution` allows `rule_changed`; events
  gain the kinds `rule_closed` and `rule_reopened`.

### Access and audit

- Changing a repository's settings and running a dry run need `CanManage`; the instance's need a superadmin, as other
  instance settings do, without admin mode. A writer cannot open Settings, so `/{owner}/{repo}/security/rules` lists the effective rules and paths read-only. Readers see nothing, as today.
- No API token and no Workflow token can change the settings: the routes are session-only form posts.
- Audit actions: `secret_scan.mode`, `secret_scan.paths`, `secret_scan.rule_create`, `secret_scan.rule_update` and
  `secret_scan.rule_delete`, with the old and new values. A dry run's matches are never logged.

### Pages

- **`/{owner}/{repo}/settings#secret-scanning`**, a section of the repository's settings page: rules (name, what it matches, mode, where the mode comes from, open alerts),
  paths, custom rules. An enforced rule is marked "Required by the instance admin" and offers only the modes at or above its
  floor; with one left (`block`), it is text instead of a dropdown.
- **`/admin/secret-scanning`**, a tab of the admin pages: the same three lists for the instance. Each rule has
  one dropdown: Block, Alert only and Off under "Repositories can change it", and Required: Block and Required: Alert
  only under "Required in every repository". The required choices store `enforced` with the mode; there is no required Off.
- **Security tab:** a Scanning rules button, to the settings section for an admin and to `/security/rules` for a
  writer, and `rule_changed` shown as "Closed by a rule change".
- Mocks: `settings.html`, `security_rules.html`, `admin_secret_scanning.html`, `security_secrets.html`
  and `security_secret_alert.html` (`?state=rule-changed`), all in `mockups/`.

## Slicing

| Ticket | Slice                                                                     | Blocked by |
| ------ | ------------------------------------------------------------------------- | ---------- |
| 01     | `Ruleset` and modes in `secretscan`, shared globs, issuer-prefixed tokens | —          |
| 02     | Tables, store, `SecretRuleService`, resolution order, the four callers    | 01         |
| 03     | Re-check, `rule_changed`, reopen                                          | 02         |
| 04     | Repository settings: modes and paths, with mocks                          | 02, 03     |
| 05     | Admin settings: defaults and Enforce, with mocks                          | 04         |
| 06     | Custom rules and dry run, repository and instance, with mocks             | 04, 05     |
| 07     | Docs, glossary, native-git end-to-end                                     | 01–06      |

## Testing Decisions

- `secretscan`: table tests for every mode and path combination, enforced floors, custom rules with and without a group,
  rejected expressions, and each new built-in rule's hit and near miss.
- Push path, over HTTP and SSH: an `alert` rule lets the push through and files an alert; a test path does not block; an
  enforced rule blocks on a test path; an `off` rule files nothing; a custom `block` rule's name is in the refusal; a
  failed ruleset load still blocks a private key.
- Re-check: closes an obsolete alert; keeps one whose commit is gone; a `rule_changed` alert reopens and blocks once the
  rule is back; one closed as `false_positive` stays closed through all of it.
- Access: a writer gets a refusal on every settings route, and a repository cannot go below an enforced mode by posting
  the form directly.
- `block` on a rule whose current expression has had no dry run is a `422`.
- Pages are checked at 1440, 820 and 390 in light and dark on a throwaway server.

## Out of Scope

- Settings at organization level. The resolution order leaves room for one between repository and instance.
- Settings in a file in the repository: anyone who can push could then turn off the check on their own push.
- An API for the settings, asking an issuer whether a key is live, and approval before a value is allowed.
- Rules that span lines. `private_key` stays the only one.

## Decisions (maintainer, 2026-12-26)

1. Test paths default to `alert`. A real key in a test reaches history before anyone sees its alert; that is accepted.
2. A repository may weaken or turn off a rule the superadmin has not enforced, with an audit event.
3. This ships in v0.12.0, ahead of [stream 10](../../docs/roadmap/streams/10-repo-rules.md) in v0.13.0, which edits the
   same push path and rebases on this.
4. The repository's rules are a section of its settings page, not a page of their own.
