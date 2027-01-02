package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/jobgrant"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

const MaxReviewComment = 1000

var (
	ErrReviewForbidden  = errors.New("forbidden: this environment asks somebody else")
	ErrReviewOwnRun     = errors.New("the person who started a run can't approve its deployment")
	ErrReviewStale      = errors.New("the run has been re-run since")
	ErrReviewNotWaiting = errors.New("no job of this run waits for a decision on this environment")
	ErrReviewComment    = fmt.Errorf("a comment is at most %d characters", MaxReviewComment)
)

func (s *WorkflowRunService) WithEnvironments(envs *CIEnvironmentService, onReviewNeeded func(model.Repository, model.WorkflowRun, model.CIEnvironment, []int64)) *WorkflowRunService {
	s.envs, s.onReviewNeeded = envs, onReviewNeeded
	return s
}

// DeploymentGate is an environment that Jobs of a Run wait for.
type DeploymentGate struct {
	Environment *model.CIEnvironment
	Jobs        []model.WorkflowJob
	Approval    *model.DeploymentReview
	// Zero when no timer runs.
	Until                          time.Time
	NeedsReview                    bool
	MayApprove, MayReject, MayPass bool
	// Set for a reviewer who can't approve because the Run is their own.
	OwnRun bool
	// The people who may review here, and how many of them can't see the Run because its branch is private.
	Reviewers, Uninvited int
}

func (s *WorkflowRunService) DeploymentGates(ctx context.Context, repo *model.Repository, run *model.WorkflowRun, jobs []model.WorkflowJob, reviews []model.DeploymentReview, viewer *int64) ([]DeploymentGate, error) {
	var out []DeploymentGate
	at := map[int64]int{}
	now := s.now()
	for _, j := range jobs {
		if !j.AtGate() || j.EnvironmentID == nil {
			continue
		}
		i, ok := at[*j.EnvironmentID]
		if !ok {
			env, err := s.envs.envs.GetByID(ctx, *j.EnvironmentID)
			if err != nil {
				return nil, err
			}
			i = len(out)
			at[env.ID] = i
			g := DeploymentGate{Environment: env, Approval: latestReview(reviews, run.Attempt, env.ID)}
			g.NeedsReview = env.RequireReview && g.Approval == nil
			if viewer != nil {
				if err := s.standing(ctx, repo, run, &g, *viewer, s.repoSvc.WouldManage(ctx, repo, *viewer)); err != nil {
					return nil, err
				}
			}
			if g.NeedsReview && run.Private() {
				if g.Reviewers, g.Uninvited, err = s.uninvitedReviewers(ctx, repo, run, env.ID); err != nil {
					return nil, err
				}
			}
			out = append(out, g)
		}
		g := &out[i]
		g.Jobs = append(g.Jobs, j)
		if until := j.GateAt.Add(time.Duration(g.Environment.WaitMinutes) * time.Minute); until.After(now) && until.After(g.Until) {
			g.Until = until
		}
	}
	return out, nil
}

func (s *WorkflowRunService) uninvitedReviewers(ctx context.Context, repo *model.Repository, run *model.WorkflowRun, envID int64) (all, uninvited int, err error) {
	ids, err := s.envs.envs.ReviewerIDs(ctx, envID)
	if err != nil {
		return 0, 0, err
	}
	for _, id := range ids {
		v, err := s.code.refAccess.View(ctx, repo, &id)
		if err != nil {
			return 0, 0, err
		}
		if !v.SeesRun(run) {
			uninvited++
		}
	}
	return len(ids), uninvited, nil
}

func (s *WorkflowRunService) standing(ctx context.Context, repo *model.Repository, run *model.WorkflowRun, g *DeploymentGate, userID int64, manages bool) error {
	if jobgrant.Present(ctx) || !s.repoSvc.CanRead(ctx, repo, &userID) {
		return nil
	}
	if err := s.contributions.WouldBan(ctx, repo, userID); errors.Is(err, ErrBanned) {
		return nil
	} else if err != nil {
		return err
	}
	g.MayPass = g.Environment.AllowAdminBypass && manages
	if !g.NeedsReview {
		return nil
	}
	ids, err := s.envs.envs.ReviewerIDs(ctx, g.Environment.ID)
	if err != nil {
		return err
	}
	if slices.Contains(ids, userID) {
		g.MayReject = true
		g.OwnRun = g.Environment.BlockSelfApproval && run.StartedBy(userID)
		g.MayApprove = !g.OwnRun
	}
	return nil
}

type DeploymentDecisionInput struct {
	Environment string
	// The attempt the form was drawn for, so that nobody approves a re-run they have not seen.
	Attempt  int
	Decision model.DeploymentDecision
	Comment  string
}

