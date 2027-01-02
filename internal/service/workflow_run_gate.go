package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/workflow"
	"github.com/mkappworks-dev/cloudzilla-app/internal/jobgrant"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

const (
	gateSweepEvery = 15 * time.Second
	gateSweepBatch = 100
	reviewExpiry   = 30 * 24 * time.Hour
)

// supersededBy doesn't name a private Run: the older one can be visible.
func supersededBy(run *model.WorkflowRun) string {
	if run.Private() {
		return "Superseded by a newer run"
	}
	return fmt.Sprintf("Superseded by run #%d", run.Number)
}

// gate decides about a Job whose needs and if have passed. It reads the rules every time, so tightening an environment
// covers the Jobs that already wait.
func (s *WorkflowRunService) gate(ctx context.Context, tx *store.WorkflowRunTx, run *model.WorkflowRun, repo *model.Repository, job *model.WorkflowJob, in releaseInput) (status model.CIStatus, msg string, ready bool, err error) {
	refuse := func(format string, a ...any) (model.CIStatus, string, bool, error) {
		return model.CIStatusFailure, fmt.Sprintf(format, a...), true, nil
	}
	if run.NoSecrets {
		return refuse("a pull request from a fork can't deploy")
	}
	arrived := job.GateAt == nil
	env, refusal, err := s.jobEnvironment(ctx, tx, run, repo, job, in)
	if err != nil {
		return "", "", false, err
	}
	if refusal != "" {
		if !arrived {
			return model.CIStatusCancelled, refusal, true, nil
		}
		return refuse("%s", refusal)
	}
	if !allowsRef(env.CIEnvironmentRules, run) {
		return refuse("%s may not deploy to %s", refLabel(run), env.Name)
	}
	now := s.now()
	if arrived {
		if err := tx.EnterGate(ctx, job.ID, env, now); err != nil {
			return "", "", false, err
		}
		job.EnvironmentID, job.Environment, job.GateAt = &env.ID, env.Name, &now
		if err := s.supersedeAtGate(ctx, tx, run, repo, env.ID); err != nil {
			return "", "", false, err
		}
	}
	review, err := s.reviewOf(ctx, tx, job)
	if err != nil {
		return "", "", false, err
	}
	var hold string
	until := job.GateAt.Add(time.Duration(env.WaitMinutes) * time.Minute)
	switch {
	case review != nil && review.Decision == model.DeploymentRejected:
		return refuse("the deployment to %s was rejected", env.Name)
	case review != nil && review.Decision == model.DeploymentBypassed:
	case review == nil && env.RequireReview && now.Sub(*job.GateAt) >= reviewExpiry:
		return model.CIStatusCancelled, "nobody reviewed it", true, nil
	case review == nil && env.RequireReview:
		hold = model.ReviewMessage + env.Name
	case now.Before(until):
		hold = "Waiting until " + untilLabel(until, now)
	}
	// A re-run of an older Run is somebody's rollback, so only a first attempt gives way to a newer Run. A Job that waited
	// looks again when it is let go: two Runs that arrived at the same moment did not see each other.
	if (hold != "" || !arrived) && run.Attempt == 1 && run.Event != model.RunEventDispatch {
		newer, err := tx.NewerRunAtGate(ctx, run, env.ID)
		if err != nil {
			return "", "", false, err
		}
		if newer != nil {
			return model.CIStatusCancelled, supersededBy(newer), true, nil
		}
	}
	if hold == "" {
		return model.CIStatusQueued, "", true, nil
	}
	if job.Message == hold {
		return "", "", false, nil
	}
	if review == nil && env.RequireReview {
		s.askForReview(tx, run, repo, env, in.jobs)
	}
	if err := tx.SetJobMessage(ctx, job.ID, hold); err != nil {
		return "", "", false, err
	}
	job.Message = hold
	return "", "", false, s.upsertJobStatus(ctx, tx, run, repo, job)
}

