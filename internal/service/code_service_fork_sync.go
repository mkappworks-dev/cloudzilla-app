package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/mkappworks-dev/cloudzilla-app/internal/gitref"
)

var (
	ErrForkUpToDate     = errors.New("this branch already has everything on the parent branch")
	ErrForkSyncConflict = errors.New("can't sync: the fork and its parent changed the same files; merge the parent locally and push")
)

// ForkDivergence is how many commits a fork's branch has that the parent's lacks (Ahead) and the reverse (Behind).
type ForkDivergence struct {
	Ahead, Behind int
}

// The two repositories keep separate object stores, so the walks read the parent's objects through the fork's store
// without copying them.
func (s *CodeService) ForkDivergence(ctx context.Context, forkView RefView, forkBranch string, parentView RefView, parentBranch string) (ForkDivergence, error) {
	fork, parent, err := s.openForkPair(ctx, forkView, parentView)
	if err != nil {
		return ForkDivergence{}, err
	}
	forkTip, _, err := forkView.resolve(ctx, fork, forkBranch)
	if err != nil {
		return ForkDivergence{}, err
	}
	parentTip, _, err := parentView.resolve(ctx, parent, parentBranch)
	if err != nil {
		return ForkDivergence{}, err
	}
	both, err := withFallbackObjects(fork, parent)
	if err != nil {
		return ForkDivergence{}, err
	}
	if forkTip, err = both.CommitObject(forkTip.Hash); err != nil {
		return ForkDivergence{}, err
	}
	if parentTip, err = both.CommitObject(parentTip.Hash); err != nil {
		return ForkDivergence{}, err
	}
	mb, err := findMergeBase(both, forkTip, parentTip)
	if err != nil {
		return ForkDivergence{}, err
	}
	ahead, err := countCommitsBetween(both, mb, forkTip)
	if err != nil {
		return ForkDivergence{}, err
	}
	behind, err := countCommitsBetween(both, mb, parentTip)
	if err != nil {
		return ForkDivergence{}, err
	}
	return ForkDivergence{Ahead: ahead, Behind: behind}, nil
}

func (s *CodeService) SyncFork(ctx context.Context, forkView RefView, forkBranch string, parentView RefView, parentBranch string, author GitAuthor, check RefCheck) (RefUpdate, error) {
	fork, parent, err := s.openForkPair(ctx, forkView, parentView)
	if err != nil {
		return RefUpdate{}, err
	}
	forkTip, _, err := forkView.resolve(ctx, fork, forkBranch)
	if err != nil {
		return RefUpdate{}, err
	}
	parentTip, _, err := parentView.resolve(ctx, parent, parentBranch)
	if err != nil {
		return RefUpdate{}, err
	}
	both, err := withFallbackObjects(fork, parent)
	if err != nil {
		return RefUpdate{}, err
	}
	if forkTip, err = both.CommitObject(forkTip.Hash); err != nil {
		return RefUpdate{}, err
	}
	if parentTip, err = both.CommitObject(parentTip.Hash); err != nil {
		return RefUpdate{}, err
	}

	if behindNothing, err := isAncestor(both, parentTip, forkTip); err != nil {
		return RefUpdate{}, err
	} else if behindNothing {
		return RefUpdate{}, ErrForkUpToDate
	}
	fastForward, err := isAncestor(both, forkTip, parentTip)
	if err != nil {
		return RefUpdate{}, err
	}
	var mb *object.Commit
	if !fastForward {
		if mb, err = findMergeBase(both, forkTip, parentTip); err != nil {
			return RefUpdate{}, fmt.Errorf("cannot find merge base: %w", err)
		}
		// Not mergeTreesNoConflict: a refused sync must not copy the parent's objects into the fork.
		if ok, err := mergesCleanly(ctx, both, mb, forkTip, parentTip); err != nil {
			return RefUpdate{}, err
		} else if !ok {
			return RefUpdate{}, ErrForkSyncConflict
		}
	}

	if err := s.copyObjects(ctx, parent, fork, parentTip.Hash, parentView.repo, forkView.repo, s.quota.limitPacks(packLimits(s.cfg), forkView.repo, 0)); err != nil {
		return RefUpdate{}, err
	}
	newTip := parentTip.Hash
	if !fastForward {
		tree, ok, err := mergeTreesNoConflict(ctx, fork, mb, forkTip, parentTip)
		if err != nil {
			return RefUpdate{}, err
		} else if !ok {
			return RefUpdate{}, ErrForkSyncConflict
		}
		newTip, err = s.commits.store(ctx, fork.Storer, &object.Commit{
			Author:       author.signature(time.Now()),
			Message:      DefaultMergeMessage(parentView.owner()+"/"+parentView.name()+":"+parentBranch, forkBranch),
			TreeHash:     tree,
			ParentHashes: []plumbing.Hash{forkTip.Hash, parentTip.Hash},
		})
		if err != nil {
			return RefUpdate{}, err
		}
	}
	if check != nil {
		if err := check(fork, forkTip.Hash, newTip); err != nil {
			return RefUpdate{}, err
		}
	}
	if err := gitref.Move(fork.Storer, plumbing.NewBranchReferenceName(forkBranch), forkTip.Hash, newTip); err != nil {
		return RefUpdate{}, err
	}
	return RefUpdate{Branch: forkBranch, Old: forkTip.Hash, New: newTip}, nil
}

func (s *CodeService) openForkPair(ctx context.Context, forkView, parentView RefView) (fork, parent *gogit.Repository, err error) {
	if fork, err = s.openView(ctx, forkView); err != nil {
		return nil, nil, err
	}
	if parent, err = s.openView(ctx, parentView); err != nil {
		return nil, nil, err
	}
	return fork, parent, nil
}

func withFallbackObjects(repo, other *gogit.Repository) (*gogit.Repository, error) {
	return gogit.Open(fallbackStorer{repo.Storer, other.Storer}, nil)
}
