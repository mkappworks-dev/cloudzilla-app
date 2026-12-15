package service

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// ErrCompareHeadUnavailable is a head repository that doesn't exist or the viewer can't read; the two are the same
// answer so a private fork's existence doesn't leak.
var ErrCompareHeadUnavailable = errors.New("that head repository isn't available")

// ErrCompareHeadNotInNetwork is a readable repository that isn't the base, a fork of it, or a fork of a fork.
var ErrCompareHeadNotInNetwork = errors.New("the head repository is not in the base's fork network")

// SplitCompareHead splits the head of a compare ("owner/name:branch", or a bare branch) into its repository and
// branch. A colon can't appear in a Git ref name, so the first one is the separator. The repository is empty for a bare
// branch, and the branch is empty for "owner/name:", which means that repository's default branch.
func SplitCompareHead(head string) (repo, branch string) {
	repo, branch, found := strings.Cut(head, ":")
	if !found {
		return "", head
	}
	return repo, branch
}

// CompareHeadRepos lists every repository of the base's fork network the viewer can read, the base first.
func (s *PullService) CompareHeadRepos(ctx context.Context, base *model.Repository, viewerID *int64) ([]model.Repository, error) {
	root, err := s.repos.ForkRootID(ctx, base.ID)
	if err != nil {
		return nil, err
	}
	tree, err := s.repos.ForkTree(ctx, root, maxHeadRepoChoices)
	if err != nil {
		return nil, err
	}
	out := []model.Repository{*base}
	for i := range tree {
		if tree[i].ID != base.ID && s.repoSvc.CanRead(ctx, &tree[i], viewerID) {
			out = append(out, tree[i])
		}
	}
	return out, nil
}

// ResolveCompareHead finds the head repository "owner/name" of a compare against base, which the viewer may read.
// Nothing about a repository the viewer can't read is revealed: it is ErrCompareHeadUnavailable like a missing one.
func (s *PullService) ResolveCompareHead(ctx context.Context, base *model.Repository, viewerID *int64, headOwner, headName string) (*model.Repository, error) {
	head, err := s.repos.GetByOwnerAndName(ctx, headOwner, headName)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrCompareHeadUnavailable
		}
		return nil, err
	}
	if !s.repoSvc.CanRead(ctx, head, viewerID) {
		return nil, ErrCompareHeadUnavailable
	}
	if head.ID == base.ID {
		return head, nil
	}
	baseRoot, err := s.repos.ForkRootID(ctx, base.ID)
	if err != nil {
		return nil, err
	}
	headRoot, err := s.repos.ForkRootID(ctx, head.ID)
	if err != nil {
		return nil, err
	}
	if baseRoot != headRoot {
		return nil, ErrCompareHeadNotInNetwork
	}
	return head, nil
}
