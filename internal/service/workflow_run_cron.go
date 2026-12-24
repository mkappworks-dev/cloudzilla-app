package service

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"time"

	"github.com/go-git/go-git/v5/plumbing/protocol/packp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/workflow"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

const (
	schedulePollInterval = 30 * time.Second
	scheduleBatch        = 20
	// Shorter than the floor, so a Run whose claimer died before recording it is not started twice.
	scheduleLease = 2 * time.Minute
	// Five minutes, less the lateness of one poll: without the slack */5 would lose a tick whenever the previous one
	// was picked up late.
	scheduleFloor = 5*time.Minute - schedulePollInterval
	// How late a tick that fails to start is still retried, once per lease.
	scheduleRetryFor = time.Hour
)

var errScheduledTooSoon = errors.New("the previous scheduled run started less than 5 minutes ago")

func (s *WorkflowRunService) WithSchedules(schedules *store.WorkflowScheduleStore) *WorkflowRunService {
	s.schedules = schedules
	return s
}

func (s *WorkflowRunService) WithClock(now func() time.Time) *WorkflowRunService {
	s.now = now
	return s
}

func movesBranch(commands []*packp.Command, branch string) bool {
	for _, cmd := range commands {
		if cmd.Name.IsBranch() && cmd.Name.Short() == branch {
			return true
		}
	}
	return false
}

// SyncSchedules rebuilds the repository's schedules from its default branch. It ignores the CI switches, so turning CI
// back on finds them current.
func (s *WorkflowRunService) SyncSchedules(ctx context.Context, repoID int64) {
	err := s.schedules.Sync(ctx, repoID, func(repo model.Repository) ([]model.WorkflowSchedule, error) {
		sha, ok, err := s.defaultTip(ctx, &repo)
		if err != nil || !ok {
			return nil, err
		}
		files, err := s.code.WorkflowFilesAt(ctx, repo.OwnerName, repo.Name, sha)
		if err != nil {
			return nil, err
		}
		var out []model.WorkflowSchedule
		for _, f := range files {
			wf, parseErr := s.parseWorkflow(f.Path, f.Content, f.Err)
			if parseErr != "" {
				continue
			}
			for _, expr := range wf.On.Schedule {
				cron, err := workflow.ParseCron(expr)
				if err != nil {
					return nil, err
				}
				out = append(out, model.WorkflowSchedule{WorkflowPath: f.Path, Cron: expr, NextRunAt: cron.NextAfter(s.now())})
			}
		}
		return out, nil
	})
	if err != nil {
		slog.Error("workflow schedules: sync failed", "repo_id", repoID, "error", err)
	}
}

// ResolveRef alone would fall back to a tag of the same name.
func (s *WorkflowRunService) defaultTip(ctx context.Context, repo *model.Repository) (string, bool, error) {
	if !s.code.HasBranch(ctx, repo.OwnerName, repo.Name, repo.DefaultBranch) {
		return "", false, nil
	}
	commit, _, err := s.code.ResolveRef(ctx, repo.OwnerName, repo.Name, repo.DefaultBranch)
	if err != nil {
		return "", false, err
	}
	return commit.Hash.String(), true, nil
}

func (s *WorkflowRunService) RunSchedules(ctx context.Context) {
	ticker := time.NewTicker(schedulePollInterval)
	defer ticker.Stop()
	for {
		if err := s.StartDueSchedules(ctx); err != nil && ctx.Err() == nil {
			slog.Error("workflow schedules: poll failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *WorkflowRunService) StartDueSchedules(ctx context.Context) error {
	for {
		due, err := s.schedules.ClaimDue(ctx, s.now(), scheduleLease, scheduleBatch)
		if err != nil {
			return err
		}
		for _, sch := range due {
			// Possible only for a row another version wrote; the next sync replaces it.
			cron, err := workflow.ParseCron(sch.Cron)
			if err != nil {
				slog.Error("workflow schedules: unreadable cron", "repo_id", sch.RepoID, "workflow", sch.WorkflowPath, "error", err)
				continue
			}
			if err := s.startScheduled(ctx, sch); err != nil {
				// Not advancing keeps the tick: the lease runs out and a later poll takes it.
				if ctx.Err() != nil {
					return err
				}
				slog.Error("workflow schedules: start failed", "repo_id", sch.RepoID, "workflow", sch.WorkflowPath, "error", err)
				if s.now().Sub(sch.NextRunAt) < scheduleRetryFor {
					continue
				}
			}
			if err := s.schedules.Advance(ctx, sch.ID, cron.NextAfter(s.now())); err != nil {
				return err
			}
		}
		if len(due) < scheduleBatch {
			return nil
		}
	}
}

func (s *WorkflowRunService) startScheduled(ctx context.Context, sch model.WorkflowSchedule) error {
	repo, err := s.repos.GetByID(ctx, sch.RepoID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	// Whoever controls the upstream would otherwise run code here with the repository's secrets.
	if repo.IsMirror {
		return nil
	}
	sha, ok, err := s.defaultTip(ctx, repo)
	if err != nil || !ok {
		return err
	}
	_, err = s.createRuns(ctx, repo, runTrigger{
		event: model.RunEventSchedule, ref: "refs/heads/" + repo.DefaultBranch, sha: sha, source: repo, onlyPath: sch.WorkflowPath,
	})
	if errors.Is(err, errScheduledTooSoon) {
		return nil
	}
	return err
}
