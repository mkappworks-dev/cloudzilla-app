package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/workflow"
	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

const fetchAbandonedAfter = 5 * time.Minute

type unresolved struct{}

func (unresolved) Resolve(workflow.Uses, bool) (*workflow.Source, error) {
	return nil, workflow.ErrPending
}

// parseHead reads the file without the sources it names: enough for its triggers, not for its Jobs when uses is true.
func (s *WorkflowRunService) parseHead(file string, content []byte, readErr string) (wf *workflow.Workflow, uses bool, parseErr string) {
	if readErr != "" {
		return nil, false, file + ": " + readErr
	}
	if s.sources == nil {
		wf, errs := workflow.ParseWithLimits(file, content, s.limits())
		return wf, false, parseErrors(errs)
	}
	wf, errs := workflow.ParseWithUses(file, content, s.limits(), unresolved{})
	return wf, len(errs) > 0, parseErrors(errs)
}

func parseErrors(errs []workflow.Error) string {
	var msgs []string
	for _, e := range errs {
		if !e.Pending {
			msgs = append(msgs, e.Error())
		}
	}
	return strings.Join(msgs, "\n")
}

type resolution struct {
	wf       *workflow.Workflow
	sources  []model.RunSource
	missing  []workflow.Origin
	parseErr string
	// Whether the missing ones may be fetched now.
	fetch bool
}

func (r *resolution) complete() bool { return r.parseErr == "" && len(r.missing) == 0 }

func (r *resolution) repoID(o workflow.Origin) int64 {
	for _, s := range r.sources {
		if s.Host == o.Host && s.Owner == o.Owner && s.Repo == o.Repo && s.SHA == o.SHA {
			return s.RepoID
		}
	}
	return 0
}

// resolveUses prefers what the Run already holds, so that a re-run keeps its commits.
func (s *WorkflowRunService) resolveUses(ctx context.Context, run *model.WorkflowRun, repo *model.Repository, stored []model.RunSource) (*resolution, error) {
	if s.sources == nil {
		wf, _, parseErr := s.parseHead(run.WorkflowPath, []byte(run.WorkflowContent), "")
		return &resolution{wf: wf, parseErr: parseErr}, nil
	}
	caller, err := s.sourceCaller(ctx, run, repo)
	if err != nil {
		return nil, err
	}
	r := s.sources.resolver(ctx, caller).replaying(stored)
	wf, errs := workflow.ParseWithUses(run.WorkflowPath, []byte(run.WorkflowContent), s.limits(), r)
	if r.failure != nil {
		return nil, r.failure
	}
	return &resolution{wf: wf, sources: r.found, missing: r.missing, parseErr: parseErrors(errs)}, nil
}

// resolveAndFetch goes on until nothing is missing: a fetched file can name others.
func (s *WorkflowRunService) resolveAndFetch(ctx context.Context, run *model.WorkflowRun, repo *model.Repository, stored []model.RunSource) (*resolution, error) {
	ctx, cancel := context.WithTimeout(ctx, actionFetchTimeout)
	defer cancel()
	for {
		res, err := s.resolveUses(ctx, run, repo, stored)
		if err != nil || res.complete() || res.parseErr != "" {
			return res, err
		}
		for _, o := range res.missing {
			if err := s.sources.fetch(ctx, o); err != nil {
				var said *SourceError
				if !errors.As(err, &said) {
					return nil, err
				}
				res.parseErr = fmt.Sprintf("%s: %s: %v", run.WorkflowPath, actionLabel(o), said)
				return res, nil
			}
		}
		if ctx.Err() != nil {
			res.parseErr = run.WorkflowPath + ": " + errActionFetchTime.Error()
			return res, nil
		}
		stored = res.sources
	}
}

// Before a writer approves a fork's Run, no request leaves the server for what the fork alone wrote.
func (s *WorkflowRunService) mayFetch(ctx context.Context, run *model.WorkflowRun, repo *model.Repository) (bool, error) {
	if !run.AwaitsApproval() {
		return true, nil
	}
	caller, err := s.sourceCaller(ctx, run, repo)
	if err != nil || run.PullRequestID == nil {
		return false, err
	}
	pr, err := s.pulls.GetByID(ctx, *run.PullRequestID)
	if err != nil {
		return false, err
	}
	return s.code.SameWorkflowsAsBranch(ctx, FullView(repo), pr.BaseBranch, FullView(caller.commits), run.SHA)
}

func (s *WorkflowRunService) startFetch(ctx context.Context, tx *store.WorkflowRunTx, run *model.WorkflowRun) error {
	now := s.now()
	run.FetchingSince = &now
	tx.AfterCommit(func() {
		id, attempt := run.ID, run.Attempt
		concurrency.Go("workflow_run.finish_fetch", func() { s.finishFetch(context.WithoutCancel(ctx), id, attempt) })
	})
	return tx.SetRunFetching(ctx, run.ID, &now)
}

