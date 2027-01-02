package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/workflow"
	"github.com/mkappworks-dev/cloudzilla-app/internal/jobgrant"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

const guardedFiles = "workflow and action files (" + WorkflowDir + ", " + ActionDir + ", action.yml)"

var (
	ErrWorkflowFilePush = errors.New("a workflow token can't add, change or remove " + guardedFiles)
	ErrTokenMerge       = errors.New("a workflow token can't merge a change to " + guardedFiles)
	ErrTokenAutoMerge   = errors.New("a workflow token can't turn on auto-merge")
	ErrTokenQueue       = errors.New("a workflow token can't add a pull request to a merge queue")
	ErrBotVerdict       = errors.New("a workflow token can comment on a pull request, but not approve it or request changes")
)

func (s *CIRunnerService) VerifyWorkflowToken(ctx context.Context, raw string) (*jobgrant.Grant, error) {
	if !strings.HasPrefix(raw, jobgrant.TokenPrefix) {
		return nil, nil
	}
	job, err := s.runs.runs.RunningJobByWorkflowTokenHash(ctx, hashSecret(raw))
	if err != nil || job == nil {
		return nil, err
	}
	run, err := s.runs.GetRunByID(ctx, job.RunID)
	if err != nil {
		return nil, err
	}
	repo, err := s.repos.GetByID(ctx, run.RepoID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	bot, err := s.runs.users.ActionsBot(ctx)
	if err != nil {
		return nil, err
	}
	perms := jobPermissions(job)
	g := &jobgrant.Grant{
		JobID: job.ID, RepoID: repo.ID, OwnerName: repo.OwnerName, RepoName: repo.Name, SHA: run.SHA, Lists: run.Lists,
		BotID: bot.ID, BotName: bot.Username, RepoReadable: true, Permissions: perms,
	}
	if run.NoSecrets {
		g.Permissions = jobgrant.Effective(perms, jobgrant.All(jobgrant.Read))
		if g.RepoReadable, err = s.pullAuthorCanRead(ctx, run, repo); err != nil {
			return nil, err
		}
	}
	return g, nil
}

func jobPermissions(job *model.WorkflowJob) jobgrant.Permissions {
	perms := make(jobgrant.Permissions, len(job.Permissions))
	for name, level := range job.Permissions {
		perms[name] = jobgrant.Level(level)
	}
	return perms
}

func effectivePermissions(run *model.WorkflowRun, j *workflow.Job) map[string]string {
	var ceilings []jobgrant.Permissions
	if run.NoSecrets {
		ceilings = append(ceilings, jobgrant.All(jobgrant.Read))
	}
	out := map[string]string{}
	for name, level := range jobgrant.Effective(j.Permissions, ceilings...) {
		out[name] = string(level)
	}
	return out
}

func (s *WorkflowRunService) runnerProtocol(ctx context.Context, run *model.WorkflowRun, j *workflow.Job) (int, error) {
	if len(j.Frames) > 0 || slices.ContainsFunc(j.Steps, func(st workflow.Step) bool { return strings.Contains(st.Run, "GITHUB_PATH") }) {
		return 3, nil
	}
	if j.EnvironmentURL != "" {
		return 2, nil
	}
	isNew := func(st workflow.Step) bool { return st.ID != "" || strings.Contains(st.WorkingDirectory, "${{") }
	if j.Permissions != nil || j.ReadsToken || j.ReadsServerURL || len(j.Services) > 0 || len(j.Caches) > 0 || len(j.Outputs) > 0 || j.ReadsNeedsOutputs ||
		slices.ContainsFunc(j.Steps, isNew) {
		return 1, nil
	}
	for _, from := range j.Secrets {
		if from == "" || from == workflow.TokenSecret {
			return 1, nil
		}
	}
	if j.Secrets != nil && j.ReadsTokenSecret {
		return 1, nil
	}
	if !j.ReadsTokenSecret {
		return 0, nil
	}
	if run.NoSecrets || s.secrets == nil {
		return 1, nil
	}
	stored, err := s.secrets.Has(ctx, run.RepoID, workflow.TokenSecret)
	if err != nil || stored {
		return 0, err
	}
	return 1, nil
}

func (s *CIRunnerService) pullAuthorCanRead(ctx context.Context, run *model.WorkflowRun, repo *model.Repository) (bool, error) {
	if run.PullRequestID == nil {
		return false, nil
	}
	pr, err := s.runs.pulls.GetByID(ctx, *run.PullRequestID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return s.runs.repoSvc.CanRead(ctx, repo, &pr.AuthorID), nil
}

func checkWorkflowFiles(ctx context.Context, gitRepo *gogit.Repository, userID int64, cmd *packp.Command) error {
	g := jobgrant.For(ctx, userID)
	if g == nil || cmd.Action() == packp.Delete {
		return nil
	}
	from := cmd.Old
	if cmd.Action() == packp.Create {
		from = plumbing.NewHash(g.SHA)
	}
	changed, err := workflowFilesDiffer(gitRepo, from, cmd.New)
	if err != nil {
		return err
	}
	if changed {
		return ErrWorkflowFilePush
	}
	return nil
}

func checkWorkflowFileMerge(ctx context.Context, gitRepo *gogit.Repository, old, new plumbing.Hash) error {
	if !jobgrant.Present(ctx) {
		return nil
	}
	changed, err := workflowFilesDiffer(gitRepo, old, new)
	if err != nil {
		return err
	}
	if changed {
		return ErrTokenMerge
	}
	return nil
}

func workflowFilesDiffer(gitRepo *gogit.Repository, old, new plumbing.Hash) (bool, error) {
	before, err := rootTreeAt(gitRepo, old)
	if err != nil {
		return false, fmt.Errorf("workflow files before the update: %w", err)
	}
	after, err := rootTreeAt(gitRepo, new)
	if err != nil {
		return false, fmt.Errorf("workflow files after the update: %w", err)
	}
	return guardedCIFilesDiffer(gitRepo, before, after)
}

func rootTreeAt(gitRepo *gogit.Repository, hash plumbing.Hash) (plumbing.Hash, error) {
	for {
		tag, err := gitRepo.TagObject(hash)
		if errors.Is(err, plumbing.ErrObjectNotFound) {
			break
		}
		if err != nil {
			return plumbing.ZeroHash, err
		}
		hash = tag.Target
	}
	commit, err := gitRepo.CommitObject(hash)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	return commit.TreeHash, nil
}

func CheckWorkflowFileEdit(ctx context.Context, userID int64, path string) error {
	if jobgrant.For(ctx, userID) != nil && guardedCIFile(path) {
		return ErrWorkflowFilePush
	}
	return nil
}
