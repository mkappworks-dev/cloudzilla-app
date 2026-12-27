package service

import (
	"context"
	"errors"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type Deployment struct {
	Job model.WorkflowJob
	Run model.WorkflowRun
}

type EnvironmentState struct {
	Name string
	// Nil when nothing was deployed. Latest is also nil when it is the live one.
	Live, Latest *Deployment
}

type EnvironmentHistory struct {
	Name    string
	Deleted bool
	// 0 when nothing is live, or the environment is gone.
	LiveJobID   int64
	Deployments []Deployment
	More        bool
}

func (s *WorkflowRunService) HasEnvironments(ctx context.Context, repoID int64) (bool, error) {
	envs, err := s.envs.List(ctx, repoID)
	return len(envs) > 0, err
}

func (s *WorkflowRunService) EnvironmentStates(ctx context.Context, v RefView) ([]EnvironmentState, error) {
	repoID := v.repoID()
	envs, err := s.envs.List(ctx, repoID)
	if err != nil || len(envs) == 0 {
		return nil, err
	}
	live, err := s.runs.LiveDeployments(ctx, repoID, v.pullSight())
	if err != nil {
		return nil, err
	}
	latest, err := s.runs.LatestDeployments(ctx, repoID, v.pullSight())
	if err != nil {
		return nil, err
	}
	liveByEnv, err := s.deploymentsByEnvironment(ctx, v, live)
	if err != nil {
		return nil, err
	}
	latestByEnv, err := s.deploymentsByEnvironment(ctx, v, latest)
	if err != nil {
		return nil, err
	}
	out := make([]EnvironmentState, len(envs))
	for i, e := range envs {
		key := strings.ToLower(e.Name)
		out[i] = EnvironmentState{Name: e.Name, Live: liveByEnv[key], Latest: latestByEnv[key]}
		if st := &out[i]; st.Live != nil && st.Latest.Job.ID == st.Live.Job.ID {
			st.Latest = nil
		}
	}
	return out, nil
}

// EnvironmentHistory also finds an environment that was deleted, as long as something was deployed to it.
func (s *WorkflowRunService) EnvironmentHistory(ctx context.Context, v RefView, name string, page, size int) (*EnvironmentHistory, error) {
	repoID := v.repoID()
	h := &EnvironmentHistory{}
	env, err := s.envs.Get(ctx, repoID, name)
	switch {
	case errors.Is(err, ErrEnvironmentNotFound):
		h.Deleted = true
	case err != nil:
		return nil, err
	default:
		h.Name = env.Name
	}
	jobs, more, err := s.runs.ListDeployments(ctx, repoID, v.pullSight(), name, size, (max(page, 1)-1)*size)
	if err != nil {
		return nil, err
	}
	if h.Deleted {
		if len(jobs) == 0 {
			return nil, ErrEnvironmentNotFound
		}
		h.Name = jobs[0].Environment
	}
	h.More = more
	if h.Deployments, err = s.deployments(ctx, v, jobs); err != nil {
		return nil, err
	}
	if h.Deleted {
		return h, nil
	}
	live, err := s.runs.LiveDeployments(ctx, repoID, v.pullSight())
	if err != nil {
		return nil, err
	}
	for _, j := range live {
		if strings.EqualFold(j.Environment, h.Name) {
			h.LiveJobID = j.ID
		}
	}
	return h, nil
}

func (s *WorkflowRunService) deploymentsByEnvironment(ctx context.Context, v RefView, jobs []model.WorkflowJob) (map[string]*Deployment, error) {
	ds, err := s.deployments(ctx, v, jobs)
	if err != nil {
		return nil, err
	}
	out := make(map[string]*Deployment, len(ds))
	for i := range ds {
		out[strings.ToLower(ds[i].Job.Environment)] = &ds[i]
	}
	return out, nil
}

func (s *WorkflowRunService) deployments(ctx context.Context, v RefView, jobs []model.WorkflowJob) ([]Deployment, error) {
	if len(jobs) == 0 {
		return nil, nil
	}
	ids := make([]int64, len(jobs))
	for i, j := range jobs {
		ids[i] = j.RunID
	}
	runs, err := s.runs.ListRunsByIDs(ctx, v.repoID(), v.pullSight(), ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]model.WorkflowRun, len(runs))
	for _, r := range runs {
		byID[r.ID] = r
	}
	out := make([]Deployment, 0, len(jobs))
	for _, j := range jobs {
		// Missing when it became private since jobs was read.
		if run, ok := byID[j.RunID]; ok {
			out = append(out, Deployment{Job: j, Run: run})
		}
	}
	return out, nil
}