// The refusal is empty when the environment is found.
func (s *WorkflowRunService) jobEnvironment(ctx context.Context, tx *store.WorkflowRunTx, run *model.WorkflowRun, repo *model.Repository, job *model.WorkflowJob, in releaseInput) (env *model.CIEnvironment, refusal string, err error) {
	if job.GateAt != nil {
		if job.EnvironmentID != nil {
			env, err = tx.LockEnvironmentByID(ctx, *job.EnvironmentID)
		}
		if err == nil && env == nil {
			refusal = deletedEnvironment(job)
		}
		return env, refusal, err
	}
	if err := in.load(ctx, job.Needs); err != nil {
		return nil, "", err
	}
	exprs, _ := s.jobContext(ctx, run, repo, job, in)
	name, err := workflow.Interpolate(job.EnvironmentExpr, exprs)
	switch name = strings.TrimSpace(name); {
	case err != nil:
		return nil, "environment: " + err.Error(), nil
	case name == "":
		return nil, "the environment name is empty", nil
	case !workflow.ValidEnvironmentName(name):
		return nil, "the environment name is not valid", nil
	}
	if env, err = tx.LockEnvironment(ctx, repo.ID, name); err == nil && env == nil {
		refusal = fmt.Sprintf("no environment named %s: create it under Settings, CI/CD", name)
	}
	return env, refusal, err
}

func deletedEnvironment(job *model.WorkflowJob) string {
	return "the environment " + job.Environment + " was deleted"
}

func (s *WorkflowRunService) reviewOf(ctx context.Context, tx *store.WorkflowRunTx, job *model.WorkflowJob) (*model.DeploymentReview, error) {
	reviews, err := tx.DeploymentReviews(ctx, []int64{job.RunID})
	if err != nil {
		return nil, err
	}
	return latestReview(reviews, job.Attempt, *job.EnvironmentID), nil
}

// A bypass always comes last, and it decides over an approval.
func latestReview(reviews []model.DeploymentReview, attempt int, envID int64) *model.DeploymentReview {
	for i := len(reviews) - 1; i >= 0; i-- {
		if v := &reviews[i]; v.Attempt == attempt && v.EnvironmentID != nil && *v.EnvironmentID == envID {
			return v
		}
	}
	return nil
}

// Branches and tags have a list each, so that a tag named main does not pass for the branch.
func allowsRef(r model.CIEnvironmentRules, run *model.WorkflowRun) bool {
	if !r.RestrictRefs {
		return true
	}
	if b, ok := strings.CutPrefix(run.Ref, "refs/heads/"); ok {
		return workflow.MatchRefPatterns(r.BranchPatterns, b)
	}
	if t, ok := strings.CutPrefix(run.Ref, "refs/tags/"); ok {
		return workflow.MatchRefPatterns(r.TagPatterns, t)
	}
	return false
}

func refLabel(run *model.WorkflowRun) string {
	if b, ok := strings.CutPrefix(run.Ref, "refs/heads/"); ok {
		return "branch " + b
	}
	if t, ok := strings.CutPrefix(run.Ref, "refs/tags/"); ok {
		return "tag " + t
	}
	if run.Event == model.RunEventQueue {
		return "a merge queue"
	}
	return "a pull request"
}

func untilLabel(until, now time.Time) string {
	until, now = until.UTC(), now.UTC()
	if until.Year() == now.Year() && until.YearDay() == now.YearDay() {
		return until.Format("15:04 UTC")
	}
	return until.Format("Jan 2, 15:04 UTC")
}

// It happens here and not at the push, so a newer Run whose build fails replaces nothing.
func (s *WorkflowRunService) supersedeAtGate(ctx context.Context, tx *store.WorkflowRunTx, run *model.WorkflowRun, repo *model.Repository, envID int64) error {
	if run.Event == model.RunEventDispatch {
		return nil
	}
	older, err := tx.OlderRunsAtGate(ctx, run, envID)
	if err != nil {
		return err
	}
	for _, r := range older {
		locked, err := tx.LockRun(ctx, r.ID)
		if err != nil {
			return err
		}
		if err := s.cancelAtGate(ctx, tx, locked, repo, supersededBy(run), func(j *model.WorkflowJob) bool {
			return j.AtGate() && j.EnvironmentID != nil && *j.EnvironmentID == envID
		}); err != nil {
			return err
		}
	}
	return nil
}

