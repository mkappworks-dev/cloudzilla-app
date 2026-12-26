package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/workflow"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

const (
	MaxCIEnvironments         = 50
	MaxEnvironmentReviewers   = 6
	MaxEnvironmentWaitMinutes = 30 * 24 * 60
	maxEnvironmentPatterns    = 50
	maxEnvironmentPatternLen  = 255

	environmentNameRule = "An environment name is letters, digits, dots, dashes and underscores, starting with a letter or digit, up to 100 characters."
)

var (
	ErrEnvironmentNotFound  = errors.New("environment not found")
	ErrEnvironmentForbidden = errors.New("forbidden: managing this repository is required")
	// ErrEnvironmentInput wraps every refusal that belongs in the form.
	ErrEnvironmentInput = errors.New("")
)

func environmentInput(format string, args ...any) error {
	return fmt.Errorf("%w"+format, append([]any{ErrEnvironmentInput}, args...)...)
}

type CIEnvironmentService struct {
	envs    *store.CIEnvironmentStore
	users   *store.UserStore
	teams   *store.TeamStore
	secrets *CISecretService
	repoSvc *RepoService
	audit   *AuditService
	runs    *WorkflowRunService
}

func NewCIEnvironmentService(
	envs *store.CIEnvironmentStore, users *store.UserStore, teams *store.TeamStore, secrets *CISecretService, repoSvc *RepoService, audit *AuditService,
) *CIEnvironmentService {
	return &CIEnvironmentService{envs: envs, users: users, teams: teams, secrets: secrets, repoSvc: repoSvc, audit: audit}
}

func (s *CIEnvironmentService) WithRuns(runs *WorkflowRunService) *CIEnvironmentService {
	s.runs = runs
	return s
}

func (s *CIEnvironmentService) List(ctx context.Context, repoID int64) ([]model.CIEnvironment, error) {
	return s.envs.List(ctx, repoID)
}

func (s *CIEnvironmentService) Get(ctx context.Context, repoID int64, name string) (*model.CIEnvironment, error) {
	e, err := s.envs.Get(ctx, repoID, name)
	if isNoRows(err) {
		return nil, ErrEnvironmentNotFound
	}
	return e, err
}

// Create allows the default branch only, so that a secret added before anyone thinks of rules is not every writer's.
func (s *CIEnvironmentService) Create(ctx context.Context, repo *model.Repository, userID int64, name string) (*model.CIEnvironment, error) {
	if !s.repoSvc.CanManage(ctx, repo, userID) {
		return nil, ErrEnvironmentForbidden
	}
	if !workflow.ValidEnvironmentName(name) {
		return nil, environmentInput(environmentNameRule)
	}
	all, err := s.envs.List(ctx, repo.ID)
	if err != nil {
		return nil, err
	}
	if len(all) >= MaxCIEnvironments {
		return nil, environmentInput("A repository can have %d environments.", MaxCIEnvironments)
	}
	e := &model.CIEnvironment{RepoID: repo.ID, Name: name,
		CIEnvironmentRules: newEnvironmentRules(repo)}
	ok, err := s.envs.Create(ctx, e)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, environmentInput("An environment with this name already exists. Names ignore case.")
	}
	s.record(ctx, repo, userID, model.AuditActionCIEnvironmentCreate, map[string]any{"environment": e.Name})
	return e, nil
}

// Update takes the reviewers as names: a username, or org/team.
func (s *CIEnvironmentService) Update(ctx context.Context, repo *model.Repository, userID int64, name string, r model.CIEnvironmentRules, reviewers []string) error {
	e, err := s.managed(ctx, repo, userID, name)
	if err != nil {
		return err
	}
	if err := checkEnvironmentRules(r); err != nil {
		return err
	}
	if r.Reviewers, err = s.resolveReviewers(ctx, repo, reviewers); err != nil {
		return err
	}
	if r.RequireReview && len(r.Reviewers) == 0 {
		return environmentInput("Name at least one reviewer, or turn off required reviewers.")
	}
	if err := s.envs.UpdateRules(ctx, e.ID, r); err != nil {
		return err
	}
	names := make([]string, len(r.Reviewers))
	for i, a := range r.Reviewers {
		names[i] = a.Name
	}
	s.record(ctx, repo, userID, model.AuditActionCIEnvironmentUpdate, map[string]any{
		"environment": e.Name, "require_review": r.RequireReview, "reviewers": names, "block_self_approval": r.BlockSelfApproval,
		"allow_admin_bypass": r.AllowAdminBypass, "wait_minutes": r.WaitMinutes, "restrict_refs": r.RestrictRefs,
		"branches": r.BranchPatterns, "tags": r.TagPatterns,
	})
	held, err := s.runs.runs.RunsAtGate(ctx, e.ID)
	if err != nil {
		slog.Error("runs at an environment's gate", "environment_id", e.ID, "error", err)
	}
	s.runs.afterEnvironmentChange(ctx, held)
	return nil
}

