package service

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"slices"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

const unnamedBranch = "(private branch)"

type privateRefKey struct{}

// WithPrivateRef marks a request that asks for a new branch to be private. The rules judge it before it is.
func WithPrivateRef(ctx context.Context) context.Context {
	return context.WithValue(ctx, privateRefKey{}, true)
}

// nameable reports whether the audit log, which people who can't see a private branch read, may name a branch. A new
// one may still turn out private, for the commits it holds.
func (s *RefAccessService) nameable(ctx context.Context, repo *model.Repository, branch string) bool {
	if ctx.Value(privateRefKey{}) != nil {
		return false
	}
	if s == nil {
		return true
	}
	private, err := s.lists.HadPrivateBranch(ctx, repo.ID)
	if err != nil || !private {
		return err == nil
	}
	if s.isPrivate(ctx, repo.ID, branch) {
		return false
	}
	git, err := s.code.openRepo(ctx, repo.OwnerName, repo.Name)
	if err != nil {
		return false
	}
	tip, err := rawBranchTip(git, plumbing.NewBranchReferenceName(branch))
	return err == nil && !tip.IsZero()
}

// unnamed takes a branch that may not be named out of the entry for a bypassed rule. The refusal quotes its commits and
// paths, so only the kind of rule stays.
func (s *RefAccessService) unnamed(ctx context.Context, repo *model.Repository, meta map[string]any, refusal error) {
	branch, _ := meta["branch"].(string)
	if ref, _ := meta["ref"].(string); branch == "" && strings.HasPrefix(ref, "refs/heads/") {
		branch = strings.TrimPrefix(ref, "refs/heads/")
	}
	if branch == "" || s.nameable(ctx, repo, branch) {
		return
	}
	for key, value := range meta {
		// A rule for this branch alone has its name as its pattern.
		if value == branch || value == "refs/heads/"+branch {
			meta[key] = unnamedBranch
		}
	}
	meta["refused"] = unnamedBranch
	if rule := bypassableRefusal(refusal); rule != nil {
		meta["refused"] = rule.Error()
	}
}

// UnnamedPath takes the names of private branches, deleted ones included, out of a URL path under a repository.
func (s *RefAccessService) UnnamedPath(ctx context.Context, repository, path string) string {
	owner, name, _ := strings.Cut(repository, "/")
	repo, err := s.repos.repos.GetByOwnerName(ctx, owner, name)
	if errors.Is(err, sql.ErrNoRows) {
		return path
	}
	var ever map[string]bool
	if err == nil {
		ever, err = s.lists.BranchesEver(ctx, repo.ID)
	}
	if err != nil {
		slog.Error("private branches unavailable; auditing no path", "repository", repository, "error", err)
		return ""
	}
	branches := make([]string, 0, len(ever))
	for b := range ever {
		branches = append(branches, b)
	}
	slices.SortFunc(branches, func(a, b string) int { return cmp.Compare(len(b), len(a)) })
	for _, b := range branches {
		path = strings.TrimSuffix(strings.ReplaceAll(path+"/", "/"+b+"/", "/"+unnamedBranch+"/"), "/")
	}
	return path
}
