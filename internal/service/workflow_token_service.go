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
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/workflow"
	"github.com/mkappworks-dev/cloudzilla-app/internal/jobgrant"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

var (
	ErrWorkflowFilePush = errors.New("a workflow token can't add, change or remove files under " + WorkflowDir)
	ErrTokenDispatchRef = errors.New("a workflow token can only dispatch a branch or a tag")
	ErrTokenMerge       = errors.New("a workflow token can't merge a change to files under " + WorkflowDir)
	ErrTokenAutoMerge   = errors.New("a workflow token can't turn on auto-merge")
	ErrBotVerdict       = errors.New("a workflow token can comment on a pull request, but not approve it or request changes")
)

// VerifyWorkflowToken returns nil for a token that names no running Job.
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
		JobID: job.ID, RepoID: repo.ID, OwnerName: repo.OwnerName, RepoName: repo.Name, SHA: run.SHA,
		BotID: bot.ID, BotName: bot.Username, RepoReadable: true, Permissions: perms,
	}
	// Checked on each request and not only when the Job starts: a fork's author can lose access while it runs.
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

// effectivePermissions is worked out when a Job is created, so a token's rights are on record before it exists.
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

// runnerProtocol is the lowest runnerapi.Protocol that runs the Job as written. A stored secret called GITHUB_TOKEN is
// one that every runner knows.
func (s *WorkflowRunService) runnerProtocol(ctx context.Context, run *model.WorkflowRun, j *workflow.Job) (int, error) {
	isNew := func(st workflow.Step) bool { return st.ID != "" || strings.Contains(st.WorkingDirectory, "${{") }
	if j.Permissions != nil || j.ReadsToken || j.ReadsServerURL || len(j.Services) > 0 || len(j.Caches) > 0 || len(j.Outputs) > 0 || j.ReadsNeedsOutputs ||
		slices.ContainsFunc(j.Steps, isNew) {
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

// checkWorkflowFiles keeps a Workflow token from planting workflow code that outlives its Job. A branch or tag that
// exists is compared with its old tip, a new one with the Job's own commit.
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

// checkWorkflowFileMerge asks for any grant and not for a user's: a request that carries one merges as the bot.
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
	before, err := workflowDirAt(gitRepo, old)
	if err != nil {
		return false, fmt.Errorf("workflow files before the update: %w", err)
	}
	after, err := workflowDirAt(gitRepo, new)
	if err != nil {
		return false, fmt.Errorf("workflow files after the update: %w", err)
	}
	return before != after, nil
}

// workflowDirAt is the hash of the workflow directory at a commit or annotated tag, zero if it has none.
func workflowDirAt(gitRepo *gogit.Repository, hash plumbing.Hash) (plumbing.Hash, error) {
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
	tree, err := commit.Tree()
	if err != nil {
		return plumbing.ZeroHash, err
	}
	entry, err := tree.FindEntry(WorkflowDir)
	if errors.Is(err, object.ErrDirectoryNotFound) || errors.Is(err, object.ErrEntryNotFound) {
		return plumbing.ZeroHash, nil
	}
	if err != nil {
		return plumbing.ZeroHash, err
	}
	return entry.Hash, nil
}

// CheckWorkflowFileEdit is checkWorkflowFiles for content sent to a route that writes it into a commit itself.
func CheckWorkflowFileEdit(ctx context.Context, userID int64, path string) error {
	if jobgrant.For(ctx, userID) != nil && strings.HasPrefix(path, WorkflowDir+"/") {
		return ErrWorkflowFilePush
	}
	return nil
}

// CheckDispatchRef keeps a Workflow token to refs that writers made. A commit or refs/pull/<n>/head can hold a fork's
// code, which a dispatched Run would hand the repository's secrets.
func (s *WorkflowRunService) CheckDispatchRef(ctx context.Context, repo *model.Repository, userID int64, ref string) error {
	if jobgrant.For(ctx, userID) == nil {
		return nil
	}
	// ResolveRef reads refs/pull/ names as a pull request's head even when a branch has the name, and a full
	// SHA as a commit if a branch of that name is deleted between this check and the dispatch.
	if !strings.HasPrefix(ref, "refs/") && !plumbing.IsHash(ref) {
		for _, name := range []plumbing.ReferenceName{plumbing.NewBranchReferenceName(ref), plumbing.NewTagReferenceName(ref)} {
			if s.code.RefHash(ctx, repo.OwnerName, repo.Name, name) != "" {
				return nil
			}
		}
	}
	return ErrTokenDispatchRef
}