func checkWaitMinutes(n int) error {
	if n < 0 || n > MaxEnvironmentWaitMinutes {
		return environmentInput("The wait timer is 0 to %d minutes (30 days).", MaxEnvironmentWaitMinutes)
	}
	return nil
}

func checkRefPatterns(list []string) error {
	for _, p := range list {
		if len(p) > maxEnvironmentPatternLen || !workflow.ValidRefPattern(p) {
			return environmentInput("%q is not a valid branch or tag pattern.", p)
		}
	}
	return nil
}

func checkEnvironmentRules(r model.CIEnvironmentRules) error {
	if err := checkWaitMinutes(r.WaitMinutes); err != nil {
		return err
	}
	if len(r.BranchPatterns)+len(r.TagPatterns) > maxEnvironmentPatterns {
		return environmentInput("An environment can have %d branch and tag patterns.", maxEnvironmentPatterns)
	}
	if err := checkRefPatterns(r.BranchPatterns); err != nil {
		return err
	}
	if err := checkRefPatterns(r.TagPatterns); err != nil {
		return err
	}
	if r.RestrictRefs && len(r.BranchPatterns)+len(r.TagPatterns) == 0 {
		return environmentInput("Name at least one branch or tag, or allow every branch and tag.")
	}
	return nil
}

func (s *CIEnvironmentService) resolveReviewers(ctx context.Context, repo *model.Repository, names []string) ([]model.BranchAllowance, error) {
	list, err := resolveAllowances(ctx, s.users, s.teams, repo, names)
	if errors.Is(err, ErrUnknownAllowee) {
		return nil, environmentInput("Reviewers: %s.", err.Error())
	}
	if err != nil {
		return nil, err
	}
	if len(list) > MaxEnvironmentReviewers {
		return nil, environmentInput("An environment can have %d reviewers. A team counts as one.", MaxEnvironmentReviewers)
	}
	for _, a := range list {
		if a.UserID != nil && !s.repoSvc.CanRead(ctx, repo, a.UserID) {
			return nil, environmentInput("%s can't read this repository, so they can't review its deployments.", a.Name)
		}
	}
	return list, nil
}

func newEnvironmentRules(repo *model.Repository) model.CIEnvironmentRules {
	return model.CIEnvironmentRules{RestrictRefs: true, BranchPatterns: []string{repo.DefaultBranch}}
}

func (s *CIEnvironmentService) Delete(ctx context.Context, repo *model.Repository, userID int64, name string) error {
	e, err := s.managed(ctx, repo, userID, name)
	if err != nil {
		return err
	}
	held, err := s.runs.runs.RunsAtGate(ctx, e.ID)
	if err != nil {
		return err
	}
	if err := s.envs.Delete(ctx, e.ID); err != nil {
		return err
	}
	s.runs.afterEnvironmentChange(ctx, held)
	s.record(ctx, repo, userID, model.AuditActionCIEnvironmentDelete, map[string]any{"environment": e.Name})
	return nil
}

func (s *CIEnvironmentService) SaveSecret(ctx context.Context, repo *model.Repository, userID int64, env, name, value string) error {
	e, err := s.managed(ctx, repo, userID, env)
	if err != nil {
		return err
	}
	if err := s.secrets.save(ctx, store.EnvironmentSecrets(e.ID), userID, name, value); err != nil {
		return err
	}
	s.record(ctx, repo, userID, model.AuditActionCIEnvironmentSecretSet, map[string]any{"environment": e.Name, "secret": name})
	return nil
}

func (s *CIEnvironmentService) DeleteSecret(ctx context.Context, repo *model.Repository, userID int64, env, name string) error {
	e, err := s.managed(ctx, repo, userID, env)
	if err != nil {
		return err
	}
	if err := s.secrets.remove(ctx, store.EnvironmentSecrets(e.ID), name); err != nil {
		return err
	}
	s.record(ctx, repo, userID, model.AuditActionCIEnvironmentSecretDelete, map[string]any{"environment": e.Name, "secret": name})
	return nil
}

func (s *CIEnvironmentService) managed(ctx context.Context, repo *model.Repository, userID int64, name string) (*model.CIEnvironment, error) {
	if !s.repoSvc.CanManage(ctx, repo, userID) {
		return nil, ErrEnvironmentForbidden
	}
	return s.Get(ctx, repo.ID, name)
}

func (s *CIEnvironmentService) record(ctx context.Context, repo *model.Repository, userID int64, action string, meta map[string]any) {
	name := strconv.FormatInt(userID, 10)
	if names, err := s.users.UsernamesByIDs(ctx, []int64{userID}); err == nil && names[userID] != "" {
		name = names[userID]
	}
	if err := s.audit.RecordAs(ctx, userID, name, action, model.AuditTargetRepo, repo.ID, repo.OwnerName+"/"+repo.Name, meta); err != nil {
		slog.Error("environment change not audited", "repo_id", repo.ID, "user_id", userID, "action", action, "error", err)
	}
}
