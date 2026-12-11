package service

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// NotifyMirrorFailed tells repo's admins that its mirror, healthy until now, failed to sync with msg.
func (s *NotificationService) NotifyMirrorFailed(ctx context.Context, repo model.Repository, msg string) {
	managers, err := s.repos.ListManagers(ctx, &repo)
	if err != nil {
		slog.Error("NotifyMirrorFailed: failed to list repo admins", "repo_id", repo.ID, "error", err)
		return
	}
	n := model.Notification{
		Type:         model.NotifMirrorFailed,
		RepoID:       repo.ID,
		RepoName:     repo.Name,
		OwnerName:    repo.OwnerName,
		SubjectID:    repo.ID,
		SubjectURL:   fmt.Sprintf("/%s/%s/settings#mirror", repo.OwnerName, repo.Name),
		SubjectTitle: msg,
	}
	s.notifySystem(ctx, &repo, n, managers, 0)
}

// NotifyRunFailed tells whoever triggered run, and the repo's watchers who turned on notify_run_failures, that it
// failed. run.Ref names a branch, not a pull request's merge ref.
func (s *NotificationService) NotifyRunFailed(ctx context.Context, repo model.Repository, run model.WorkflowRun) {
	var recipients []int64
	if run.TriggerUserID != nil {
		recipients = append(recipients, *run.TriggerUserID)
	}
	if s.watches != nil {
		watchers, err := s.watches.ListRunWatchers(ctx, repo.ID)
		if err != nil {
			slog.Error("NotifyRunFailed: failed to list watchers", "repo_id", repo.ID, "error", err)
		}
		for _, uid := range watchers {
			if run.TriggerUserID == nil || uid != *run.TriggerUserID {
				recipients = append(recipients, uid)
			}
		}
	}
	name := run.WorkflowName
	if name == "" {
		name = run.WorkflowPath
	}
	if ref := strings.TrimPrefix(strings.TrimPrefix(run.Ref, "refs/heads/"), "refs/tags/"); ref != "" {
		name += " on " + ref
	}
	n := model.Notification{
		Type:         model.NotifRunFailed,
		RepoID:       repo.ID,
		RepoName:     repo.Name,
		OwnerName:    repo.OwnerName,
		SubjectID:    int64(run.Number),
		SubjectURL:   fmt.Sprintf("/%s/%s/actions/runs/%d", repo.OwnerName, repo.Name, run.Number),
		SubjectTitle: name,
	}
	s.notifySystem(ctx, &repo, n, recipients, 0)
}
