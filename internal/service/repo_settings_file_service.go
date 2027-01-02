package service

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

var ErrSettingsPlanStale = errors.New("the repository's settings changed since the preview")

type SettingsFileScope string

const (
	SettingsFileAll      SettingsFileScope = ""
	SettingsFileBranches SettingsFileScope = "branches"
)

func (s SettingsFileScope) Valid() bool { return s == SettingsFileAll || s == SettingsFileBranches }

type RepoSettingsFileService struct {
	settings *store.RepoSettingsStore
	users    *store.UserStore
	teams    *store.TeamStore
	repos    *RepoService
	runs     *WorkflowRunService
	pulls    *PullService
	audit    *AuditService

	contributions *ContributionService
}

func NewRepoSettingsFileService(settings *store.RepoSettingsStore, users *store.UserStore, teams *store.TeamStore, repos *RepoService) *RepoSettingsFileService {
	return &RepoSettingsFileService{settings: settings, users: users, teams: teams, repos: repos}
}

func (s *RepoSettingsFileService) WithEffects(runs *WorkflowRunService, pulls *PullService, audit *AuditService) *RepoSettingsFileService {
	s.runs, s.pulls, s.audit = runs, pulls, audit
	return s
}

func (s *RepoSettingsFileService) WithContributions(c *ContributionService) *RepoSettingsFileService {
	s.contributions = c
	return s
}

