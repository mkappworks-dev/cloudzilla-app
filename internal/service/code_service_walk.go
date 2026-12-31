package service

import (
	"context"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// WalkTree takes the commit rather than a ref so a caller that keys on the commit hash walks exactly that commit.
func (s *CodeService) WalkTree(ctx context.Context, v RefView, commit *object.Commit, fn func(path string, size int64) error) error {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return err
	}
	sizes := map[plumbing.Hash]int64{}
	return newWalkBudget(ctx, repo.Storer).walk(commit.TreeHash, func(path string, e object.TreeEntry) error {
		if e.Mode == filemode.Dir || e.Mode == filemode.Submodule {
			return nil
		}
		size, ok := sizes[e.Hash]
		if !ok {
			var err error
			if size, err = objectSize(repo.Storer, e.Hash); err != nil {
				return err
			}
			sizes[e.Hash] = size
		}
		return fn(path, size)
	})
}
