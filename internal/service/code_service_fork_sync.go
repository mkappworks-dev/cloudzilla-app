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
	// ErrForkUpToDate marks a sync request when the parent branch has nothing the fork's lacks.
	ErrForkUpToDate = errors.New("this branch already has everything on the parent branch")
	// ErrForkSyncConflict marks a sync whose merge would conflict.
	ErrForkSyncConflict = errors.New("can't sync: the fork and its parent changed the same files; merge the parent locally and push")
)

// ForkDivergence is how many commits a fork's branch has that the parent's lacks (Ahead) and the reverse (Behind).
type ForkDivergence struct {
	Ahead, Behind int
}

// ForkDivergence compares a fork's branch with a branch of its parent. The two repositories keep separate object
// stores, so the walks read the parent's objects through the fork's store without copying them.
func (s *CodeService) ForkDivergence(ctx context.Context, forkOwner, forkName, forkBranch, parentOwner, parentName, parentBranch string) (ForkDivergence, error) {
	fork, parent, err := s.openForkPair(ctx, forkOwner, forkName, parentOwner, parentName)
	if err != nil {
		return ForkDivergence{}, err
	}
	forkTip, _, err := resolveRef(fork, forkBranch)
	if err != nil {
		return ForkDivergence{}, err
	}
	parentTip, _, err := resolveRef(parent, parentBranch)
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

// SyncFork brings the parent's branch into the fork's: a fast-forward when the fork has nothing of its own, else a
// merge commit by author. A conflict returns ErrForkSyncConflict and leaves the fork as it was. check judges the ref
// update once its commits are in the fork's store, and its error leaves the branch where it was.
func (s *CodeService) SyncFork(ctx context.Context, forkOwner, forkName, forkBranch, parentOwner, parentName, parentBranch string, author GitAuthor, check RefCheck) (RefUpdate, error) {
	fork, parent, err := s.openForkPair(ctx, forkOwner, forkName, parentOwner, parentName)
	if err != nil {
		return RefUpdate{}, err
	}
	forkTip, _, err := resolveRef(fork, forkBranch)
	if err != nil {
		return RefUpdate{}, err
	}
	parentTip, _, err := resolveRef(parent, parentBranch)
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
		if _, ok, err := mergeFiles(mb, forkTip, parentTip); err != nil {
			return RefUpdate{}, err
		} else if !ok {
			return RefUpdate{}, ErrForkSyncConflict
		}
	}

	if err := copyObjects(parent, fork, parentTip.Hash); err != nil {
		return RefUpdate{}, err
	}
	newTip := parentTip.Hash
	if !fastForward {
		tree, ok, err := mergeTreesNoConflict(fork, mb, forkTip, parentTip)
		if err != nil {
			return RefUpdate{}, err
		} else if !ok {
			return RefUpdate{}, ErrForkSyncConflict
		}
		newTip, err = s.commits.store(ctx, fork.Storer, &object.Commit{
			Author:       author.signature(time.Now()),
			Message:      DefaultMergeMessage(parentOwner+"/"+parentName+":"+parentBranch, forkBranch),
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

func (s *CodeService) openForkPair(ctx context.Context, forkOwner, forkName, parentOwner, parentName string) (fork, parent *gogit.Repository, err error) {
	if fork, err = s.openRepo(ctx, forkOwner, forkName); err != nil {
		return nil, nil, err
	}
	if parent, err = s.openRepo(ctx, parentOwner, parentName); err != nil {
		return nil, nil, err
	}
	return fork, parent, nil
}

// withFallbackObjects is a read view of repo that finds an object the repo lacks in other.
func withFallbackObjects(repo, other *gogit.Repository) (*gogit.Repository, error) {
	return gogit.Open(fallbackStorer{repo.Storer, other.Storer}, nil)
}
