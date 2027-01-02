package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

var (
	ErrRunNotWaiting      = errors.New("run is not waiting for approval")
	ErrRunNotFinished     = errors.New("run has not finished")
	ErrRunFinished        = errors.New("run has already finished")
	ErrNothingToRerun     = errors.New("no jobs to re-run")
	ErrRunNotRerunnable   = errors.New("workflow file of this run cannot be parsed")
	ErrRunHeadNoBranch    = errors.New("the head of this run's pull request isn't a branch")
	ErrWorkflowNotFound   = errors.New("workflow not found at this ref")
	ErrWorkflowNoDispatch = errors.New("workflow does not have a workflow_dispatch trigger")
	ErrDispatchRef        = errors.New("you can only dispatch a branch or a tag, by its short name")
	ErrWorkflowForbidden  = errors.New("forbidden: writing to this repository is required")
	ErrStepNotFound       = errors.New("step not found")
)

const noRunnerTimeout = 24 * time.Hour

const jobLease = 60 * time.Second

type WorkflowRunService struct {
	runs      *store.WorkflowRunStore
	secrets   *CISecretService
	schedules *store.WorkflowScheduleStore
	repos     *store.RepoStore
	users     *store.UserStore
	pulls     *store.PullStore
	repoSvc   *RepoService
	code      *CodeService
	cfg       config.CIConfig
	// Nil only in a test's partial wiring, where uses fails the parse.
	sources *ActionSourceService
	baseURL string
	now     func() time.Time
	// Called after the commit.
	onCompleted func(model.WorkflowRun)
	// Called after the commit when a Run is done reporting on its commit.
	onChecks func(repoID int64, sha string, result checksResult)
	// Lets a test wait for OnPush, which AfterPush runs in the background.
	pushDone func()
	envs     *CIEnvironmentService
	// Called after the commit with the users to ask.
	onReviewNeeded func(model.Repository, model.WorkflowRun, model.CIEnvironment, []int64)
	contributions  *ContributionService
}

func (s *WorkflowRunService) WithContributions(c *ContributionService) *WorkflowRunService {
	s.contributions = c
	return s
}

func (s *WorkflowRunService) WithCompleted(fn func(model.WorkflowRun)) *WorkflowRunService {
	s.onCompleted = fn
	return s
}

type checksResult int

const (
	checksPassed checksResult = iota
	checksFailed
	// checksUnread is for a fork's commit that perhaps nobody has read, which is no reason to merge.
	checksUnread
)

func (s *WorkflowRunService) WithChecksChanged(fn func(repoID int64, sha string, result checksResult)) *WorkflowRunService {
	s.onChecks = fn
	return s
}

func (s *WorkflowRunService) checksChanged(tx *store.WorkflowRunTx, run *model.WorkflowRun, result checksResult) {
	if s.onChecks != nil {
		repoID, sha := run.RepoID, run.SHA
		tx.AfterCommit(func() { s.onChecks(repoID, sha, result) })
	}
}

func (s *WorkflowRunService) notifyCompleted(tx *store.WorkflowRunTx, run *model.WorkflowRun) {
	result := checksFailed
	switch {
	case run.Status == model.CIStatusSuccess:
		result = checksPassed
	case run.NoSecrets:
		// It can fail before anybody has approved it.
		result = checksUnread
	}
	s.checksChanged(tx, run, result)
	if s.onCompleted == nil {
		return
	}
	snapshot := *run
	tx.AfterCommit(func() { s.onCompleted(snapshot) })
}

func (s *WorkflowRunService) WithSecrets(src *CISecretService) *WorkflowRunService {
	s.secrets = src
	return s
}

func (s *WorkflowRunService) WithSources(src *ActionSourceService) *WorkflowRunService {
	s.sources = src
	return s
}

func (s *WorkflowRunService) WithPushDone(fn func()) *WorkflowRunService {
	s.pushDone = fn
	return s
}

