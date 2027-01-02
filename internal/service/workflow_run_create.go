package service

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"path"
	"slices"
	"strings"
	"sync"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/workflow"
	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/jobgrant"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

var ErrCIDisabled = errors.New("CI is off for this repository")

type DispatchInputsError struct{ Inputs []workflow.InputError }

func (e *DispatchInputsError) Error() string {
	msgs := make([]string, len(e.Inputs))
	for i, in := range e.Inputs {
		msgs[i] = in.Message
	}
	return strings.Join(msgs, "; ")
}

type runTrigger struct {
	event  string
	ref    string
	sha    string
	action string
	pull   *model.PullRequest
	// Zero when no user acted, as with a deploy-key push.
	userID int64
	// A pull request whose commit no writer of the base is known to have pushed, as one from another repository: its Run waits
	// for approval and gets no secrets.
	fork bool
	// A commit that the base's writers didn't push themselves: its Run gets no secrets but waits for nobody.
	untrusted bool
	// The repository whose git holds sha; the head repository for a fork pull request.
	source   *model.Repository
	onlyPath string
	inputs   map[string]string
	starters []int64
	// The branch's previous tip on a push; zero for a new branch.
	oldSHA plumbing.Hash
	// The branch was private when it moved.
	private bool
	// Set to collect the path-filtered Runs, whose checks the caller then passes, instead of passing them at once.
	skipped *[]skippedRun
}

type skippedRun struct {
	run *model.WorkflowRun
	// Nil until the sources it names are resolved.
	wf *workflow.Workflow
}

func (s *WorkflowRunService) OnPush(ctx context.Context, repo *model.Repository, userID int64, commands []*packp.Command) {
	private := map[plumbing.ReferenceName]bool{}
	for _, cmd := range commands {
		if cmd.Name.IsBranch() {
			private[cmd.Name] = s.code.refAccess.isPrivate(ctx, repo.ID, cmd.Name.Short())
		}
	}
	s.onPush(ctx, repo, userID, commands, private, 0)
}

// private names the branches that were private when they moved.
func (s *WorkflowRunService) onPush(ctx context.Context, repo *model.Repository, userID int64, commands []*packp.Command, private map[plumbing.ReferenceName]bool, opened int64) {
	if s.pushDone != nil {
		defer s.pushDone()
	}
	if movesBranch(commands, repo.DefaultBranch) {
		s.SyncSchedules(ctx, repo.ID)
	}
	for _, cmd := range commands {
		name := cmd.Name.String()
		isBranch := strings.HasPrefix(name, "refs/heads/")
		if cmd.Action() == packp.Delete || (!isBranch && !strings.HasPrefix(name, "refs/tags/")) {
			continue
		}
		tip := cmd.New
		if !isBranch {
			var err error
			if tip, err = s.code.tagged(ctx, FullView(repo), tip); err != nil {
				s.logCreate(repo, err)
				continue
			}
		}
		sha := tip.String()
		var skipped []skippedRun
		_, err := s.createRuns(ctx, repo, runTrigger{
			event: model.RunEventPush, ref: name, sha: sha, userID: userID, source: repo, oldSHA: cmd.Old, skipped: &skipped, private: private[cmd.Name],
		})
		s.logCreate(repo, err)
		if isBranch {
			s.onBranchMoved(ctx, repo, userID, strings.TrimPrefix(name, "refs/heads/"), sha, opened)
		}
		// Last, so a check that a pull request's Run is about to set is never briefly green.
		for _, sk := range skipped {
			s.logCreate(repo, s.passSkippedChecks(ctx, repo, sk.run, sk.wf))
		}
	}
}

// DECISION(maintainer-push-runs): a push that only edits by maintainers let in starts no Run in the fork, because its Runs
// get the fork's secrets and the pusher has no role there. Neither does a pull request inside the fork from that commit,
// which anybody who reads the fork can open. The Runs of the base wait for approval and get none. Remove only if such a Run
// gets no secrets.
func (s *WorkflowRunService) onMaintainerPush(ctx context.Context, fork *model.Repository, userID int64, commands []*packp.Command) {
	if s.pushDone != nil {
		defer s.pushDone()
	}
	for _, cmd := range commands {
		if cmd.Name.IsBranch() && cmd.Action() != packp.Delete {
			s.onForkBranchMoved(ctx, fork, userID, cmd.Name.Short(), cmd.New.String())
		}
	}
}

