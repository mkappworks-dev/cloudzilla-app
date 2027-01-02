package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/logmask"
	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/workflow"
	"github.com/mkappworks-dev/cloudzilla-app/internal/jobgrant"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

const (
	registrationTokenPrefix = "czreg_"
	runnerTokenPrefix       = "czrun_"
	JobTokenPrefix          = "czj_"

	registrationTokenTTL = 7 * 24 * time.Hour
	lostJobSweepEvery    = 15 * time.Second
	// contactTouchEvery caps how often authenticating rewrites last_contact_at: a waiting claim authenticates every poll.
	contactTouchEvery = 5 * time.Second
)

var (
	ErrRunnerUnauthorized = errors.New("runner token is invalid or revoked")
	ErrRegistrationToken  = errors.New("registration token is invalid, used or expired")
	ErrJobNotHeld         = errors.New("job is not held by this runner")
	ErrInvalidRunnerLabel = errors.New("labels must be 1-64 characters of letters, digits, '.', '_' or '-', and at least one is required")
)

var runnerLabelRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

type JobToken struct {
	JobID  int64
	RunID  int64
	RepoID int64
	// CloneRepoID is the one repository the token may fetch: the Run's, or for a fork pull request's Run the fork
	// that holds the commit.
	CloneRepoID   int64
	EnvironmentID *int64
	// Keeps the caches of a Workflow of another owner apart.
	CacheNamespace string
	NoSecrets      bool
	// The Run's commit and Invite lists.
	SHA   string
	Lists []int64
}

type CIRunnerService struct {
	runners *store.CIRunnerStore
	runs    *WorkflowRunService
	repos   *store.RepoStore
	baseURL string
	secrets *CISecretService
}

func (s *CIRunnerService) WithSecrets(src *CISecretService) *CIRunnerService {
	s.secrets = src
	return s
}

func NewCIRunnerService(runners *store.CIRunnerStore, runs *WorkflowRunService, repos *store.RepoStore, baseURL string) *CIRunnerService {
	return &CIRunnerService{runners: runners, runs: runs, repos: repos, baseURL: strings.TrimRight(baseURL, "/")}
}

func newSecret(prefix string) (raw, hash string, err error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", "", fmt.Errorf("generate %s token: %w", prefix, err)
	}
	raw = prefix + hex.EncodeToString(b)
	return raw, hashSecret(raw), nil
}