func NewWorkflowRunService(runs *store.WorkflowRunStore, repos *store.RepoStore, users *store.UserStore, pulls *store.PullStore,
	repoSvc *RepoService, code *CodeService, cfg config.CIConfig, baseURL string) *WorkflowRunService {
	return &WorkflowRunService{runs: runs, repos: repos, users: users, pulls: pulls, repoSvc: repoSvc, code: code, cfg: cfg, baseURL: baseURL, now: time.Now}
}

func (s *WorkflowRunService) GetRun(ctx context.Context, v RefView, number int) (*model.WorkflowRun, error) {
	run, err := s.runs.GetRunByNumber(ctx, v.repoID(), number)
	if err != nil {
		return nil, err
	}
	if !v.SeesRun(run) {
		return nil, sql.ErrNoRows
	}
	return run, nil
}

func (s *WorkflowRunService) ListRuns(ctx context.Context, repoID int64, limit int) ([]model.WorkflowRun, error) {
	return s.runs.ListRuns(ctx, repoID, limit)
}

func (s *WorkflowRunService) RunsByIDs(ctx context.Context, v RefView, ids []int64) ([]model.WorkflowRun, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	return s.runs.ListRunsByIDs(ctx, v.repoID(), v.pullSight(), ids)
}

// Each Job at its latest attempt.
func (s *WorkflowRunService) ListJobs(ctx context.Context, runID int64) ([]model.WorkflowJob, error) {
	return s.runs.CurrentJobs(ctx, runID)
}

func (s *WorkflowRunService) ListAllJobs(ctx context.Context, runID int64) ([]model.WorkflowJob, error) {
	return s.runs.AllJobs(ctx, runID)
}

func (s *WorkflowRunService) ListSteps(ctx context.Context, jobID int64) ([]model.WorkflowStep, error) {
	return s.runs.JobSteps(ctx, jobID)
}

func (s *WorkflowRunService) SetRepoEnabled(ctx context.Context, repoID int64, on bool) error {
	return s.runs.SetRepoCIEnabled(ctx, repoID, on)
}

func (s *WorkflowRunService) Approve(ctx context.Context, repo *model.Repository, number int, userID int64) error {
	if !s.repoSvc.CanWrite(ctx, repo, userID) {
		return ErrWorkflowForbidden
	}
	if err := s.requireEligible(ctx, repo); err != nil {
		return err
	}
	return s.mutateRun(ctx, repo, number, userID, func(ctx context.Context, tx *store.WorkflowRunTx, run *model.WorkflowRun) error {
		ok, err := tx.ApproveRun(ctx, run.ID)
		if err != nil {
			return err
		}
		if !ok {
			return ErrRunNotWaiting
		}
		stored, err := tx.RunSources(ctx, run.ID)
		if err != nil {
			return err
		}
		if err := s.checkSources(ctx, run, repo, sourceActions(stored)); err != nil {
			return err
		}
		run.Status = model.CIStatusQueued
		jobs, err := tx.CurrentJobs(ctx, run.ID)
		if err != nil {
			return err
		}
		if len(jobs) == 0 && run.FetchingSince == nil {
			return s.startFetch(ctx, tx, run)
		}
		return s.advance(ctx, tx, run, repo)
	})
}

func (s *WorkflowRunService) Cancel(ctx context.Context, repo *model.Repository, number int, userID int64) error {
	if !s.repoSvc.CanWrite(ctx, repo, userID) {
		return ErrWorkflowForbidden
	}
	return s.mutateRun(ctx, repo, number, userID, func(ctx context.Context, tx *store.WorkflowRunTx, run *model.WorkflowRun) error {
		if run.Status.Finished() {
			return ErrRunFinished
		}
		return s.cancelRun(ctx, tx, run, repo, &userID, "")
	})
}

