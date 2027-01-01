package service

import (
	"context"
	"fmt"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// forkHead holds the two sides of a pull request from a fork: read from both repositories at once, until bring copies the
// base's commits into the fork.
type forkHead struct {
	fork, parent, both *gogit.Repository
	base, head         *object.Commit
}

// forkHeadStorer is a fallbackStorer whose viewer sees both sides, so objectSize reads both too.
type forkHeadStorer struct{ fallbackStorer }

func (s *CodeService) openForkHead(ctx context.Context, fork, parent RefView, base, head string, headTip plumbing.Hash) (*forkHead, error) {
	f := &forkHead{}
	var err error
	if f.fork, f.parent, err = s.openForkPair(ctx, fork, parent); err != nil {
		return nil, err
	}
	if f.both, err = gogit.Open(forkHeadStorer{fallbackStorer{f.fork.Storer, f.parent.Storer}}, nil); err != nil {
		return nil, err
	}
	baseCommit, _, err := parent.resolve(ctx, f.parent, base)
	if err != nil {
		return nil, err
	}
	headCommit, err := resolveHead(f.fork, head, headTip)
	if err != nil {
		return nil, err
	}
	if f.base, err = f.both.CommitObject(baseCommit.Hash); err != nil {
		return nil, err
	}
	f.head, err = f.both.CommitObject(headCommit.Hash)
	return f, err
}

// bring is called only once the merge is known to work. A rule of the fork can still refuse the commit, and then leaves the
// base's objects there unreferenced, as a refused push does.
func (f *forkHead) bring(ctx context.Context, s *CodeService, fork, parent RefView) error {
	if err := s.copyObjects(ctx, f.parent, f.fork, f.base.Hash, parent.repo, fork.repo, s.quota.limitPacks(packLimits(s.cfg), fork.repo, 0)); err != nil {
		return err
	}
	var err error
	if f.base, err = f.fork.CommitObject(f.base.Hash); err != nil {
		return err
	}
	f.head, err = f.fork.CommitObject(f.head.Hash)
	return err
}

// UpdateForkPullBranch is UpdatePullBranch for a head branch in a fork. The caller asks
// HeadGrantService.CheckBaseCommits first.
func (s *CodeService) UpdateForkPullBranch(ctx context.Context, fork, parent RefView, base, head string, headHash plumbing.Hash, author GitAuthor, check RefCheck) (RefUpdate, error) {
	f, err := s.openForkHead(ctx, fork, parent, base, head, headHash)
	if err != nil {
		return RefUpdate{}, err
	}
	if upToDate, err := isAncestor(f.both, f.base, f.head); err != nil {
		return RefUpdate{}, err
	} else if upToDate {
		return RefUpdate{}, ErrBranchUpToDate
	}
	if behind, err := isAncestor(f.both, f.head, f.base); err != nil {
		return RefUpdate{}, err
	} else if !behind {
		mb, err := findMergeBase(f.both, f.base, f.head)
		if err != nil {
			return RefUpdate{}, fmt.Errorf("cannot find merge base: %w", err)
		}
		if clean, err := mergesCleanly(ctx, f.both, mb, f.head, f.base); err != nil {
			return RefUpdate{}, err
		} else if !clean {
			return RefUpdate{}, errUpdateConflicts
		}
	}
	if err := f.bring(ctx, s, fork, parent); err != nil {
		return RefUpdate{}, err
	}
	return s.updateHead(ctx, fork, f.fork, base, head, f.base, f.head, author, check)
}

// ResolveForkPullConflicts is ResolvePullConflicts for a head branch in a fork, under the same condition as
// UpdateForkPullBranch.
func (s *CodeService) ResolveForkPullConflicts(ctx context.Context, fork, parent RefView, base, head string, baseTip, headTip plumbing.Hash, author GitAuthor, message string, resolutions []ConflictResolution, check RefCheck) (RefUpdate, error) {
	f, err := s.openForkHead(ctx, fork, parent, base, head, headTip)
	if err != nil {
		return RefUpdate{}, err
	}
	if f.base.Hash != baseTip {
		return RefUpdate{}, ErrRefMoved
	}
	conflicts, err := resolvableConflicts(ctx, f.both, f.base, f.head)
	if err != nil {
		return RefUpdate{}, err
	}
	if _, err := matchResolutions(conflicts.Files, resolutions); err != nil {
		return RefUpdate{}, err
	}
	if err := f.bring(ctx, s, fork, parent); err != nil {
		return RefUpdate{}, err
	}
	return s.resolveHeadConflicts(ctx, fork, f.fork, base, head, f.base, f.head, author, message, resolutions, check)
}
