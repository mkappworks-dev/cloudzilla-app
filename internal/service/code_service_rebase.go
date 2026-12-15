package service

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// ErrRebaseMergeCommit refuses a rebase merge of a pull request that holds a merge commit, which can't be replayed
// onto a linear history.
var ErrRebaseMergeCommit = errors.New("cannot rebase: the pull request contains a merge commit; use a merge commit or squash instead")

// RebaseMergePullRequest replays each commit head, at headHash, has over base onto base's tip, oldest first, and
// fast-forwards base to the last. Authors and messages are kept; the committer is the instance, which signs each
// commit. It returns the last rebased commit. A conflict in any commit, or a merge commit in the range, writes no ref.
func (s *CodeService) RebaseMergePullRequest(ctx context.Context, owner, repoName, base, head string, headHash plumbing.Hash) (plumbing.Hash, error) {
	repo, err := s.openRepo(ctx, owner, repoName)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	baseCommit, _, err := resolveRef(repo, base)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	headCommit, err := resolveHead(repo, head, headHash)
	if err != nil {
		return plumbing.ZeroHash, err
	}

	newestFirst, err := commitRange(repo, baseCommit.Hash, headCommit.Hash)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	if len(newestFirst) == 0 {
		return plumbing.ZeroHash, errors.New("cannot rebase: there is nothing to merge")
	}
	for _, c := range newestFirst {
		if len(c.ParentHashes) > 1 {
			return plumbing.ZeroHash, ErrRebaseMergeCommit
		}
	}
	slices.Reverse(newestFirst)

	tip := baseCommit
	for _, c := range newestFirst {
		if len(c.ParentHashes) == 0 {
			return plumbing.ZeroHash, errors.New("cannot rebase: the pull request has a root commit")
		}
		parent, err := repo.CommitObject(c.ParentHashes[0])
		if err != nil {
			return plumbing.ZeroHash, err
		}
		tree, ok, err := mergeTreesNoConflict(repo, parent, tip, c)
		if err != nil {
			return plumbing.ZeroHash, err
		}
		if !ok {
			return plumbing.ZeroHash, errors.New("cannot merge: conflicting changes in both branches")
		}
		h, err := s.commits.store(ctx, repo.Storer, &object.Commit{
			Author:       c.Author,
			Message:      c.Message,
			TreeHash:     tree,
			ParentHashes: []plumbing.Hash{tip.Hash},
		})
		if err != nil {
			return plumbing.ZeroHash, err
		}
		if tip, err = repo.CommitObject(h); err != nil {
			return plumbing.ZeroHash, fmt.Errorf("read rebased commit: %w", err)
		}
	}
	return moveBase(repo, base, baseCommit.Hash, tip.Hash)
}