func (s *RepoSettingsFileService) Export(ctx context.Context, repo *model.Repository, userID int64, scope SettingsFileScope) (name string, data []byte, err error) {
	if !s.repos.CanManage(ctx, repo, userID) {
		return "", nil, fmt.Errorf("export settings: %w", ErrForbidden)
	}
	stored, err := s.settings.Load(ctx, repo.ID)
	if err != nil {
		return "", nil, err
	}
	name, file := repo.Name+"-settings.json", exportSettings(stored)
	if scope == SettingsFileBranches {
		name = repo.Name + "-branch-rules.json"
		file = model.RepoSettingsFile{Version: file.Version, BranchRules: file.BranchRules}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(file); err != nil {
		return "", nil, fmt.Errorf("export settings: %w", err)
	}
	return name, buf.Bytes(), nil
}

func (s *RepoSettingsFileService) Preview(ctx context.Context, repo *model.Repository, userID int64, in SettingsImport) (*model.SettingsPlan, error) {
	p, err := s.planFor(ctx, repo, userID, in)
	if err != nil {
		return nil, err
	}
	return &p.plan, nil
}

func (s *RepoSettingsFileService) planFor(ctx context.Context, repo *model.Repository, userID int64, in SettingsImport) (*settingsPlanner, error) {
	if !s.repos.CanManage(ctx, repo, userID) {
		return nil, fmt.Errorf("import settings: %w", ErrForbidden)
	}
	stored, err := s.settings.Load(ctx, repo.ID)
	if err != nil {
		return nil, err
	}
	return s.plan(ctx, repo, stored, in)
}

func (s *RepoSettingsFileService) Import(ctx context.Context, repo *model.Repository, userID int64, username string, in SettingsImport, digest string) (*model.SettingsPlan, error) {
	p, err := s.planFor(ctx, repo, userID, in)
	if err != nil {
		return nil, err
	}
	if p.plan.Digest != digest {
		return &p.plan, ErrSettingsPlanStale
	}
	if p.plan.Changes+p.plan.Removals == 0 {
		return &p.plan, nil
	}
	p.changes.ApprovedBy = userID
	var held []int64
	for _, list := range [][]model.CIEnvironment{p.changes.ChangedEnvironments, p.changes.RemovedEnvironments} {
		for _, e := range list {
			ids, err := s.runs.runs.RunsAtGate(ctx, e.ID)
			if err != nil {
				return nil, err
			}
			held = append(held, ids...)
		}
	}
	err = s.settings.Apply(ctx, repo.ID, p.stored, p.changes)
	if errors.Is(err, store.ErrRepoSettingsChanged) {
		if p, err = s.planFor(ctx, repo, userID, in); err != nil {
			return nil, err
		}
		return &p.plan, ErrSettingsPlanStale
	}
	if err != nil {
		return nil, err
	}
	ctx = context.WithoutCancel(ctx)
	slices.Sort(held)
	s.runs.afterEnvironmentChange(ctx, slices.Compact(held))
	if p.changes.Features != nil {
		s.repos.featuresChanged(repo.ID, *p.changes.Features)
	}
	if p.changes.PullRequests != nil {
		if err := s.pulls.DisarmDisallowedAutoMerge(ctx, repo.ID, *p.changes.PullRequests, userID, username); err != nil {
			slog.Error("settings import: disarm auto-merge", "repo_id", repo.ID, "error", err)
		}
	}
	if len(p.changes.NewApproved) > 0 {
		s.contributions.tellApproved(ctx, repo, userID, username, p.changes.NewApproved)
	}
	if err := s.audit.RecordAs(ctx, userID, username, model.AuditActionRepoSettingsImport, model.AuditTargetRepo, repo.ID,
		repo.OwnerName+"/"+repo.Name, settingsImportMetadata(&p.plan)); err != nil {
		slog.Error("settings import not audited", "repo_id", repo.ID, "user_id", userID, "error", err)
	}
	return &p.plan, nil
}

func settingsImportMetadata(p *model.SettingsPlan) map[string]any {
	meta := map[string]any{}
	for _, sec := range p.Sections {
		var counts []string
		for _, c := range []model.SettingsChange{model.SettingsChangeNew, model.SettingsChangeChanged, model.SettingsChangeRemoved} {
			if n := sec.Count(c); n > 0 {
				counts = append(counts, fmt.Sprintf("%d %s", n, strings.ToLower(string(c))))
			}
		}
		if len(counts) > 0 {
			meta[sec.Key] = strings.Join(counts, ", ")
		}
		var removed []string
		for _, it := range sec.Items {
			if it.Change == model.SettingsChangeRemoved {
				removed = append(removed, it.Name)
			}
		}
		if len(removed) > 0 {
			meta["removed_"+sec.Key] = removed
		}
	}
	return meta
}

func exportSettings(stored *store.RepoSettings) model.RepoSettingsFile {
	pulls, pushRules := model.PullRequestSettings(stored.PullRequests), pushRuleSettings(stored.PushRules)
	contributions := contributionSettings(stored.Contributions)
	f := model.RepoSettingsFile{
		Version: model.RepoSettingsFileVersion, Features: &stored.Features, PullRequests: &pulls,
		Labels: []model.LabelSettings{}, BranchRules: []model.BranchRuleSettings{},
		TagRules: []model.TagRuleSettings{}, PushRules: &pushRules, Environments: []model.EnvironmentSettings{},
		Contributions: &contributions,
	}
	for i := range stored.Labels {
		f.Labels = append(f.Labels, labelSettings(&stored.Labels[i]))
	}
	slices.SortFunc(f.Labels, func(a, b model.LabelSettings) int { return cmp.Compare(a.Name, b.Name) })
	for _, r := range stored.BranchRules {
		f.BranchRules = append(f.BranchRules, branchRuleSettings(r))
	}
	for _, r := range stored.TagRules {
		f.TagRules = append(f.TagRules, tagRuleSettings(r))
	}
	for i := range stored.Environments {
		f.Environments = append(f.Environments, environmentSettings(&stored.Environments[i]))
	}
	return f
}

func labelSettings(l *model.Label) model.LabelSettings {
	return model.LabelSettings{Name: l.Name, Color: l.Color, Description: l.Description}
}

func branchRuleSettings(r *model.BranchProtection) model.BranchRuleSettings {
	out := model.BranchRuleSettings{
		Pattern: r.Pattern, RequireReviewCount: r.RequireReviewCount, RequireStatusChecks: sortedSet(r.RequireStatusChecks),
		BlockForcePush: r.BlockForcePush, RequirePullRequest: r.RequirePullRequest, IgnoreStaleApprovals: r.IgnoreStaleApprovals,
		RequireResolvedThreads: r.RequireResolvedThreads, RequireSignedCommits: r.RequireSignedCommits,
		RequireCodeOwnerReview: r.RequireCodeOwnerReview, AllowAdminBypass: r.AllowAdminBypass,
		MergeQueue: r.MergeQueue, MergeQueueBuilds: r.MergeQueueBuilds, MergeQueueTimeout: r.MergeQueueTimeoutMinutes,
		RestrictPushes: r.RestrictPushes, PushAllowlist: []string{}, RestrictMerges: r.RestrictMerges, MergeAllowlist: []string{},
	}
	if r.RestrictPushes {
		out.PushAllowlist = allowanceNames(r.PushAllowances)
	}
	if r.RestrictMerges {
		out.MergeAllowlist = allowanceNames(r.MergeAllowances)
	}
	return out
}

func environmentSettings(e *model.CIEnvironment) model.EnvironmentSettings {
	return model.EnvironmentSettings{
		Name: e.Name, WaitMinutes: e.WaitMinutes, RequireReview: e.RequireReview, Reviewers: allowanceNames(e.Reviewers),
		BlockSelfApproval: e.BlockSelfApproval, AllowAdminBypass: e.AllowAdminBypass, RestrictRefs: e.RestrictRefs,
		BranchPatterns: append([]string{}, e.BranchPatterns...), TagPatterns: append([]string{}, e.TagPatterns...),
	}
}

func allowanceNames(list []model.BranchAllowance) []string {
	names := make([]string, len(list))
	for i, a := range list {
		names[i] = a.Name
	}
	return sortedSet(names)
}

func sortedSet(list []string) []string {
	out := append([]string{}, list...)
	slices.SortFunc(out, func(a, b string) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a), strings.ToLower(b)), cmp.Compare(a, b))
	})
	return slices.Compact(out)
}