func (s *WorkflowRunService) onBranchMoved(ctx context.Context, repo *model.Repository, userID int64, branch, sha string, opened int64) {
	pulls, err := s.pulls.ListOpenByHeadBranch(ctx, repo.ID, branch)
	if err != nil {
		slog.Error("workflow runs: list open pull requests failed", "repo_id", repo.ID, "error", err)
		return
	}
	for i := range pulls {
		if pulls[i].ID == opened {
			continue
		}
		pulls[i].HeadSHA = sha
		s.OnPullRequest(ctx, repo, nil, &pulls[i], "synchronize", userID)
	}
	s.onForkBranchMoved(ctx, repo, userID, branch, sha)
}

// fork is the repository that was pushed to; the Runs belong to the ones its pull requests target.
func (s *WorkflowRunService) onForkBranchMoved(ctx context.Context, fork *model.Repository, userID int64, branch, sha string) {
	forkPulls, err := s.pulls.ListOpenFromHead(ctx, fork.ID, branch)
	if err != nil {
		slog.Error("workflow runs: list fork pull requests failed", "repo_id", fork.ID, "error", err)
		return
	}
	for _, p := range forkPulls {
		if !s.repoSvc.follows(ctx, p, userID) {
			continue
		}
		pr, err := s.pulls.GetByID(ctx, p.ID)
		if err != nil {
			slog.Warn("workflow runs: load fork pull request failed", "pull_id", p.ID, "error", err)
			continue
		}
		base, err := s.repos.GetByID(ctx, pr.RepoID)
		if err != nil {
			slog.Warn("workflow runs: load base repository failed", "pull_id", p.ID, "error", err)
			continue
		}
		pr.HeadSHA = sha
		s.OnPullRequest(ctx, base, fork, pr, "synchronize", userID)
	}
}

// head is nil when it is base; a different one is a fork, whose Runs wait for approval.
func (s *WorkflowRunService) OnPullRequest(ctx context.Context, base, head *model.Repository, pr *model.PullRequest, action string, userID int64) {
	source := base
	if head != nil && head.ID != base.ID {
		source = head
	}
	sha, theirs := pr.HeadSHA, source != base
	if sha == "" || !theirs {
		tip, err := s.code.BranchTip(ctx, FullView(source), pr.HeadBranch)
		if err != nil || sha == "" && tip.IsZero() {
			slog.Warn("workflow runs: resolve pull request head failed", "pull_id", pr.ID, "error", err)
			return
		}
		sha = cmp.Or(sha, tip.String())
		// The push that moved the branch on starts its own Runs.
		if !theirs && action == "synchronize" && !tip.IsZero() && tip.String() != sha {
			return
		}
		// DECISION(own-head): a Run of a pull request gets secrets only when its commit is the tip of its branch in the base
		// now, because only people who can write move a branch there. That also leaves out a branch that was deleted or pushed
		// again in between. Remove only if something else shows that one of them pushed the commit.
		theirs = theirs || tip.String() != sha
	}
	if source == base {
		if theirs, err := s.pulls.IsMaintainerCommit(ctx, base.ID, sha); err != nil || theirs {
			s.logCreate(base, err)
			return
		}
	}
	var starters []int64
	if action == "reopened" {
		starters = pr.Authors()
	}
	_, err := s.createRuns(ctx, base, runTrigger{
		event: model.RunEventPull, action: action, ref: fmt.Sprintf("refs/pull/%d/head", pr.Number), sha: sha, pull: pr,
		userID: userID, fork: theirs, source: source, starters: starters,
	})
	s.logCreate(base, err)
}

// OnQueueCommit starts the Runs that test the commit a merge queue built for pr, in place of those of an older commit.
// untrusted is a commit with changes that nobody who can write to repo pushed: its Runs get no secrets.
func (s *WorkflowRunService) OnQueueCommit(ctx context.Context, repo *model.Repository, pr *model.PullRequest, sha string, userID int64, untrusted bool) error {
	if err := s.CancelQueueRuns(ctx, repo, pr.Number); err != nil {
		return err
	}
	_, err := s.createRuns(ctx, repo, runTrigger{
		event: model.RunEventQueue, action: "checks_requested", ref: QueueRef(pr.Number).String(), sha: sha, pull: pr,
		userID: userID, source: repo, untrusted: untrusted,
	})
	return err
}

