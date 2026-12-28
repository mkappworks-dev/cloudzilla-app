package service

import (
	"context"
	"path"
	"slices"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/workflow"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type RunSourceInfo struct {
	model.RunSource
	// Nil when the viewer can't read it, and for an outside source.
	Repo *model.Repository
	// The outside files whose uses: names it, as their own users wrote them.
	From string
	// By the pull request that waits for approval.
	Changed bool
}

type RunSourceList struct {
	Sources         []RunSourceInfo
	WorkflowChanged bool
	// The list could not be read, which an approver has to know.
	Incomplete bool
}

// SourcesFor names every source as the file that uses it does, so a viewer who can't read one learns nothing new.
func (s *WorkflowRunService) SourcesFor(ctx context.Context, repo *model.Repository, run *model.WorkflowRun, viewer *int64) (*RunSourceList, error) {
	stored, err := s.runs.RunSources(ctx, run.ID)
	if err != nil {
		return nil, err
	}
	list := &RunSourceList{}
	for _, r := range stored {
		info := RunSourceInfo{RunSource: r}
		if r.RepoID != 0 {
			at, err := s.repos.GetByID(ctx, r.RepoID)
			if err != nil && !isNoRows(err) {
				return nil, err
			}
			if err == nil && s.repoSvc.CanRead(ctx, at, viewer) {
				info.Repo = at
			}
		}
		list.Sources = append(list.Sources, info)
	}
	users := usersOf(stored)
	for i, r := range stored {
		list.Sources[i].From = strings.Join(users[[2]string{r.Parent, r.Written}], ", ")
	}
	if run.AwaitsApproval() {
		if err := s.markChanged(ctx, repo, run, list); err != nil {
			return nil, err
		}
	}
	return list, nil
}

// usersOf looks into the files, because a stored parent is a whole commit, which can hold several of them.
func usersOf(stored []model.RunSource) map[[2]string][]string {
	users := map[[2]string][]string{}
	for _, r := range stored {
		if r.Owner == "" {
			continue
		}
		at := originKey(actionOrigin(model.JobAction{Host: r.Host, Owner: r.Owner, Repo: r.Repo, SHA: r.SHA}))
		for _, u := range workflow.WrittenUses(r.Content) {
			if k := [2]string{at, u}; !slices.Contains(users[k], r.Written) {
				users[k] = append(users[k], r.Written)
			}
		}
	}
	return users
}

func (s *WorkflowRunService) markChanged(ctx context.Context, repo *model.Repository, run *model.WorkflowRun, list *RunSourceList) error {
	if run.PullRequestID == nil {
		return nil
	}
	pr, err := s.pulls.GetByID(ctx, *run.PullRequestID)
	if err != nil {
		return err
	}
	caller, err := s.sourceCaller(ctx, run, repo)
	if err != nil {
		return err
	}
	paths := []string{run.WorkflowPath}
	for _, r := range list.Sources {
		p := r.File
		// The scripts beside an action's file are part of it.
		if base := path.Base(p); base == "action.yml" || base == "action.yaml" {
			p = path.Dir(p)
		}
		if r.Owner != "" {
			p = ""
		}
		paths = append(paths, p)
	}
	changed, err := s.code.changedSince(ctx, repo, pr.BaseBranch, caller.commits, run.SHA, paths)
	if err != nil {
		return err
	}
	list.WorkflowChanged = changed[0]
	for i := range list.Sources {
		list.Sources[i].Changed = changed[i+1]
	}
	return nil
}

// changedSince compares files and whole directories of a commit with a branch. An empty path is not compared.
func (s *CodeService) changedSince(ctx context.Context, base *model.Repository, branch string, source *model.Repository, sha string, paths []string) ([]bool, error) {
	was, err := s.openRepo(ctx, base.OwnerName, base.Name)
	if err != nil {
		return nil, err
	}
	tip, err := branchHeadCommit(was, branch)
	if err != nil {
		return nil, err
	}
	now, err := s.openRepo(ctx, source.OwnerName, source.Name)
	if err != nil {
		return nil, err
	}
	commit, err := now.CommitObject(plumbing.NewHash(sha))
	if err != nil {
		return nil, err
	}
	out := make([]bool, len(paths))
	for i, p := range paths {
		if p = strings.Trim(p, "/"); p == "" || p == "." {
			continue
		}
		have, err := treeEntryAt(now, commit.TreeHash, p)
		if err != nil {
			return nil, err
		}
		old, err := treeEntryAt(was, tip.TreeHash, p)
		out[i] = err != nil || old.Hash != have.Hash || old.Mode != have.Mode
	}
	return out, nil
}

// OnlySourcesFailed tells a Run whose file is fine, and which a re-run can save, from one with an invalid file.
func (s *WorkflowRunService) OnlySourcesFailed(run *model.WorkflowRun) bool {
	if run.Error == "" {
		return false
	}
	_, uses, parseErr := s.parseHead(run.WorkflowPath, []byte(run.WorkflowContent), "")
	return uses && parseErr == ""
}