func (s *WorkflowRunService) mutateRun(ctx context.Context, repo *model.Repository, number int, userID int64, fn func(context.Context, *store.WorkflowRunTx, *model.WorkflowRun) error) error {
	v, err := s.code.refAccess.View(ctx, repo, &userID)
	if err != nil {
		return err
	}
	found, err := s.GetRun(ctx, v, number)
	if err != nil {
		return err
	}
	return s.runs.InTx(ctx, func(ctx context.Context, tx *store.WorkflowRunTx) error {
		run, err := tx.LockRun(ctx, found.ID)
		if err != nil {
			return err
		}
		if !v.SeesRun(run) {
			return sql.ErrNoRows
		}
		return fn(ctx, tx, run)
	})
}

func (s *WorkflowRunService) SweepUnclaimed(ctx context.Context, now time.Time) (int, error) {
	stale, err := s.runs.StaleQueuedJobs(ctx, now.Add(-noRunnerTimeout))
	if err != nil {
		return 0, err
	}
	n := 0
	for _, j := range stale {
		cancelled, err := s.cancelStaleJob(ctx, j.ID)
		if err != nil {
			return n, err
		}
		if cancelled {
			n++
		}
	}
	return n, nil
}

func (s *WorkflowRunService) cancelStaleJob(ctx context.Context, jobID int64) (bool, error) {
	job, err := s.runs.GetJob(ctx, jobID)
	if err != nil {
		return false, err
	}
	cancelled := false
	err = s.runs.InTx(ctx, func(ctx context.Context, tx *store.WorkflowRunTx) error {
		run, err := tx.LockRun(ctx, job.RunID)
		if err != nil {
			return err
		}
		fresh, err := tx.GetJob(ctx, jobID)
		if err != nil || fresh.Status != model.CIStatusQueued {
			return err
		}
		repo, err := s.repos.GetByID(ctx, run.RepoID)
		if err != nil {
			return err
		}
		if err := s.setJobStatus(ctx, tx, run, repo, fresh, model.CIStatusCancelled, "no runner"); err != nil {
			return err
		}
		cancelled = true
		return s.advance(ctx, tx, run, repo)
	})
	return cancelled, err
}

func (s *WorkflowRunService) Run(ctx context.Context) {
	t, gates := time.NewTicker(time.Hour), time.NewTicker(gateSweepEvery)
	defer t.Stop()
	defer gates.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-gates.C:
			if err := s.SweepGates(ctx); err != nil {
				slog.Error("environment gate sweep failed", "error", err)
			}
			if err := s.SweepFetches(ctx); err != nil {
				slog.Error("workflow source fetch sweep failed", "error", err)
			}
		case <-t.C:
			if n, err := s.SweepUnclaimed(ctx, time.Now()); err != nil {
				slog.Error("workflow run sweep failed", "error", err)
			} else if n > 0 {
				slog.Info("workflow run sweep cancelled jobs with no runner", "jobs", n)
			}
		}
	}
}

// Returns nil when nothing is claimable.
func (s *WorkflowRunService) ClaimJob(ctx context.Context, labels []string, runnerID *int64) (*model.WorkflowJob, error) {
	return s.ClaimJobFor(ctx, model.JobClaim{Labels: labels, Protocol: runnerapi.Protocol, RunnerID: runnerID}, JobTokenHashes{}, nil)
}

type JobTokenHashes struct{ Job, Workflow string }

// prepare runs before the commit, and its error rolls the claim back, so a Job whose spec cannot be built stays queued
// instead of waiting out the lease.
func (s *WorkflowRunService) ClaimJobFor(ctx context.Context, c model.JobClaim, hashes JobTokenHashes, prepare func(context.Context, *model.WorkflowJob) error) (*model.WorkflowJob, error) {
	var claimed *model.WorkflowJob
	err := s.runs.InTx(ctx, func(ctx context.Context, tx *store.WorkflowRunTx) error {
		job, err := tx.ClaimQueuedJob(ctx, c, jobLease, s.cfg.MaxConcurrentRunsPerRepo)
		if err != nil || job == nil {
			return err
		}
		if hashes != (JobTokenHashes{}) {
			if err := tx.SetJobTokenHashes(ctx, job.ID, hashes.Job, hashes.Workflow); err != nil {
				return err
			}
		}
		run, err := tx.GetRun(ctx, job.RunID)
		if err != nil {
			return err
		}
		repo, err := s.repos.GetByID(ctx, run.RepoID)
		if err != nil {
			return err
		}
		if err := s.upsertJobStatus(ctx, tx, run, repo, job); err != nil {
			return err
		}
		claimed = job
		if prepare != nil {
			if err := prepare(ctx, job); err != nil {
				return err
			}
		}
		// Not advance: the Run is not locked here, and letting another Job past its gate twice would queue it twice.
		jobs, err := tx.CurrentJobs(ctx, run.ID)
		if err != nil {
			return err
		}
		return s.syncRunStatus(ctx, tx, run, jobs)
	})
	if err != nil {
		return nil, err
	}
	return claimed, nil
}

