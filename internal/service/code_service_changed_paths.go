package service

import (
	"context"
	"errors"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

const maxChangedPaths = 3000

// A zero old is a new branch, compared from its merge base with the default branch. With no merge base there is nothing
// to compare with, which reads as truncated.
func (s *CodeService) PushChangedPaths(ctx context.Context, r *model.Repository, old plumbing.Hash, sha string) (paths []string, truncated bool, err error) {
	repo, err := s.openRepo(ctx, r.OwnerName, r.Name)
	if err != nil {
		return nil, false, err
	}
	tip, err := repo.CommitObject(plumbing.NewHash(sha))
	if err != nil {
		return nil, false, err
	}
	var from *object.Commit
	if old.IsZero() {
		var base *object.Commit
		if base, err = branchHeadCommit(repo, r.DefaultBranch); err == nil {
			from, err = findMergeBase(repo, base, tip)
		}
		if errors.Is(err, ErrNoCommonAncestor) || errors.Is(err, ErrRefNotFound) {
			return nil, true, nil
		}
	} else {
		from, err = repo.CommitObject(old)
	}
	if err != nil {
		return nil, false, err
	}
	return treeChangedPaths(ctx, from, tip)
}

// source holds sha and differs from base for a fork's pull request.
func (s *CodeService) PullChangedPaths(ctx context.Context, base, source *model.Repository, baseBranch, sha string) (paths []string, truncated bool, err error) {
	repo, err := s.openRepo(ctx, base.OwnerName, base.Name)
	if err != nil {
		return nil, false, err
	}
	if source.ID != base.ID {
		fork, err := s.openRepo(ctx, source.OwnerName, source.Name)
		if err != nil {
			return nil, false, err
		}
		if repo, err = gogit.Open(fallbackStorer{repo.Storer, fork.Storer}, nil); err != nil {
			return nil, false, err
		}
	}
	baseTip, err := branchHeadCommit(repo, baseBranch)
	if err != nil {
		return nil, false, err
	}
	head, err := repo.CommitObject(plumbing.NewHash(sha))
	if err != nil {
		return nil, false, err
	}
	from, err := pullBaseCommit(repo, baseTip, head)
	if err != nil {
		return nil, false, err
	}
	return treeChangedPaths(ctx, from, head)
}

// Without rename detection, so a move lists both its old and its new path.
func treeChangedPaths(ctx context.Context, from, to *object.Commit) ([]string, bool, error) {
	a, err := from.Tree()
	if err != nil {
		return nil, false, err
	}
	b, err := to.Tree()
	if err != nil {
		return nil, false, err
	}
	changes, err := object.DiffTreeWithOptions(ctx, a, b, nil)
	if err != nil {
		return nil, false, err
	}
	if len(changes) > maxChangedPaths {
		return nil, true, nil
	}
	paths := make([]string, len(changes))
	for i, c := range changes {
		if paths[i] = c.To.Name; paths[i] == "" {
			paths[i] = c.From.Name
		}
	}
	return paths, false, nil
}