// finishFetch gives a Run without Jobs its Jobs, or its error. It holds no lock while it waits for another host.
func (s *WorkflowRunService) finishFetch(ctx context.Context, runID int64, attempt int) {
	err := func() error {
		run, err := s.runs.GetRun(ctx, runID)
		if err != nil {
			return err
		}
		repo, err := s.repos.GetByID(ctx, run.RepoID)
		if err != nil {
			return err
		}
		stored, err := s.runs.RunSources(ctx, runID)
		if err != nil {
			return err
		}
		may, err := s.mayFetch(ctx, run, repo)
		if err != nil {
			return err
		}
		resolve := s.resolveUses
		if may {
			resolve = s.resolveAndFetch
		}
		res, err := resolve(ctx, run, repo, stored)
		if err != nil {
			slog.Error("workflow runs: resolving sources failed", "run_id", runID, "error", err)
			res = &resolution{parseErr: run.WorkflowPath + ": the server could not read its actions: try again"}
		}
		return s.settleFetch(ctx, runID, attempt, repo, res)
	}()
	if err != nil {
		slog.Error("workflow runs: fetch not finished", "run_id", runID, "error", err)
	}
}

func (s *WorkflowRunService) settleFetch(ctx context.Context, runID int64, attempt int, repo *model.Repository, res *resolution) error {
	return s.runs.InTx(ctx, func(ctx context.Context, tx *store.WorkflowRunTx) error {
		run, err := tx.LockRun(ctx, runID)
		if err != nil || run.Attempt != attempt || run.FetchingSince == nil {
			return err
		}
		if err := tx.SetRunFetching(ctx, runID, nil); err != nil || run.Status.Finished() {
			return err
		}
		if _, ok, err := s.eligible(ctx, repo); err != nil {
			return err
		} else if !ok {
			return s.cancelRun(ctx, tx, run, repo, nil, "CI is off")
		}
		if err := tx.ReplaceRunSources(ctx, runID, res.sources); err != nil {
			return err
		}
		switch {
		case res.parseErr != "":
			return s.failRun(ctx, tx, repo, run, res.parseErr)
		case len(res.missing) > 0:
			// Approved after this resolve had decided not to fetch.
			if !run.AwaitsApproval() {
				return s.startFetch(ctx, tx, run)
			}
			return nil
		}
		if run.Attempt > 1 {
			if err := s.clearParseFailure(ctx, tx, repo, run); err != nil {
				return err
			}
		}
		if err := s.insertJobs(ctx, tx, repo, run, res, nil); err != nil {
			return err
		}
		return s.advance(ctx, tx, run, repo)
	})
}

func (s *WorkflowRunService) failRun(ctx context.Context, tx *store.WorkflowRunTx, repo *model.Repository, run *model.WorkflowRun, msg string) error {
	run.Status, run.Error = model.CIStatusFailure, msg
	if err := tx.SetRunError(ctx, run.ID, msg); err != nil {
		return err
	}
	if err := tx.UpdateRunState(ctx, run.ID, run.Status); err != nil {
		return err
	}
	s.notifyCompleted(tx, run)
	return s.upsertParseFailure(ctx, tx, repo, run)
}

func (s *WorkflowRunService) SweepFetches(ctx context.Context) error {
	ids, err := s.runs.RunsFetchingSince(ctx, s.now().Add(-fetchAbandonedAfter))
	if err != nil {
		return err
	}
	var errs []error
	for _, id := range ids {
		if err := s.abandonFetch(ctx, id); err != nil {
			errs = append(errs, fmt.Errorf("run %d: %w", id, err))
		}
	}
	return errors.Join(errs...)
}

func (s *WorkflowRunService) abandonFetch(ctx context.Context, id int64) error {
	run, err := s.runs.GetRun(ctx, id)
	if err != nil {
		return err
	}
	repo, err := s.repos.GetByID(ctx, run.RepoID)
	if err != nil {
		return err
	}
	return s.settleFetch(ctx, id, run.Attempt, repo, &resolution{
		parseErr: run.WorkflowPath + ": the server stopped while it fetched the actions: re-run to try again",
	})
}

func (s *WorkflowRunService) checkSources(ctx context.Context, run *model.WorkflowRun, repo *model.Repository, actions []model.JobAction) error {
	if s.sources == nil || len(actions) == 0 {
		return nil
	}
	caller, err := s.sourceCaller(ctx, run, repo)
	if err != nil {
		return err
	}
	for _, a := range actions {
		if _, err := s.sources.usable(ctx, caller, a); err != nil {
			return fmt.Errorf("%s: %w", actionLabel(actionOrigin(a)), err)
		}
	}
	return nil
}

func sourceActions(sources []model.RunSource) []model.JobAction {
	var out []model.JobAction
	for _, r := range sources {
		if r.Owner != "" {
			out = append(out, model.JobAction{RepoID: r.RepoID, Host: r.Host, Owner: r.Owner, Repo: r.Repo, SHA: r.SHA})
		}
	}
	return out
}

func (s *WorkflowRunService) RunSources(ctx context.Context, runID int64) ([]model.RunSource, error) {
	return s.runs.RunSources(ctx, runID)
}