func (s *WorkflowRunService) ReviewDeployment(ctx context.Context, repo *model.Repository, number int, userID int64, in DeploymentDecisionInput) error {
	if jobgrant.Present(ctx) || !s.repoSvc.CanRead(ctx, repo, &userID) {
		return ErrReviewForbidden
	}
	if err := s.contributions.CheckBan(ctx, repo, userID); err != nil {
		return err
	}
	in.Comment = strings.TrimSpace(in.Comment)
	if utf8.RuneCountInString(in.Comment) > MaxReviewComment {
		return ErrReviewComment
	}
	if in.Decision != model.DeploymentRejected {
		if err := s.requireEligible(ctx, repo); err != nil {
			return err
		}
	}
	var decided *model.CIEnvironment
	err := s.mutateRun(ctx, repo, number, userID, func(ctx context.Context, tx *store.WorkflowRunTx, run *model.WorkflowRun) error {
		if run.Attempt != in.Attempt {
			return ErrReviewStale
		}
		g, err := s.lockGate(ctx, tx, run, in.Environment)
		if err != nil {
			return err
		}
		manages := in.Decision == model.DeploymentBypassed && g.Environment.AllowAdminBypass && s.repoSvc.CanManage(ctx, repo, userID)
		if err := s.standing(ctx, repo, run, g, userID, manages); err != nil {
			return err
		}
		if err := g.allows(in.Decision); err != nil {
			return err
		}
		if err := tx.InsertDeploymentReview(ctx, &model.DeploymentReview{RunID: run.ID, Attempt: run.Attempt, EnvironmentID: &g.Environment.ID,
			Environment: g.Environment.Name, UserID: &userID, Decision: in.Decision, Comment: in.Comment, CreatedAt: s.now()}); err != nil {
			return err
		}
		decided = g.Environment
		return s.advance(ctx, tx, run, repo)
	})
	if err == nil && in.Decision == model.DeploymentBypassed {
		s.envs.record(ctx, repo, userID, model.AuditActionCIEnvironmentBypass, map[string]any{"environment": decided.Name, "run": number, "attempt": in.Attempt})
	}
	return err
}

func (g *DeploymentGate) allows(d model.DeploymentDecision) error {
	switch {
	case d == model.DeploymentBypassed && g.MayPass, d == model.DeploymentApproved && g.MayApprove, d == model.DeploymentRejected && g.MayReject:
		return nil
	case d != model.DeploymentBypassed && !g.NeedsReview:
		return ErrReviewNotWaiting
	case d == model.DeploymentApproved && g.OwnRun:
		return ErrReviewOwnRun
	}
	return ErrReviewForbidden
}

func (s *WorkflowRunService) lockGate(ctx context.Context, tx *store.WorkflowRunTx, run *model.WorkflowRun, name string) (*DeploymentGate, error) {
	jobs, err := tx.CurrentJobs(ctx, run.ID)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(jobs, func(j model.WorkflowJob) bool {
		return j.AtGate() && j.EnvironmentID != nil && strings.EqualFold(j.Environment, name)
	})
	if i < 0 {
		return nil, ErrReviewNotWaiting
	}
	env, err := tx.LockEnvironmentByID(ctx, *jobs[i].EnvironmentID)
	if err != nil {
		return nil, err
	}
	if env == nil {
		return nil, ErrReviewNotWaiting
	}
	approval, err := s.reviewOf(ctx, tx, &jobs[i])
	if err != nil {
		return nil, err
	}
	return &DeploymentGate{Environment: env, Approval: approval, NeedsReview: env.RequireReview && approval == nil}, nil
}

func (s *WorkflowRunService) DeploymentReviews(ctx context.Context, runIDs []int64) ([]model.DeploymentReview, error) {
	return s.runs.DeploymentReviews(ctx, runIDs)
}

// askForReview tells the reviewers once for all the Jobs of an attempt that hold on the environment.
func (s *WorkflowRunService) askForReview(tx *store.WorkflowRunTx, run *model.WorkflowRun, repo *model.Repository, env *model.CIEnvironment, jobs []model.WorkflowJob) {
	asked := slices.ContainsFunc(jobs, func(j model.WorkflowJob) bool {
		return j.AwaitsReview() && j.EnvironmentID != nil && *j.EnvironmentID == env.ID
	})
	if asked || s.onReviewNeeded == nil {
		return
	}
	r, e, snapshot := *repo, *env, *run
	tx.AfterCommit(func() {
		concurrency.Go("workflow_run.ask_for_review", func() {
			ctx := context.Background()
			ids, err := s.envs.envs.ReviewerIDs(ctx, e.ID)
			if err != nil {
				slog.Error("reviewers of an environment", "environment_id", e.ID, "error", err)
				return
			}
			if e.BlockSelfApproval {
				ids = slices.DeleteFunc(ids, snapshot.StartedBy)
			}
			s.onReviewNeeded(r, snapshot, e, ids)
		})
	})
}
