package service

import (
	"context"

	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// StateEffects is the fan-out of a change to an issue or pull request: webhook, notification, activity feed and
// timeline. The single-item handlers and BulkService both call it, so an action has one implementation. Any part may be
// nil, which skips its step.
type StateEffects struct {
	webhooks   *WebhookService
	notifs     *NotificationService
	activity   *EventService
	pullEvents *PullEventService
}

func NewStateEffects(webhooks *WebhookService, notifs *NotificationService, activity *EventService, pullEvents *PullEventService) *StateEffects {
	return &StateEffects{webhooks: webhooks, notifs: notifs, activity: activity, pullEvents: pullEvents}
}

// IssueStateChanged detaches the fan-out from ctx, which a finished request cancels.
func (e *StateEffects) IssueStateChanged(ctx context.Context, repo *model.Repository, actorID int64, actorName string, issue *model.Issue) {
	if e == nil {
		return
	}
	bg := context.WithoutCancel(ctx)
	concurrency.Go("state.effects.issue", func() {
		e.webhooks.Dispatch(repo.ID, "issues", e.webhooks.IssuePayload(string(issue.State), *repo, *issue))
		if e.notifs != nil {
			e.notifs.NotifyIssueStateChange(bg, *repo, *issue, actorID, actorName)
		}
		if e.activity != nil && issue.State == model.IssueStateClosed {
			repoID := repo.ID
			e.activity.Record(bg, actorID, actorName, &repoID, repo.Name, repo.OwnerName, model.EventIssueClosed, map[string]any{"number": issue.Number})
		}
	})
}

// PullStateChanged appends the closed or reopened timeline event before returning, so the redirect shows it, and
// detaches the rest from ctx.
func (e *StateEffects) PullStateChanged(ctx context.Context, repo *model.Repository, actorID int64, actorName string, pr *model.PullRequest) {
	if e == nil {
		return
	}
	switch pr.State {
	case model.PRStateClosed:
		e.RecordPullEvent(ctx, pr, actorID, actorName, model.PullEventClosed, "")
	case model.PRStateOpen:
		e.RecordPullEvent(ctx, pr, actorID, actorName, model.PullEventReopened, "")
	}
	bg := context.WithoutCancel(ctx)
	concurrency.Go("state.effects.pull", func() {
		e.webhooks.Dispatch(repo.ID, "pull_request", e.webhooks.PullPayload(string(pr.State), *repo, *pr))
		if e.notifs != nil {
			e.notifs.NotifyPRStateChange(bg, *repo, *pr, actorID, actorName)
		}
		if e.activity != nil && pr.State == model.PRStateClosed {
			repoID := repo.ID
			e.activity.Record(bg, actorID, actorName, &repoID, repo.Name, repo.OwnerName, model.EventPRClosed, map[string]any{"number": pr.Number})
		}
	})
}

func (e *StateEffects) RecordPullEvent(ctx context.Context, pr *model.PullRequest, actorID int64, actorName, eventType, detail string) {
	if e == nil {
		return
	}
	e.pullEvents.RecordBestEffort(ctx, pr, actorID, actorName, eventType, detail)
}
