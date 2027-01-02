package service

import (
	"context"
	"errors"
	"io"
	"os"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/workflow"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

var ErrActionNotFound = errors.New("this job has no such action")

func actionOrigin(a model.JobAction) workflow.Origin {
	return workflow.Origin{Host: a.Host, Owner: a.Owner, Repo: a.Repo, SHA: a.SHA}
}

func actionLabel(o workflow.Origin) string { return o.Name() + "@" + o.SHA[:min(len(o.SHA), 7)] }

// jobFrames gives the calls of a Job as the runner reads them, where 0 is the Job and the checkout.
func jobFrames(j *workflow.Job, repoID func(workflow.Origin) int64) ([]runnerapi.FrameSpec, []model.JobAction) {
	var frames []runnerapi.FrameSpec
	var actions []model.JobAction
	index := map[workflow.Origin]int{}
	for _, f := range j.Frames {
		spec := runnerapi.FrameSpec{Parent: f.Parent + 1, ID: f.ID, Name: f.Name, Env: f.Env, With: f.With, Defaults: f.Defaults, Outputs: f.Outputs,
			TimeoutMinutes: f.TimeoutMinutes, Path: f.Path}
		if f.If != nil {
			spec.If = f.If.String()
		}
		if o := f.Origin; !o.Own() {
			if index[o] == 0 {
				a := model.JobAction{Host: o.Host, Owner: o.Owner, Repo: o.Repo, SHA: o.SHA}
				if o.Host == "" {
					a.RepoID = repoID(o)
				}
				actions = append(actions, a)
				index[o] = len(actions)
			}
			spec.Action = index[o]
		}
		frames = append(frames, spec)
	}
	return frames, actions
}

func (s *ActionSourceService) usable(ctx context.Context, c sourceCaller, a model.JobAction) (*model.Repository, error) {
	if a.Host != "" {
		return nil, s.mayUseOutside(actionOrigin(a))
	}
	repo, err := s.repos.GetByID(ctx, a.RepoID)
	if isNoRows(err) {
		return nil, errSourceNotFound(a.Owner, a.Repo)
	}
	if err != nil {
		return nil, err
	}
	ok, err := s.mayUse(ctx, c, repo)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errSourceNotFound(a.Owner, a.Repo)
	}
	return repo, nil
}

type spoolFile struct{ *os.File }

func (f spoolFile) Close() error { return errors.Join(f.File.Close(), os.Remove(f.Name())) }

// archive returns the files of a source as a gzipped tar. One of this Instance is written to disk first, so that a
// failure is an answer and not a cut-off body.
func (s *ActionSourceService) archive(ctx context.Context, c sourceCaller, a model.JobAction) (io.ReadCloser, error) {
	src, err := s.usable(ctx, c, a)
	if err != nil {
		return nil, err
	}
	if src == nil {
		o := actionOrigin(a)
		if body, err := s.openCopy(ctx, o); err != nil || body != nil {
			return body, err
		}
		ctx, cancel := context.WithTimeout(ctx, actionFetchTimeout)
		defer cancel()
		if err := s.fetch(ctx, o); err != nil {
			return nil, err
		}
		// Not under the timeout, which ends with this call.
		return s.openCopy(context.WithoutCancel(ctx), o)
	}
	repo, err := s.code.openRepo(ctx, src.OwnerName, src.Name)
	if err != nil {
		return nil, err
	}
	commit, err := repo.CommitObject(plumbing.NewHash(a.SHA))
	if errors.Is(err, plumbing.ErrObjectNotFound) {
		return nil, sourceErrorf("%s no longer has the commit %.7s", src.OwnerName+"/"+src.Name, a.SHA)
	}
	if err != nil {
		return nil, err
	}
	tmp, err := os.CreateTemp("", "cz-action-*.tar.gz")
	if err != nil {
		return nil, err
	}
	f := spoolFile{tmp}
	if err := writeActionArchive(ctx, f, repo, commit, s.cfg.MaxActionBytes); err != nil {
		_ = f.Close()
		return nil, err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

// ActionArchive serves the index-th action of the token's own Job, counted from 1.
func (s *CIRunnerService) ActionArchive(ctx context.Context, tok *JobToken, index int) (io.ReadCloser, error) {
	job, err := s.runs.GetJob(ctx, tok.JobID)
	if err != nil {
		return nil, err
	}
	if s.runs.sources == nil || index < 1 || index > len(job.Actions) {
		return nil, ErrActionNotFound
	}
	run, err := s.runs.GetRunByID(ctx, job.RunID)
	if err != nil {
		return nil, err
	}
	repo, err := s.repos.GetByID(ctx, run.RepoID)
	if err != nil {
		return nil, err
	}
	caller, err := s.runs.sourceCaller(ctx, run, repo)
	if err != nil {
		return nil, err
	}
	body, err := s.runs.sources.archive(ctx, caller, job.Actions[index-1])
	if err == nil && body == nil {
		err = ErrActionNotFound
	}
	return body, err
}

func (s *WorkflowRunService) sourceCaller(ctx context.Context, run *model.WorkflowRun, repo *model.Repository) (sourceCaller, error) {
	c := sourceCaller{repo: repo, commits: repo, sha: run.SHA}
	if !run.NoSecrets {
		return c, nil
	}
	// Nobody, until the author is known: a private source stays out of reach.
	c.forkAuthor = new(int64)
	if run.PullRequestID == nil {
		return c, nil
	}
	pr, err := s.pulls.GetByID(ctx, *run.PullRequestID)
	if isNoRows(err) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	c.forkAuthor = &pr.AuthorID
	if pr.CrossRepo && pr.HeadRepoID != nil && run.Event != model.RunEventQueue {
		head, err := s.repos.GetByID(ctx, *pr.HeadRepoID)
		if err != nil && !isNoRows(err) {
			return c, err
		}
		if err == nil {
			c.commits = head
		}
	}
	return c, nil
}
