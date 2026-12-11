# 07: Grouped pushes in the activity feed

Created: 2026-12-11
Category: enhancement
Status: ready-for-agent

Spec: [spec.md](../spec.md) (Push grouping)

**What to build:** consecutive pushes by one actor to one repository and branch shown as one row with count, branch and
newest commit title, on the home rail and `/activity`.

**Blocked by:** 04 (edits `activity.templ`).

- [ ] One grouping function over a fetched page of events (adjacent, same actor, repository, branch)
- [ ] Home's rail loop (`home.templ`, `eventVerb`) replaced by `components.ActivityRow`, fed the grouped rows;
      `/activity` uses the same rows
- [ ] Row: "@actor pushed N commits to `branch` in repo", newest commit title beneath; "1 commit" in the singular
- [ ] Count sums `PushSummary.CommitTotal`; a payload that does not parse is never grouped
- [ ] Unit tests: run of three, interleaved actors, different branches, bad payload, group at a page edge
- [ ] Mocks: home, activity. Checked at 1440×900 in light and dark, mock and real page, screenshots of both in the PR
