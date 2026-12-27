package service

import (
	"context"
	"fmt"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/revlist"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// PullHeadRef is the ref in the base repository that holds a cross-repository pull request's head commit.
func PullHeadRef(number int) plumbing.ReferenceName {
	return plumbing.ReferenceName(fmt.Sprintf("refs/pull/%d/head", number))
}

// CopyPullHead writes no ref: the PR number is not known until the row exists.
//
// It reads the head repository as everybody does: a pull request in base can't be hidden by an Invite list of its fork.
func (s *CodeService) CopyPullHead(ctx context.Context, headRepo *model.Repository, headBranch string, baseRepo *model.Repository) (plumbing.Hash, error) {
	headView := FullView(headRepo)
	if s.refAccess != nil {
		var err error
		if headView, err = s.refAccess.PublicView(ctx, headRepo); err != nil {
			return plumbing.ZeroHash, err
		}
	}
	head, err := s.openView(ctx, headView)
	if err != nil {
		return plumbing.ZeroHash, fmt.Errorf("open head repository: %w", err)
	}
	base, err := s.openView(ctx, FullView(baseRepo))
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
	if err := s.refAccess.refuseHiddenCommits(ctx, baseRepo, base, tip); err != nil {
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
