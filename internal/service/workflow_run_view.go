package service

import (
	"context"
	"log/slog"
	"path"
	"slices"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/workflow"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type DispatchWorkflow struct {
	Path, Name string
	Inputs     []workflow.Input
}

// page is 1-based; the bool reports whether another follows.
func (s *WorkflowRunService) ListRunsPage(ctx context.Context, v RefView, f model.RunFilter, page, size int) ([]model.WorkflowRun, bool, error) {
	return s.runs.ListRunsFiltered(ctx, v.repoID(), v.pullSight(), f, size, (max(page, 1)-1)*size)
}

func (s *WorkflowRunService) RunFacets(ctx context.Context, v RefView) (model.RunFacets, error) {
	return s.runs.RunFacets(ctx, v.repoID(), v.pullSight())
}

func (s *WorkflowRunService) RepoCIEnabled(ctx context.Context, repoID int64) (bool, error) {
	return s.runs.RepoCIEnabled(ctx, repoID)
}

// A nil service (a partial test wiring) is off.
func (s *WorkflowRunService) Enabled() bool { return s != nil && s.cfg.Enabled }

func (s *WorkflowRunService) ActionsVisible(ctx context.Context, repoID int64) bool {
	if !s.cfg.Enabled {
		return false
	}
	ok, err := s.runs.ActionsVisible(ctx, repoID)
	if err != nil {
		slog.Warn("actions tab visibility failed; showing the tab", "repo_id", repoID, "error", err)
		return true
	}
	return ok
}

func (s *WorkflowRunService) DispatchableWorkflows(ctx context.Context, repo *model.Repository) []DispatchWorkflow {
	commit, _, err := s.code.ResolveRef(ctx, FullView(repo), repo.DefaultBranch)
	if err != nil {
		return nil
	}
	files, err := s.code.WorkflowFilesAt(ctx, FullView(repo), commit.Hash.String())
	if err != nil {
		slog.Warn("dispatch: reading workflow files failed", "repo_id", repo.ID, "error", err)
		return nil
	}
	var out []DispatchWorkflow
	for _, f := range files {
		wf, _, perr := s.parseHead(f.Path, f.Content, f.Err)
		if perr != "" || !wf.On.Dispatch {
			continue
		}
		name := wf.Name
		if name == "" {
			name = strings.TrimSuffix(path.Base(f.Path), path.Ext(f.Path))
		}
		inputs, err := s.withEnvironmentOptions(ctx, repo.ID, wf.On.DispatchInputs)
		if err != nil {
			slog.Warn("dispatch: listing environments failed", "repo_id", repo.ID, "error", err)
			return nil
		}
		out = append(out, DispatchWorkflow{Path: f.Path, Name: name, Inputs: inputs})
	}
	return out
}

func (s *WorkflowRunService) withEnvironmentOptions(ctx context.Context, repoID int64, declared []workflow.Input) ([]workflow.Input, error) {
	if s.envs == nil || !slices.ContainsFunc(declared, func(in workflow.Input) bool { return in.Type == workflow.InputEnvironment }) {
		return declared, nil
	}
	envs, err := s.envs.List(ctx, repoID)
	if err != nil {
		return nil, err
	}
	names := make([]string, len(envs))
	for i, e := range envs {
		names[i] = e.Name
	}
	return workflow.WithEnvironments(declared, names), nil
}

// A file that does not parse has no inputs and no error: dispatching it creates the Run that shows what is wrong.
func (s *WorkflowRunService) DispatchInputs(ctx context.Context, v RefView, workflowPath, ref string) ([]workflow.Input, error) {
	commit, _, err := s.resolveDispatchRef(ctx, v, ref)
	if err != nil {
		return nil, err
	}
	files, err := s.code.WorkflowFilesAt(ctx, v, commit.Hash.String())
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		if f.Path != workflowPath {
			continue
		}
		wf, _, perr := s.parseHead(f.Path, f.Content, f.Err)
		switch {
		case perr != "":
			return nil, nil
		case !wf.On.Dispatch:
			return nil, ErrWorkflowNoDispatch
		}
		return s.withEnvironmentOptions(ctx, v.repoID(), wf.On.DispatchInputs)
	}
	return nil, ErrWorkflowNotFound
}

func (s *WorkflowRunService) HasWorkflowFiles(ctx context.Context, repo *model.Repository) bool {
	commit, _, err := s.code.ResolveRef(ctx, FullView(repo), repo.DefaultBranch)
	if err != nil {
		return false
	}
	files, err := s.code.WorkflowFilesAt(ctx, FullView(repo), commit.Hash.String())
	return err == nil && len(files) > 0
}

func (s *WorkflowRunService) DispatchRefs(ctx context.Context, v RefView) (branches, tags []string) {
	refs, err := s.code.ListRefs(ctx, v, v.repo.DefaultBranch)
	if err != nil {
		return nil, nil
	}
	for _, b := range refs.Branches {
		branches = append(branches, b.Name)
	}
	for _, t := range refs.Tags {
		tags = append(tags, t.Name)
	}
	return branches, tags
}

type RunRefs struct {
	Users       map[int64]string
	PullNumbers map[int64]int
	PullBases   map[int64]string
}

// A failed lookup leaves that map empty, so a list still renders with generic wording.
func (s *WorkflowRunService) LoadRunRefs(ctx context.Context, runs []model.WorkflowRun) RunRefs {
	refs := RunRefs{Users: map[int64]string{}, PullNumbers: map[int64]int{}, PullBases: map[int64]string{}}
	var userIDs, pullIDs []int64
	seenU, seenP := map[int64]bool{}, map[int64]bool{}
	for _, r := range runs {
		for _, id := range []*int64{r.TriggerUserID, r.CancelledBy} {
			if id != nil && !seenU[*id] {
				seenU[*id] = true
				userIDs = append(userIDs, *id)
			}
		}
		if r.PullRequestID != nil && !seenP[*r.PullRequestID] {
			seenP[*r.PullRequestID] = true
			pullIDs = append(pullIDs, *r.PullRequestID)
		}
	}
	if m, err := s.users.UsernamesByIDs(ctx, userIDs); err == nil {
		refs.Users = m
	} else {
		slog.Warn("run refs: usernames failed", "error", err)
	}
	if len(pullIDs) > 0 {
		if prs, err := s.pulls.GetManyByIDs(ctx, pullIDs); err == nil {
			for _, p := range prs {
				refs.PullNumbers[p.ID], refs.PullBases[p.ID] = p.Number, p.BaseBranch
			}
		} else {
			slog.Warn("run refs: pull requests failed", "error", err)
		}
	}
	return refs
}