func (s *WorkflowRunService) cancelAtGate(ctx context.Context, tx *store.WorkflowRunTx, run *model.WorkflowRun, repo *model.Repository, msg string, match func(*model.WorkflowJob) bool) error {
	jobs, err := tx.CurrentJobs(ctx, run.ID)
	if err != nil {
		return err
	}
	for i := range jobs {
		if !match(&jobs[i]) {
			continue
		}
		if err := s.setJobStatus(ctx, tx, run, repo, &jobs[i], model.CIStatusCancelled, msg); err != nil {
			return err
		}
	}
	return s.advance(ctx, tx, run, repo)
}

// SweepGates advances the Runs whose wait is over, one way or the other.
func (s *WorkflowRunService) SweepGates(ctx context.Context) error {
	now := s.now()
	ids, err := s.runs.RunsDueAtGate(ctx, now, now.Add(-reviewExpiry), gateSweepBatch)
	if err != nil {
		return err
	}
	return s.recheckGates(ctx, ids)
}

func (s *WorkflowRunService) recheckGates(ctx context.Context, runIDs []int64) error {
	var errs []error
	for _, id := range runIDs {
		if err := s.recheckGate(ctx, id); err != nil {
			errs = append(errs, fmt.Errorf("run %d: %w", id, err))
		}
	}
	return errors.Join(errs...)
}

func (s *WorkflowRunService) recheckGate(ctx context.Context, runID int64) error {
	return s.runs.InTx(ctx, func(ctx context.Context, tx *store.WorkflowRunTx) error {
		run, err := tx.TryLockRun(ctx, runID)
		if err != nil || run == nil {
			return err
		}
		repo, err := s.repos.GetByID(ctx, run.RepoID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		jobs, err := tx.CurrentJobs(ctx, run.ID)
		if err != nil {
			return err
		}
		orphaned := func(j *model.WorkflowJob) bool {
			return j.GateAt != nil && j.EnvironmentID == nil && (j.Status == model.CIStatusWaiting || j.Status == model.CIStatusQueued)
		}
		if i := slices.IndexFunc(jobs, func(j model.WorkflowJob) bool { return orphaned(&j) }); i >= 0 {
			return s.cancelAtGate(ctx, tx, run, repo, deletedEnvironment(&jobs[i]), orphaned)
		}
		if _, ok, err := s.eligible(ctx, repo); err != nil || !ok {
			return err
		}
		return s.advance(ctx, tx, run, repo)
	})
}

// The sweep does the same within gateSweepEvery; this only makes a change to an environment show at once.
func (s *WorkflowRunService) afterEnvironmentChange(ctx context.Context, runIDs []int64) {
	if err := s.recheckGates(ctx, runIDs); err != nil {
		slog.Error("recheck jobs after an environment change", "error", err)
	}
}

// startersOf is who stands behind an action: the user, or for a Workflow token the people who started its Run.
// Otherwise a workflow could dispatch its own deployment as the bot and leave its author free to approve it.
func (s *WorkflowRunService) startersOf(ctx context.Context, userID int64) ([]int64, error) {
	g := jobgrant.For(ctx, userID)
	if g == nil {
		return []int64{userID}, nil
	}
	job, err := s.runs.GetJob(ctx, g.JobID)
	if err != nil {
		return nil, fmt.Errorf("job of the workflow token: %w", err)
	}
	run, err := s.runs.GetRun(ctx, job.RunID)
	if err != nil {
		return nil, err
	}
	people := append([]int64{userID}, run.Starters...)
	if run.TriggerUserID != nil {
		people = append(people, *run.TriggerUserID)
	}
	return people, nil
}

func addStarters(have, more []int64) []int64 {
	for _, id := range more {
		if !slices.Contains(have, id) {
			have = append(have, id)
		}
	}
	return have
}