func (s *WorkflowRunService) GetJob(ctx context.Context, id int64) (*model.WorkflowJob, error) {
	return s.runs.GetJob(ctx, id)
}

func (s *WorkflowRunService) GetRunByID(ctx context.Context, id int64) (*model.WorkflowRun, error) {
	return s.runs.GetRun(ctx, id)
}

// false tells the runner to stop, because the Job was cancelled, finished or taken away.
func (s *WorkflowRunService) RenewLease(ctx context.Context, jobID, runnerID int64) (bool, error) {
	return s.runs.RenewLease(ctx, jobID, runnerID, jobLease)
}

func (s *WorkflowRunService) SetStepStatus(ctx context.Context, jobID int64, position int, status model.CIStatus) error {
	if status != model.CIStatusRunning && status != model.CIStatusSuccess && status != model.CIStatusFailure && status != model.CIStatusSkipped {
		return fmt.Errorf("a step cannot move to %q", status)
	}
	ok, err := s.runs.SetStepStatus(ctx, jobID, position, status)
	if err != nil {
		return err
	}
	if !ok {
		return ErrStepNotFound
	}
	return nil
}

func (s *WorkflowRunService) SweepLostJobs(ctx context.Context, now time.Time) (int, error) {
	lost, err := s.runs.LostRunningJobs(ctx, now)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, j := range lost {
		switch err := s.FinishJob(ctx, j.ID, model.CIStatusFailure, "runner lost"); {
		case err == nil:
			n++
		case errors.Is(err, ErrRunFinished):
		default:
			return n, err
		}
	}
	return n, nil
}

func (s *WorkflowRunService) FinishJob(ctx context.Context, jobID int64, result model.CIStatus, message string) error {
	return s.finishJob(ctx, jobID, jobResult{status: result, message: message})
}

type jobResult struct {
	status         model.CIStatus
	message        string
	outputs        map[string]string
	environmentURL string
}

func (s *WorkflowRunService) finishJob(ctx context.Context, jobID int64, res jobResult) error {
	result := res.status
	if result != model.CIStatusSuccess && result != model.CIStatusFailure && result != model.CIStatusCancelled {
		return fmt.Errorf("a job cannot finish as %q", result)
	}
	job, err := s.runs.GetJob(ctx, jobID)
	if err != nil {
		return err
	}
	return s.runs.InTx(ctx, func(ctx context.Context, tx *store.WorkflowRunTx) error {
		run, err := tx.LockRun(ctx, job.RunID)
		if err != nil {
			return err
		}
		fresh, err := tx.GetJob(ctx, jobID)
		if err != nil {
			return err
		}
		if fresh.Status.Finished() {
			return ErrRunFinished
		}
		repo, err := s.repos.GetByID(ctx, run.RepoID)
		if err != nil {
			return err
		}
		if err := s.setJobStatus(ctx, tx, run, repo, fresh, result, res.message); err != nil {
			return err
		}
		if res.environmentURL != "" {
			if err := tx.SetJobEnvironmentURL(ctx, jobID, res.environmentURL); err != nil {
				return err
			}
		}
		if len(res.outputs) > 0 {
			if err := tx.SetJobOutputs(ctx, jobID, res.outputs); err != nil {
				return err
			}
		}
		return s.advance(ctx, tx, run, repo)
	})
}
