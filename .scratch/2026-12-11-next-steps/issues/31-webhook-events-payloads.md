# 31: Webhooks: PR synchronize, comments, ref create/delete, ping, richer push payload

Created: 2026-12-11
Category: enhancement
Status: needs-triage

Spec: [spec.md](../spec.md) (Stream 5: scale and forge depth)

Type: gap · Effort: M · Evidence: verified in code

## Evidence

- The 19 `Dispatch(` call sites cover PR opened/closed/reopened/merged, issues opened/closed/reopened, push, release, workflow_run and review only
- `PushPayload(repo, pusher, branch, headSHA)` (`docs/webhooks.md:169`) carries no `before` SHA or commit list
- `docs/webhooks.md:93-96`: payloads carry no owner and there is no `renamed` event

## User impact

External CI, chat bots and ticket integrations can't react to PR updates or comments, and can't tell which owner a push came from.

## What to build

- [ ] Events: `synchronize`, issue and PR comments, ref create/delete, ping on save, `repository` renamed/transferred
- [ ] Push payload gains `before`, `commits` and `repository.full_name`/owner
- [ ] `docs/webhooks.md` updated with each payload
