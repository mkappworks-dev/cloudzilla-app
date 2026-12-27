package service

import (
	"context"
	"fmt"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/revlist"
)

// PullHeadRef is the ref in the base repository that holds a cross-repository pull request's head commit.
func PullHeadRef(number int) plumbing.ReferenceName {
	return plumbing.ReferenceName(fmt.Sprintf("refs/pull/%d/head", number))
}

// CopyPullHead writes no ref: the PR number is not known until the row exists.
func (s *CodeService) CopyPullHead(ctx context.Context, headView RefView, headBranch string, baseView RefView) (plumbing.Hash, error) {
	head, err := s.openView(ctx, headView)
	if err != nil {
		return plumbing.ZeroHash, fmt.Errorf("open head repository: %w", err)
	}
	base, err := s.openView(ctx, baseView)
	if err != nil {
		return plumbing.ZeroHash, fmt.Errorf("open base repository: %w", err)
	}
	tipRef, err := head.Reference(plumbing.NewBranchReferenceName(headBranch), true)
	if err != nil {
		return plumbing.ZeroHash, fmt.Errorf("head branch %q: %w", headBranch, err)
	}
	tip := tipRef.Hash()
	if err := copyObjects(head, base, tip); err != nil {
		return plumbing.ZeroHash, err
	}
	return tip, nil
}

func copyObjects(src, dst *gogit.Repository, tip plumbing.Hash) error {
	// The walk may only skip commits the source store can read; a dst-only commit would fail it.
	var have []plumbing.Hash
	branches, err := dst.Branches()
	if err != nil {
		return fmt.Errorf("list base branches: %w", err)
	}
	_ = branches.ForEach(func(ref *plumbing.Reference) error {
		if src.Storer.HasEncodedObject(ref.Hash()) == nil {
			have = append(have, ref.Hash())
		}
		return nil
	})

	hashes, err := revlist.Objects(src.Storer, []plumbing.Hash{tip}, have)
	if err != nil {
		return fmt.Errorf("list head objects: %w", err)
	}
	for _, h := range hashes {
		if dst.Storer.HasEncodedObject(h) == nil {
			continue
		}
		obj, err := src.Storer.EncodedObject(plumbing.AnyObject, h)
		if err != nil {
			return fmt.Errorf("read head object %s: %w", h, err)
		}
		if _, err := dst.Storer.SetEncodedObject(obj); err != nil {
			return fmt.Errorf("write base object %s: %w", h, err)
		}
	}
	return nil
}

func (s *CodeService) SetPullHeadRef(ctx context.Context, v RefView, number int, commit plumbing.Hash) error {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return err
	}
	return setPullHeadRef(repo, number, commit)
}

func setPullHeadRef(repo *gogit.Repository, number int, commit plumbing.Hash) error {
	return repo.Storer.SetReference(plumbing.NewHashReference(PullHeadRef(number), commit))
}