func (s *WorkflowRunService) CancelQueueRuns(ctx context.Context, repo *model.Repository, number int) error {
	return s.runs.InTx(ctx, func(ctx context.Context, tx *store.WorkflowRunTx) error {
		open, err := tx.OpenQueueRuns(ctx, repo.ID, QueueRef(number).String())
		if err != nil || len(open) == 0 {
			return err
		}
		return s.cancelAll(ctx, tx, repo, open, "The merge queue no longer needs it")
	})
}

func (s *WorkflowRunService) logCreate(repo *model.Repository, err error) {
	if err != nil {
		slog.Error("workflow runs: create failed", "repo_id", repo.ID, "owner", repo.OwnerName, "repo", repo.Name, "error", err)
	}
}

func (s *WorkflowRunService) Dispatch(ctx context.Context, repo *model.Repository, userID int64, workflowPath, ref string, inputs map[string]string) (*model.WorkflowRun, error) {
	if !s.repoSvc.CanWrite(ctx, repo, userID) {
		return nil, ErrWorkflowForbidden
	}
	v, err := s.code.refAccess.View(ctx, repo, &userID)
	if err != nil {
		return nil, err
	}
	commit, full, err := s.resolveDispatchRef(ctx, v, ref)
	if err != nil {
		return nil, err
	}
	starters, err := s.startersOf(ctx, userID)
	if err != nil {
		return nil, err
	}
	runs, err := s.createRuns(ctx, repo, runTrigger{
		event: model.RunEventDispatch, ref: full.String(), sha: commit.Hash.String(), userID: userID, source: repo, onlyPath: workflowPath, inputs: inputs,
		starters: starters, private: full.IsBranch() && s.code.refAccess.isPrivate(ctx, repo.ID, full.Short()),
	})
	switch {
	case err != nil:
		return nil, err
	case len(runs) > 0:
		return runs[0], nil
	}
	if on, _ := s.runs.RepoCIEnabled(ctx, repo.ID); !on || !s.cfg.Enabled {
		return nil, ErrCIDisabled
	}
	return nil, ErrWorkflowNotFound
}

func (s *WorkflowRunService) resolveDispatchRef(ctx context.Context, v RefView, ref string) (*object.Commit, plumbing.ReferenceName, error) {
	if strings.HasPrefix(ref, "refs/") || plumbing.IsHash(ref) {
		return nil, "", ErrDispatchRef
	}
	return s.code.ResolveBranchOrTag(ctx, v, ref)
}

func (s *WorkflowRunService) createRuns(ctx context.Context, repo *model.Repository, t runTrigger) ([]*model.WorkflowRun, error) {
	repo, ok, err := s.eligible(ctx, repo)
	if err != nil || !ok {
		return nil, err
	}
	if t.event == model.RunEventPush || t.event == model.RunEventPull {
		bot, err := s.users.ActionsBot(ctx)
		if err != nil {
			return nil, err
		}
		if t.userID == bot.ID {
			return nil, nil
		}
	}
	files, err := s.code.WorkflowFilesAt(ctx, FullView(t.source), t.sha)
	if err != nil {
		return nil, fmt.Errorf("read workflows at %s: %w", t.sha, err)
	}
	changed := sync.OnceValue(func() pathDiff { return s.changedPaths(ctx, repo, t) })
	var runs []*model.WorkflowRun
	for _, f := range files {
		if t.onlyPath != "" && f.Path != t.onlyPath {
			continue
		}
		run, err := s.createRun(ctx, repo, t, f, changed)
		if err != nil {
			return runs, fmt.Errorf("create run for %s: %w", f.Path, err)
		}
		if run != nil {
			runs = append(runs, run)
		}
	}
	return runs, nil
}

