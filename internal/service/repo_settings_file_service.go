package service

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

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
}

func NewRepoSettingsFileService(settings *store.RepoSettingsStore, users *store.UserStore, teams *store.TeamStore, repos *RepoService) *RepoSettingsFileService {
	return &RepoSettingsFileService{settings: settings, users: users, teams: teams, repos: repos}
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
	if !s.repos.CanManage(ctx, repo, userID) {
		return nil, fmt.Errorf("import settings: %w", ErrForbidden)
	}
	stored, err := s.settings.Load(ctx, repo.ID)
	if err != nil {
		return nil, err
	}
	p, err := s.plan(ctx, repo, stored, in)
	if err != nil {
		return nil, err
	}
	return &p.plan, nil
}

func exportSettings(stored *store.RepoSettings) model.RepoSettingsFile {
	pulls := model.PullRequestSettings(stored.PullRequests)
	f := model.RepoSettingsFile{
		Version: model.RepoSettingsFileVersion, Features: &stored.Features, PullRequests: &pulls,
		Labels: []model.LabelSettings{}, BranchRules: []model.BranchRuleSettings{}, Environments: []model.EnvironmentSettings{},
	}
	for i := range stored.Labels {
		f.Labels = append(f.Labels, labelSettings(&stored.Labels[i]))
	}
	slices.SortFunc(f.Labels, func(a, b model.LabelSettings) int { return cmp.Compare(a.Name, b.Name) })
	for _, r := range stored.BranchRules {
		f.BranchRules = append(f.BranchRules, branchRuleSettings(r))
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
