# 04: Approve and reject on the Run page

Created: 2026-12-25
Category: enhancement
Status: ready-for-agent
Blocked by: 03

Spec: [../spec.md](../spec.md) (Approvals; decisions 2, 3, 4)

## What to build

- `workflow_deployment_reviews` and the decision path through `mutateRun`, checked against the reviewers, the starters,
  read access, the attempt and eligibility. Any request with a Workflow token is refused, and there is no API route.
- The admin bypass with its audit event.
- **Review deployment** on the Run page, "Waiting for review" on the Actions list and the Checks tab. Mocks first.
- The `deployment_review` notification: type, constraint migration, inbox row, email.

## Files

- `internal/service/workflow_run_review.go`, `notification_service_deployments.go`
- `internal/handler/actions_handler.go`, `actions_page_handler.go`, `pull_checks_runs.go`, `internal/router/router.go`
- `internal/view/pages/actions_run.templ`, `actions.templ`, `pr_checks.templ`,
  `internal/view/components/run_status_icon.templ`
- `mockups/actions_run.html`, `actions.html`, `pr_checks.html`, `actions_status_icons.html`, `notifications.html`

## Acceptance criteria

- [ ] Every case under "Who may decide" in the spec has a test
- [ ] A decision on an earlier attempt is refused, and a re-run asks again
- [ ] One approval releases every Job of the attempt that names the environment, now or later
- [ ] Reviewers get one notification per environment and attempt; nobody without read access does
- [ ] Mocks and pages checked in light and dark at 1440, 820 and 390
