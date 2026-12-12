package service

import (
	"errors"
	"fmt"
	"slices"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/mkappworks-dev/cloudzilla-app/internal/gitref"
)

// ErrRebaseMergeCommit refuses a rebase merge of a pull request that holds a merge commit, which can't be replayed
// onto a linear history.
var ErrRebaseMergeCommit = errors.New("cannot rebase: the pull request contains a merge commit; use a merge commit or squash instead")

// RebaseMergePullRequest replays each commit head, at headHash, has over base onto base's tip, oldest first, and
// fast-forwards base to the last. Authors and messages are kept; the committer is the instance, which signs each
// commit. A conflict in any commit, or a merge commit in the range, writes no ref.
func (s *CodeService) RebaseMergePullRequest(owner, repoName, base, head string, headHash plumbing.Hash) error {
	repo, err := s.openRepo(owner, repoName)
	if err != nil {
		return err
	}
	baseCommit, _, err := resolveRef(repo, base)
	if err != nil {
		return err
	}
	headCommit, err := resolveHead(repo, head, headHash)
	if err != nil {
		return err
	}

	newestFirst, err := commitRange(repo, baseCommit.Hash, headCommit.Hash)
	if err != nil {
		return err
	}
	if len(newestFirst) == 0 {
		return errors.New("cannot rebase: there is nothing to merge")
	}
	for _, c := range newestFirst {
		if len(c.ParentHashes) > 1 {
			return ErrRebaseMergeCommit
		}
	}
	slices.Reverse(newestFirst)

	tip := baseCommit
	for _, c := range newestFirst {
		if len(c.ParentHashes) == 0 {
			return errors.New("cannot rebase: the pull request has a root commit")
		}
		parent, err := repo.CommitObject(c.ParentHashes[0])
		if err != nil {
			return err
		}
		tree, ok, err := mergeTreesNoConflict(repo, parent, tip, c)
		if err != nil {
			return err
		}
		if !ok {
			return errors.New("cannot merge: conflicting changes in both branches")
		}
		h, err := s.commits.store(repo.Storer, &object.Commit{
			Author:       c.Author,
			Message:      c.Message,
			TreeHash:     tree,
			ParentHashes: []plumbing.Hash{tip.Hash},
		})
		if err != nil {
			return err
		}
		if tip, err = repo.CommitObject(h); err != nil {
			return fmt.Errorf("read rebased commit: %w", err)
		}
	}
	return gitref.Move(repo.Storer, plumbing.NewBranchReferenceName(base), baseCommit.Hash, tip.Hash)
}
