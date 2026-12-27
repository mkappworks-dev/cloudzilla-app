package service

import (
	"context"
	"log/slog"

	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type StateEffects struct {
	webhooks   *WebhookService
	notifs     *NotificationService
	activity   *EventService
	pullEvents *PullEventService
	stacks     *StackService
}

// WithStacks makes closing a stacked pull request take it out of its Stack.
func (e *StateEffects) WithStacks(s *StackService) *StateEffects {
	e.stacks = s
	return e
}

func NewStateEffects(webhooks *WebhookService, notifs *NotificationService, activity *EventService, pullEvents *PullEventService) *StateEffects {
	return &StateEffects{webhooks: webhooks, notifs: notifs, activity: activity, pullEvents: pullEvents}
}

// Detaches the fan-out from ctx, which a finished request cancels.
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
			e.activity.Record(bg, actorID, actorName, &repoID, repo.Name, repo.OwnerName, model.EventIssueClosed, map[string]any{"number": issue.Number, "title": issue.Title})
		}
	})
}

// Appends the timeline event before returning, so the redirect shows it. mayPush is whether the actor may write the
// repository's branches with the credential used: closing a stacked pull request rewrites the ones above it.
func (e *StateEffects) PullStateChanged(ctx context.Context, repo *model.Repository, actorID int64, actorName string, mayPush bool, pr *model.PullRequest) {
	if e == nil {
		return
	}
	switch pr.State {
	case model.PRStateClosed:
		e.RecordPullEvent(ctx, pr, actorID, actorName, model.PullEventClosed, "")
		if e.stacks != nil {
			if err := e.stacks.Closed(context.WithoutCancel(ctx), repo, CloseActor{UserID: actorID, Username: actorName}, mayPush, pr); err != nil {
				slog.Error("closed pull request left in its stack", "pull_id", pr.ID, "error", err)
			}
		}
	case model.PRStateOpen:
		e.RecordPullEvent(ctx, pr, actorID, actorName, model.PullEventReopened, "")
	}
	bg := context.WithoutCancel(ctx)
	concurrency.Go("state.effects.pull", func() {
		e.webhooks.DispatchPull(repo.ID, pr.ID, "pull_request", e.webhooks.PullPayload(string(pr.State), *repo, *pr))
		if e.notifs != nil {
			e.notifs.NotifyPRStateChange(bg, *repo, *pr, actorID, actorName)
		}
		if e.activity != nil && pr.State == model.PRStateClosed {
			repoID := repo.ID
			e.activity.Record(bg, actorID, actorName, &repoID, repo.Name, repo.OwnerName, model.EventPRClosed, map[string]any{"number": pr.Number, "title": pr.Title})
		}
	})
}

func (e *StateEffects) RecordPullEvent(ctx context.Context, pr *model.PullRequest, actorID int64, actorName, eventType, detail string) {
	if e == nil {
		return
	}
	e.pullEvents.RecordBestEffort(ctx, pr, actorID, actorName, eventType, detail)
}