func hashSecret(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// repo is nil for a runner of the whole Instance. The caller has already checked that userID may manage that scope.
func (s *CIRunnerService) CreateRegistrationToken(ctx context.Context, repo *model.Repository, userID int64) (string, error) {
	raw, hash, err := newSecret(registrationTokenPrefix)
	if err != nil {
		return "", err
	}
	t := &model.CIRegistrationToken{Scope: model.RunnerScopeInstance, CreatedBy: &userID, ExpiresAt: time.Now().Add(registrationTokenTTL)}
	if repo != nil {
		t.Scope, t.RepoID = model.RunnerScopeRepository, &repo.ID
	}
	if err := s.runners.InsertRegistrationToken(ctx, t, hash); err != nil {
		return "", err
	}
	return raw, nil
}

// The caller has already checked that userID owns the organization.
func (s *CIRunnerService) CreateOrgRegistrationToken(ctx context.Context, orgID, userID int64) (string, error) {
	raw, hash, err := newSecret(registrationTokenPrefix)
	if err != nil {
		return "", err
	}
	t := &model.CIRegistrationToken{Scope: model.RunnerScopeOrganization, OrgID: &orgID, CreatedBy: &userID,
		ExpiresAt: time.Now().Add(registrationTokenTTL)}
	if err := s.runners.InsertRegistrationToken(ctx, t, hash); err != nil {
		return "", err
	}
	return raw, nil
}

func (s *CIRunnerService) Register(ctx context.Context, regToken, name string, labels []string, version string) (*model.CIRunner, string, error) {
	labels = slices.Compact(slices.Sorted(slices.Values(labels)))
	if len(labels) == 0 {
		return nil, "", ErrInvalidRunnerLabel
	}
	for _, l := range labels {
		if !runnerLabelRe.MatchString(l) {
			return nil, "", ErrInvalidRunnerLabel
		}
	}
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 100 {
		return nil, "", errors.New("runner name must be 1-100 characters")
	}
	if !strings.HasPrefix(regToken, registrationTokenPrefix) {
		return nil, "", ErrRegistrationToken
	}
	tok, err := s.runners.ConsumeRegistrationToken(ctx, hashSecret(regToken))
	if err != nil {
		return nil, "", err
	}
	if tok == nil {
		return nil, "", ErrRegistrationToken
	}
	raw, hash, err := newSecret(runnerTokenPrefix)
	if err != nil {
		return nil, "", err
	}
	r := &model.CIRunner{Scope: tok.Scope, RepoID: tok.RepoID, OrgID: tok.OrgID, Name: name, Labels: labels, Version: version, CreatedBy: tok.CreatedBy}
	if err := s.runners.InsertRunner(ctx, r, hash); err != nil {
		return nil, "", err
	}
	return r, raw, nil
}

func (s *CIRunnerService) Authenticate(ctx context.Context, raw string) (*model.CIRunner, error) {
	if !strings.HasPrefix(raw, runnerTokenPrefix) {
		return nil, ErrRunnerUnauthorized
	}
	r, err := s.runners.RunnerByTokenHash(ctx, hashSecret(raw))
	if err != nil {
		return nil, err
	}
	if r == nil || r.RevokedAt != nil {
		return nil, ErrRunnerUnauthorized
	}
	now := time.Now()
	if r.LastContactAt == nil || now.Sub(*r.LastContactAt) >= contactTouchEvery {
		if err := s.runners.TouchRunner(ctx, r.ID, now); err != nil {
			return nil, err
		}
	}
	return r, nil
}

func (s *CIRunnerService) ListInstanceRunners(ctx context.Context) ([]model.CIRunner, error) {
	return s.runners.ListInstanceRunners(ctx)
}

func (s *CIRunnerService) ListRepoRunners(ctx context.Context, repoID int64) ([]model.CIRunner, error) {
	return s.runners.ListRepoRunners(ctx, repoID)
}

func (s *CIRunnerService) ListOrgRunners(ctx context.Context, orgID int64) ([]model.CIRunner, error) {
	return s.runners.ListOrgRunners(ctx, orgID)
}

func (s *CIRunnerService) GetRunner(ctx context.Context, id int64) (*model.CIRunner, error) {
	return s.runners.GetRunner(ctx, id)
}

// The caller has checked the right to manage its scope.
func (s *CIRunnerService) Revoke(ctx context.Context, runnerID int64) error {
	return s.runners.Revoke(ctx, runnerID)
}

// Claim returns nil when there is no Job to run.
func (s *CIRunnerService) Claim(ctx context.Context, runner *model.CIRunner, req runnerapi.ClaimRequest) (*runnerapi.JobSpec, error) {
	if req.Protocol = min(max(req.Protocol, 0), runnerapi.Protocol); req.Protocol != runner.Protocol {
		if err := s.runners.SetRunnerProtocol(ctx, runner.ID, req.Protocol); err != nil {
			return nil, err
		}
		runner.Protocol = req.Protocol
	}
	labels := runner.Labels
	if len(req.Labels) > 0 {
		labels = nil
		for _, l := range req.Labels {
			if slices.Contains(runner.Labels, l) {
				labels = append(labels, l)
			}
		}
		if len(labels) == 0 {
			return nil, nil
		}
	}
	raw, hash, err := newSecret(JobTokenPrefix)
	if err != nil {
		return nil, err
	}
	hashes := JobTokenHashes{Job: hash}
	var workflowToken string
	if req.Protocol >= 1 {
		if workflowToken, hashes.Workflow, err = newSecret(jobgrant.TokenPrefix); err != nil {
			return nil, err
		}
	}
	var spec *runnerapi.JobSpec
	claim := model.JobClaim{Labels: labels, Protocol: req.Protocol, RunnerID: &runner.ID, RepoID: runner.RepoID, OrgID: runner.OrgID}
	var refused *model.WorkflowJob
	prepare := func(ctx context.Context, job *model.WorkflowJob) (err error) {
		refused = job
		if spec, err = s.jobSpec(ctx, job, raw, workflowToken); err == nil && workflowToken != "" {
			spec.WorkflowToken, spec.Permissions = workflowToken, jobPermissions(job)
		}
		return err
	}
	for {
		job, err := s.runs.ClaimJobFor(ctx, claim, hashes, prepare)
		var why *SourceError
		if errors.As(err, &why) {
			// The claim was rolled back, so the Job is still queued.
			if err := s.runs.FinishJob(ctx, refused.ID, model.CIStatusFailure, err.Error()); err != nil && !errors.Is(err, ErrRunFinished) {
				return nil, err
			}
			continue
		}
		if err != nil || job == nil {
			return nil, err
		}
		return spec, nil
	}
}

func (s *CIRunnerService) jobSpec(ctx context.Context, job *model.WorkflowJob, token, workflowToken string) (*runnerapi.JobSpec, error) {
	run, err := s.runs.GetRunByID(ctx, job.RunID)
	if err != nil {
		return nil, err
	}
	repo, err := s.repos.GetByID(ctx, run.RepoID)
	if err != nil {
		return nil, err
	}
	if err := s.runs.checkSources(ctx, run, repo, slices.Concat(job.Workflows, job.Actions)); err != nil {
		return nil, err
	}
	steps, err := s.runs.ListSteps(ctx, job.ID)
	if err != nil {
		return nil, err
	}
	siblings, err := s.runs.ListJobs(ctx, run.ID)
	if err != nil {
		return nil, err
	}
	needs := map[string]string{}
	for _, n := range job.Needs {
		if res, _ := needResult(n, siblings); res != "" {
			needs[job.ShortKey(n)] = res
		}
	}
	outputs, err := needsOutputs(ctx, s.runs.runs, job.Needs, siblings)
	if err != nil {
		return nil, err
	}
	short := map[string]map[string]string{}
	for key, v := range outputs {
		short[job.ShortKey(key)] = v
	}
	inputs := run.Inputs
	if p := callerOf(job, siblings); p != nil {
		inputs = p.CallInputs
	}
	src := repo
	if head := s.forkHeadRepo(ctx, run); head != nil {
		src = head
	}
	spec := &runnerapi.JobSpec{
		JobID: job.ID, RunID: run.ID, RunNumber: run.Number, Name: job.Name,
		Repository: repo.OwnerName + "/" + repo.Name, CloneURL: s.baseURL + "/" + src.OwnerName + "/" + src.Name + ".git",
		SHA: run.SHA, Ref: run.Ref, RunsOn: job.RunsOn, Container: job.Container, TimeoutMinutes: job.TimeoutMins,
		Env: job.Env, GitHub: s.runs.githubContext(ctx, run, repo), Matrix: job.Matrix, Needs: needs, Inputs: inputs, Token: token,
		Services: job.Services, NeedsOutputs: short, Outputs: job.Outputs, Caches: job.Caches, EnvironmentURL: job.EnvironmentURLExpr,
	}
	if s.secrets != nil {
		if spec.Secrets, err = s.jobSecrets(ctx, run, job, workflowToken); err != nil {
			return nil, err
		}
	}
	spec.Frames = job.Frames
	for _, a := range job.Actions {
		spec.Actions = append(spec.Actions, actionLabel(actionOrigin(a)))
	}
	for _, st := range steps {
		spec.Steps = append(spec.Steps, runnerapi.StepSpec{ID: st.StepID, Position: st.Position, Name: st.Name, Run: st.Run, Shell: st.Shell,
			WorkingDirectory: st.WorkingDir, Env: st.Env, If: st.IfExpr, TimeoutMinutes: st.TimeoutMin, Frame: st.Frame})
	}
	for _, a := range job.Artifacts {
		spec.Artifacts = append(spec.Artifacts, runnerapi.ArtifactSpec{Name: a.Name, Path: a.Path})
	}
	return spec, nil
}

// jobSecrets hands a called Job only what its caller passed on, and the secrets of an environment it was let into.
// A Run without secrets gets the Workflow token alone, under the names its caller gave it.
func (s *CIRunnerService) jobSecrets(ctx context.Context, run *model.WorkflowRun, job *model.WorkflowJob, workflowToken string) (map[string]string, error) {
	if run.NoSecrets {
		out := map[string]string{}
		for name, from := range job.SecretNames {
			if from == "" || from == workflow.TokenSecret {
				out[name] = workflowToken
			}
		}
		return out, nil
	}
	if job.SecretNames == nil {
		return s.secrets.Values(ctx, run.RepoID, job.EnvironmentID)
	}
	stored, err := s.secrets.Values(ctx, run.RepoID, nil)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for name, from := range job.SecretNames {
		if v, ok := stored[from]; ok {
			out[name] = v
		} else if from == "" || from == workflow.TokenSecret {
			out[name] = workflowToken
		}
	}
	if job.EnvironmentID != nil {
		own, err := s.secrets.EnvironmentValues(ctx, *job.EnvironmentID)
		if err != nil {
			return nil, err
		}
		maps.Copy(out, own)
	}
	return out, nil
}

func (s *CIRunnerService) held(ctx context.Context, runner *model.CIRunner, jobID int64) (*model.WorkflowJob, error) {
	job, err := s.runs.GetJob(ctx, jobID)
	if err != nil {
		return nil, ErrJobNotHeld
	}
	if job.RunnerID == nil || *job.RunnerID != runner.ID {
		return nil, ErrJobNotHeld
	}
	return job, nil
}

// The bool is whether the runner should carry on. It shouldn't with a Job that was deleted, and only this answer stops it:
// an error it takes for a missed beat.
func (s *CIRunnerService) Heartbeat(ctx context.Context, runner *model.CIRunner, jobID int64) (bool, error) {
	if _, err := s.runs.GetJob(ctx, jobID); errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if _, err := s.held(ctx, runner, jobID); err != nil {
		return false, err
	}
	return s.runs.RenewLease(ctx, jobID, runner.ID)
}

func (s *CIRunnerService) SetStep(ctx context.Context, runner *model.CIRunner, jobID int64, position int, status model.CIStatus) error {
	job, err := s.held(ctx, runner, jobID)
	if err != nil {
		return err
	}
	if job.Status != model.CIStatusRunning {
		return ErrRunFinished
	}
	return s.runs.SetStepStatus(ctx, jobID, position, status)
}

func (s *CIRunnerService) Finish(ctx context.Context, runner *model.CIRunner, jobID int64, req runnerapi.FinishRequest) error {
	job, err := s.held(ctx, runner, jobID)
	if err != nil {
		return err
	}
	mask, err := s.finishMask(ctx, job)
	if err != nil {
		return err
	}
	result, message := model.CIStatus(req.Result), mask(req.Message)
	outputs, tooLarge := keptOutputs(job, req.Outputs, mask)
	switch {
	case result == model.CIStatusCancelled:
		outputs = nil
	case tooLarge && result == model.CIStatusSuccess:
		result, message = model.CIStatusFailure, "the job's outputs are larger than 1 MiB"
	}
	url := req.EnvironmentURL
	if job.EnvironmentURLExpr == "" || !workflow.ValidEnvironmentURL(url) || mask(url) != url {
		url = ""
	}
	return s.runs.finishJob(ctx, jobID, jobResult{result, message, outputs, url})
}

func (s *CIRunnerService) finishMask(ctx context.Context, job *model.WorkflowJob) (func(string) string, error) {
	run, err := s.runs.GetRunByID(ctx, job.RunID)
	if err != nil {
		return nil, err
	}
	var secrets []string
	if s.secrets != nil && !run.NoSecrets {
		if secrets, err = s.secrets.SecretValues(ctx, run.RepoID, job.EnvironmentID); err != nil {
			return nil, err
		}
	}
	m := logmask.New(secrets)
	return func(v string) string { return workflowTokenShape.ReplaceAllLiteralString(m.Mask(v), logmask.Redacted) }, nil
}

func keptOutputs(job *model.WorkflowJob, sent map[string]string, mask func(string) string) (kept map[string]string, tooLarge bool) {
	kept = map[string]string{}
	size := 0
	for name, v := range sent {
		if _, declared := job.Outputs[name]; !declared || v == "" || strings.ContainsRune(v, 0) || mask(v) != v {
			continue
		}
		if size += len(name) + len(v); size > runnerapi.MaxOutputBytes {
			return nil, true
		}
		kept[name] = v
	}
	return kept, false
}

// forkHeadRepo is the head repository of a fork pull request's Run, whose commit lives there rather than in the Run's
// repository, or nil for any other Run, a merge queue's included, or when the head is gone (the base then holds a copy of the commit).
func (s *CIRunnerService) forkHeadRepo(ctx context.Context, run *model.WorkflowRun) *model.Repository {
	if !run.NoSecrets || run.PullRequestID == nil || run.Event == model.RunEventQueue {
		return nil
	}
	pr, err := s.runs.pulls.GetByID(ctx, *run.PullRequestID)
	if err != nil || !pr.CrossRepo || pr.HeadRepoID == nil {
		return nil
	}
	head, err := s.repos.GetByID(ctx, *pr.HeadRepoID)
	if err != nil {
		return nil
	}
	return head
}

func (s *CIRunnerService) VerifyJobToken(ctx context.Context, raw string) (*JobToken, error) {
	if !strings.HasPrefix(raw, JobTokenPrefix) {
		return nil, ErrRunnerUnauthorized
	}
	job, err := s.runs.runs.RunningJobByTokenHash(ctx, hashSecret(raw))
	if err != nil {
		return nil, err
	}
	if job == nil {
		return nil, ErrRunnerUnauthorized
	}
	run, err := s.runs.GetRunByID(ctx, job.RunID)
	if err != nil {
		return nil, err
	}
	cloneID := run.RepoID
	if head := s.forkHeadRepo(ctx, run); head != nil {
		cloneID = head.ID
	}
	return &JobToken{JobID: job.ID, RunID: run.ID, RepoID: run.RepoID, CloneRepoID: cloneID, EnvironmentID: job.EnvironmentID, CacheNamespace: job.CacheNamespace, NoSecrets: run.NoSecrets, SHA: run.SHA, Lists: run.Lists}, nil
}

func (s *CIRunnerService) Run(ctx context.Context) {
	t := time.NewTicker(lostJobSweepEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if n, err := s.runs.SweepLostJobs(ctx, time.Now()); err != nil {
				slog.Error("runner lost sweep failed", "error", err)
			} else if n > 0 {
				slog.Warn("jobs failed because their runner went silent", "jobs", n)
			}
		}
	}
}

func (s *CIRunnerService) CurrentJobs(ctx context.Context, runners []model.CIRunner) (map[int64]model.CIRunnerJob, error) {
	ids := make([]int64, len(runners))
	for i, r := range runners {
		ids[i] = r.ID
	}
	return s.runners.CurrentJobs(ctx, ids)
}

// ParseRunnerLabels splits a comma-separated label list and checks each label, so the command shown for a
// registration token is safe to paste into a shell.
func ParseRunnerLabels(s string) ([]string, error) {
	var out []string
	for _, l := range strings.Split(s, ",") {
		if l = strings.TrimSpace(l); l == "" {
			continue
		}
		if !runnerLabelRe.MatchString(l) {
			return nil, ErrInvalidRunnerLabel
		}
		out = append(out, l)
	}
	if len(out) == 0 {
		return nil, ErrInvalidRunnerLabel
	}
	return out, nil
}