// Reloads the repo, so a deleted, archived or CI-off repo creates nothing whatever the caller held.
func (s *WorkflowRunService) eligible(ctx context.Context, repo *model.Repository) (*model.Repository, bool, error) {
	if !s.cfg.Enabled {
		return nil, false, nil
	}
	fresh, err := s.repos.GetByID(ctx, repo.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if fresh.IsArchived {
		return nil, false, nil
	}
	on, err := s.runs.RepoCIEnabled(ctx, repo.ID)
	return fresh, on, err
}

// Gates the paths that start Jobs for an existing Run, which would otherwise hand out secrets in a repository that may
// no longer run CI.
func (s *WorkflowRunService) requireEligible(ctx context.Context, repo *model.Repository) error {
	_, ok, err := s.eligible(ctx, repo)
	if err != nil {
		return err
	}
	if !ok {
		return ErrCIDisabled
	}
	return nil
}

func (s *WorkflowRunService) limits() workflow.Limits {
	return workflow.Limits{MaxJobs: s.cfg.MaxJobsPerRun, MaxSteps: s.cfg.MaxStepsPerRun, MaxJobMinutes: s.cfg.MaxJobMinutes}
}

func (s *WorkflowRunService) createRun(ctx context.Context, repo *model.Repository, t runTrigger, f WorkflowFile, changed func() pathDiff) (*model.WorkflowRun, error) {
	wf, uses, parseErr := s.parseHead(f.Path, f.Content, f.Err)
	run := &model.WorkflowRun{
		RepoID: repo.ID, WorkflowPath: f.Path, WorkflowName: workflowStem(f.Path), WorkflowContent: string(f.Content),
		Event: t.event, Ref: t.ref, SHA: t.sha, Attempt: 1, Status: model.CIStatusQueued, NoSecrets: t.fork || t.untrusted, Error: parseErr,
		Starters: t.starters,
	}
	if t.pull != nil {
		run.PullRequestID = &t.pull.ID
	}
	if t.userID != 0 {
		run.TriggerUserID = &t.userID
	}
	res := &resolution{wf: wf, parseErr: parseErr}
	ev := workflow.Event{Name: t.event, Ref: t.ref, Action: t.action}
	switch {
	// The file broke between the last sync and this tick; the push that broke it already shows a failed Run.
	case parseErr != "" && t.event == model.RunEventSchedule:
		return nil, nil
	case parseErr != "":
		run.Status = model.CIStatusFailure
	case !wf.On.Matches(ev):
		return nil, nil
	case wf.On.HasPathFilter(ev) && !wf.On.Matches(changed().in(ev)):
		if uses {
			wf = nil
		}
		if t.skipped != nil {
			*t.skipped = append(*t.skipped, skippedRun{run, wf})
			return nil, nil
		}
		return nil, s.passSkippedChecks(ctx, repo, run, wf)
	default:
		run.WorkflowName = wf.Name
		if t.event == model.RunEventDispatch {
			declared, err := s.withEnvironmentOptions(ctx, repo.ID, wf.On.DispatchInputs)
			if err != nil {
				return nil, err
			}
			var errs []workflow.InputError
			if run.Inputs, errs = workflow.ResolveInputs(declared, t.inputs); len(errs) > 0 {
				return nil, &DispatchInputsError{errs}
			}
		}
		if t.fork {
			run.Status = model.CIStatusWaiting
		}
		if wf.Concurrency != nil {
			run.CancelInProg = wf.Concurrency.CancelInProgress
			run.ConcurrencyGrp = s.concurrencyGroup(ctx, run, repo, wf)
		}
		if uses {
			var err error
			if res, err = s.resolveUses(ctx, run, repo, nil); err != nil {
				return nil, err
			}
			if res.parseErr != "" {
				run.Status, run.Error = model.CIStatusFailure, res.parseErr
			} else if len(res.missing) > 0 {
				if res.fetch, err = s.mayFetch(ctx, run, repo); err != nil {
					return nil, err
				}
			}
		}
	}
	// Otherwise a branch that becomes private now would not take this Run with it.
	err := s.code.refAccess.whileNoneTurnsPrivate(repo.ID, func() error {
		return s.runs.InTx(ctx, func(ctx context.Context, tx *store.WorkflowRunTx) error {
			return s.persistRun(ctx, tx, repo, run, res, t.private)
		})
	})
	return run, err
}

// GitHub posts nothing here, which leaves a required check pending forever.
func (s *WorkflowRunService) passSkippedChecks(ctx context.Context, repo *model.Repository, run *model.WorkflowRun, wf *workflow.Workflow) error {
	if wf == nil {
		res, err := s.resolveUses(ctx, run, repo, nil)
		if err != nil {
			return err
		}
		if len(res.missing) > 0 && res.parseErr == "" {
			ctx := context.WithoutCancel(ctx)
			concurrency.Go("workflow_run.pass_skipped_checks", func() {
				res, err := s.resolveAndFetch(ctx, run, repo, nil)
				if err == nil && res.complete() {
					err = s.passSkippedChecks(ctx, repo, run, res.wf)
				}
				s.logCreate(repo, err)
			})
			return nil
		}
		// The names of its checks are not known, so they stay pending.
		if !res.complete() {
			return nil
		}
		wf = res.wf
	}
	creator, err := s.statusCreator(run, repo)
	if err != nil {
		return err
	}
	return s.runs.InTx(ctx, func(ctx context.Context, tx *store.WorkflowRunTx) error {
		for _, j := range wf.Jobs {
			if j.Call != nil {
				continue
			}
			if err := tx.InsertStatusIfAbsent(ctx, &model.CommitStatus{
				RepoID: repo.ID, SHA: run.SHA, Context: statusContext(j), State: model.CommitStatusSuccess,
				Description: "Skipped: no matching paths", CreatorID: creator,
			}); err != nil {
				return err
			}
		}
		result := checksPassed
		if run.NoSecrets {
			result = checksUnread
		}
		s.checksChanged(tx, run, result)
		return nil
	})
}

func (s *WorkflowRunService) concurrencyGroup(ctx context.Context, run *model.WorkflowRun, repo *model.Repository, wf *workflow.Workflow) string {
	group, err := workflow.Interpolate(wf.Concurrency.Group, workflow.Context{GitHub: s.githubContext(ctx, run, repo), Env: wf.Env, Inputs: run.Inputs})
	if err != nil {
		return wf.Concurrency.Group
	}
	return group
}

func workflowStem(p string) string {
	return strings.TrimSuffix(path.Base(p), path.Ext(p))
}

func (s *WorkflowRunService) persistRun(ctx context.Context, tx *store.WorkflowRunTx, repo *model.Repository, run *model.WorkflowRun, res *resolution, private bool) error {
	n, err := tx.NextNumber(ctx, repo.ID)
	if err != nil {
		return err
	}
	run.Number = n
	// Under NextNumber's lock, so two schedules of one Workflow that are due together start one Run.
	if run.Event == model.RunEventSchedule {
		recent, err := tx.ScheduledRunSince(ctx, repo.ID, run.WorkflowPath, s.now().Add(-scheduleFloor))
		if err != nil {
			return err
		}
		if recent {
			return errScheduledTooSoon
		}
	}
	if err := tx.InsertRun(ctx, run, private); err != nil {
		return err
	}
	if err := tx.ReplaceRunSources(ctx, run.ID, res.sources); err != nil {
		return err
	}
	if res.parseErr != "" {
		s.notifyCompleted(tx, run)
		return s.upsertParseFailure(ctx, tx, repo, run)
	}
	// Before the Jobs, whose statuses would otherwise be overwritten by the older Run's "Cancelled" on the same commit.
	if err := s.supersede(ctx, tx, repo, run); err != nil {
		return err
	}
	if len(res.missing) > 0 {
		if res.fetch {
			if err := s.startFetch(ctx, tx, run); err != nil {
				return err
			}
		}
		return s.trimQueue(ctx, tx, repo, run)
	}
	if err := s.insertJobs(ctx, tx, repo, run, res, nil); err != nil {
		return err
	}
	if err := s.advance(ctx, tx, run, repo); err != nil {
		return err
	}
	return s.trimQueue(ctx, tx, repo, run)
}

func (s *WorkflowRunService) upsertParseFailure(ctx context.Context, tx *store.WorkflowRunTx, repo *model.Repository, run *model.WorkflowRun) error {
	creator, err := s.statusCreator(run, repo)
	if err != nil {
		return err
	}
	desc, _, _ := strings.Cut(run.Error, "\n")
	runID := run.ID
	return tx.UpsertStatus(ctx, &model.CommitStatus{
		RepoID: repo.ID, SHA: run.SHA, Context: parseFailureContext(run), State: model.CommitStatusFailure, Description: desc,
		TargetURL: s.runURL(repo, run), CreatorID: creator, RunID: &runID,
	})
}

// Not the name the file gives itself, which a file that can't be read doesn't have.
func parseFailureContext(run *model.WorkflowRun) string {
	return "ci/" + workflowStem(run.WorkflowPath)
}

func (s *WorkflowRunService) clearParseFailure(ctx context.Context, tx *store.WorkflowRunTx, repo *model.Repository, run *model.WorkflowRun) error {
	creator, err := s.statusCreator(run, repo)
	if err != nil {
		return err
	}
	runID := run.ID
	return tx.UpsertStatus(ctx, &model.CommitStatus{
		RepoID: repo.ID, SHA: run.SHA, Context: parseFailureContext(run), State: model.CommitStatusSuccess,
		Description: "Its actions were found", TargetURL: s.runURL(repo, run), CreatorID: creator, RunID: &runID,
	})
}

// A nil only means every Job.
func (s *WorkflowRunService) insertJobs(ctx context.Context, tx *store.WorkflowRunTx, repo *model.Repository, run *model.WorkflowRun, res *resolution, only map[string]bool) error {
	for _, j := range res.wf.Jobs {
		if only != nil && !only[j.Name] {
			continue
		}
		row := jobRow(run, res.wf, j)
		row.Frames, row.Actions = jobFrames(j, res.repoID)
		for _, o := range j.Workflows {
			row.Workflows = append(row.Workflows, model.JobAction{RepoID: res.repoID(o), Host: o.Host, Owner: o.Owner, Repo: o.Repo, SHA: o.SHA})
		}
		var err error
		if row.RunnerProtocol, err = s.runnerProtocol(ctx, run, j); err != nil {
			return err
		}
		if err := tx.InsertJob(ctx, row); err != nil {
			return err
		}
		for i, st := range j.Steps {
			if err := tx.InsertStep(ctx, stepRow(row.ID, i, st)); err != nil {
				return err
			}
		}
		if err := s.upsertJobStatus(ctx, tx, run, repo, row); err != nil {
			return err
		}
	}
	return nil
}

func jobRow(run *model.WorkflowRun, wf *workflow.Workflow, j *workflow.Job) *model.WorkflowJob {
	env := map[string]string{}
	if j.Parent == "" {
		maps.Copy(env, wf.Env)
	}
	maps.Copy(env, j.Env)
	row := &model.WorkflowJob{
		RunID: run.ID, Attempt: run.Attempt, JobKey: j.ID, Name: j.Name, StatusContext: statusContext(j), Matrix: j.Matrix,
		Needs: j.Needs, RunsOn: j.RunsOn, Container: j.Container, Env: env, TimeoutMins: j.TimeoutMinutes,
		Status: model.CIStatusWaiting, FailFast: j.FailFast, Permissions: effectivePermissions(run, j),
		Services: j.Services, Outputs: j.Outputs, Caches: j.Caches,
		EnvironmentExpr: j.Environment, EnvironmentURLExpr: j.EnvironmentURL,
		Call: j.Call, Parent: j.Parent, SecretNames: j.Secrets, CacheNamespace: j.CacheNamespace,
	}
	if j.If != nil {
		row.IfExpr = j.If.String()
	}
	for _, a := range j.Artifacts {
		row.Artifacts = append(row.Artifacts, model.WorkflowArtifactSpec{Name: a.Name, Path: a.Path})
	}
	return row
}

func statusContext(j *workflow.Job) string { return "ci/" + j.Check }

func stepRow(jobID int64, pos int, st workflow.Step) *model.WorkflowStep {
	name := st.Name
	if name == "" {
		first, _, _ := strings.Cut(strings.TrimSpace(st.Run), "\n")
		name = "Run " + first
	}
	row := &model.WorkflowStep{
		JobID: jobID, StepID: st.ID, Position: pos, Name: name, Run: st.Run, Shell: st.Shell, WorkingDir: st.WorkingDirectory, Env: st.Env,
		TimeoutMin: st.TimeoutMinutes, Status: model.CIStatusQueued, Frame: st.Frame + 1,
	}
	if st.If != nil {
		row.IfExpr = st.If.String()
	}
	return row
}

func (s *WorkflowRunService) supersede(ctx context.Context, tx *store.WorkflowRunTx, repo *model.Repository, run *model.WorkflowRun) error {
	if run.Status == model.CIStatusWaiting {
		return nil
	}
	var older []model.WorkflowRun
	if run.ConcurrencyGrp != "" && run.CancelInProg {
		g, err := tx.OpenRunsInGroup(ctx, repo.ID, run.ConcurrencyGrp, run.ID)
		if err != nil {
			return err
		}
		older = append(older, g...)
	}
	if run.Event != model.RunEventDispatch {
		q, err := tx.QueuedRunsFor(ctx, run)
		if err != nil {
			return err
		}
		older = append(older, q...)
	}
	return s.cancelAll(ctx, tx, repo, older, supersededBy(run))
}

func (s *WorkflowRunService) trimQueue(ctx context.Context, tx *store.WorkflowRunTx, repo *model.Repository, run *model.WorkflowRun) error {
	if run.Status == model.CIStatusWaiting {
		return nil
	}
	queued, err := tx.QueuedRuns(ctx, repo.ID)
	if err != nil {
		return err
	}
	if over := len(queued) - s.cfg.MaxQueuedRunsPerRepo; over > 0 {
		return s.cancelAll(ctx, tx, repo, queued[:over], "Run queue is full")
	}
	return nil
}

func (s *WorkflowRunService) cancelAll(ctx context.Context, tx *store.WorkflowRunTx, repo *model.Repository, runs []model.WorkflowRun, msg string) error {
	// Newest first, as supersedeAtGate locks them, so the two never wait for each other.
	runs = slices.SortedFunc(slices.Values(runs), func(a, b model.WorkflowRun) int { return cmp.Compare(b.ID, a.ID) })
	done := map[int64]bool{}
	for _, r := range runs {
		if done[r.ID] {
			continue
		}
		done[r.ID] = true
		locked, err := tx.LockRun(ctx, r.ID)
		if err != nil {
			return err
		}
		if locked.Status.Finished() {
			continue
		}
		if err := s.cancelRun(ctx, tx, locked, repo, nil, msg); err != nil {
			return err
		}
	}
	return nil
}

func (s *WorkflowRunService) Rerun(ctx context.Context, repo *model.Repository, number int, userID int64, failedOnly bool) error {
	if !s.repoSvc.CanWrite(ctx, repo, userID) {
		return ErrWorkflowForbidden
	}
	if err := s.requireEligible(ctx, repo); err != nil {
		return err
	}
	starters, err := s.startersOf(ctx, userID)
	if err != nil {
		return err
	}
	return s.mutateRun(ctx, repo, number, userID, func(ctx context.Context, tx *store.WorkflowRunTx, run *model.WorkflowRun) error {
		if run.NoSecrets && jobgrant.For(ctx, userID) != nil {
			return ErrWorkflowForbidden
		}
		if !run.Status.Finished() {
			return ErrRunNotFinished
		}
		if err := s.checkHeadName(ctx, run); err != nil {
			return err
		}
		_, uses, parseErr := s.parseHead(run.WorkflowPath, []byte(run.WorkflowContent), "")
		if parseErr != "" {
			return ErrRunNotRerunnable
		}
		current, err := tx.CurrentJobs(ctx, run.ID)
		if err != nil {
			return err
		}
		if len(current) == 0 && uses {
			return s.resolveAgain(ctx, tx, run, starters)
		}
		stored, err := tx.RunSources(ctx, run.ID)
		if err != nil {
			return err
		}
		if err := s.checkSources(ctx, run, repo, sourceActions(stored)); err != nil {
			return err
		}
		res, err := s.resolveUses(ctx, run, repo, stored)
		if err != nil {
			return err
		}
		if !res.complete() {
			return ErrRunNotRerunnable
		}
		redo := rerunSet(current, failedOnly)
		if len(redo) == 0 {
			return ErrNothingToRerun
		}
		if run.Attempt, err = tx.BumpAttempt(ctx, run.ID); err != nil {
			return err
		}
		run.Starters = addStarters(run.Starters, starters)
		if err := tx.SetStarters(ctx, run.ID, run.Starters); err != nil {
			return err
		}
		if err := s.insertJobs(ctx, tx, repo, run, res, redo); err != nil {
			return err
		}
		run.Status = model.CIStatusQueued
		if err := tx.UpdateRunState(ctx, run.ID, run.Status); err != nil {
			return err
		}
		return s.advance(ctx, tx, run, repo)
	})
}

// DECISION(own-head-rerun): a Run with secrets, which a re-run keeps, isn't repeated for a pull request whose head isn't a
// branch name. Older versions could create one. ClaimQueuedJob holds back the Jobs of such a Run too. Remove both only once
// no such Run can be left.
func (s *WorkflowRunService) checkHeadName(ctx context.Context, run *model.WorkflowRun) error {
	if run.NoSecrets || run.PullRequestID == nil {
		return nil
	}
	pr, err := s.pulls.GetByID(ctx, *run.PullRequestID)
	if err != nil {
		return err
	}
	if !isBranchName(pr.HeadBranch) {
		return ErrRunHeadNoBranch
	}
	return nil
}

// resolveAgain is the re-run of a Run whose sources were not found. A fork's needs its approval again: the approver may
// never have seen it, and the names can stand for other commits now.
func (s *WorkflowRunService) resolveAgain(ctx context.Context, tx *store.WorkflowRunTx, run *model.WorkflowRun, starters []int64) (err error) {
	if run.Attempt, err = tx.BumpAttempt(ctx, run.ID); err != nil {
		return err
	}
	if err := tx.SetStarters(ctx, run.ID, addStarters(run.Starters, starters)); err != nil {
		return err
	}
	if err := tx.ReplaceRunSources(ctx, run.ID, nil); err != nil {
		return err
	}
	if err := tx.SetRunError(ctx, run.ID, ""); err != nil {
		return err
	}
	run.Status = model.CIStatusQueued
	if run.NoSecrets {
		run.Status = model.CIStatusWaiting
	}
	if err := tx.UpdateRunState(ctx, run.ID, run.Status); err != nil {
		return err
	}
	return s.startFetch(ctx, tx, run)
}

// They never ran, so a failed-only re-run runs them.
func skippedByFailFast(j model.WorkflowJob) bool {
	return j.Status == model.CIStatusSkipped && strings.HasPrefix(j.Message, failFastPrefix)
}

// The called Jobs may all have passed, or never have been made.
func failedByItself(call model.WorkflowJob) bool {
	return call.Call != nil && call.Status == model.CIStatusFailure && call.Message != ""
}

// failedOnly adds, transitively, every Job that needs a failed one, since those were skipped or never ran on the broken
// result. A calling Job is redone with any of its Jobs, and with all of them when what it needs is redone.
func rerunSet(current []model.WorkflowJob, failedOnly bool) map[string]bool {
	redo, keys, whole := map[string]bool{}, map[string]bool{}, map[string]bool{}
	grew := false
	add := func(j model.WorkflowJob) {
		if !redo[j.Name] {
			redo[j.Name], keys[j.JobKey], grew = true, true, true
		}
	}
	for _, j := range current {
		if !failedOnly || j.Call == nil && (j.Status == model.CIStatusFailure || j.Status == model.CIStatusCancelled || skippedByFailFast(j)) {
			add(j)
		}
		if failedByItself(j) {
			whole[j.Name] = true
			add(j)
		}
	}
	for grew && failedOnly {
		grew = false
		for _, j := range current {
			needed := whole[j.Parent] || slices.ContainsFunc(j.Needs, func(n string) bool { return keys[n] })
			if needed {
				if j.Call != nil && !whole[j.Name] {
					whole[j.Name], grew = true, true
				}
				add(j)
			}
			if redo[j.Name] && j.Parent != "" {
				if i := slices.IndexFunc(current, func(c model.WorkflowJob) bool { return c.Name == j.Parent }); i >= 0 {
					add(current[i])
				}
			}
		}
	}
	return redo
}
