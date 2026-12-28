package service

import (
	"context"
	"log/slog"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/workflow"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type pathDiff struct {
	paths     []string
	truncated bool
}

func (c pathDiff) in(e workflow.Event) workflow.Event {
	e.ChangedPaths, e.PathsTruncated = c.paths, c.truncated
	return e
}

// A diff that cannot be read counts as truncated, so the filter matches and the Run starts.
func (s *WorkflowRunService) changedPaths(ctx context.Context, repo *model.Repository, t runTrigger) pathDiff {
	var c pathDiff
	var err error
	if t.pull != nil {
		c.paths, c.truncated, err = s.code.PullChangedPaths(ctx, FullView(repo), FullView(t.source), t.pull.BaseBranch, t.sha)
	} else {
		c.paths, c.truncated, err = s.code.PushChangedPaths(ctx, FullView(repo), t.oldSHA, t.sha)
	}
	if err != nil {
		slog.Warn("workflow runs: changed paths unknown, so path filters match", "repo_id", repo.ID, "sha", t.sha, "error", err)
		return pathDiff{truncated: true}
	}
	// Otherwise a fork could pass its required checks without an approval, through a filter it adds or one the base
	// branch has since dropped.
	if t.fork {
		same, err := s.code.SameWorkflowsAsBranch(ctx, FullView(repo), t.pull.BaseBranch, FullView(t.source), t.sha)
		if err != nil {
			slog.Warn("workflow runs: base workflows unreadable, so path filters match", "repo_id", repo.ID, "sha", t.sha, "error", err)
		}
		c.truncated = c.truncated || !same
	}
	return c
}
