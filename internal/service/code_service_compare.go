package service

import (
	"errors"
	"fmt"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/storer"
	"github.com/go-git/go-git/v5/storage"
)

const compareCommitLimit = 50

// Comparison is what a pull request from head into base would hold.
type Comparison struct {
	Commits      []CommitSummary // newest first, at most compareCommitLimit
	TotalCommits int
	Diff         *PRDiffResult
	Mergeability Mergeability
}

// fallbackStorer reads an object from the head repository when the base lacks it.
type fallbackStorer struct {
	storage.Storer
	head storer.EncodedObjectStorer
}

func (s fallbackStorer) EncodedObject(t plumbing.ObjectType, h plumbing.Hash) (plumbing.EncodedObject, error) {
	o, err := s.Storer.EncodedObject(t, h)
	if errors.Is(err, plumbing.ErrObjectNotFound) {
		return s.head.EncodedObject(t, h)
	}
	return o, err
}

// Compare previews a pull request from headBranch into base. headOwner and headName are empty unless the head is a
// fork, whose objects are read where they are: a preview must not copy them into the base repository.
func (s *CodeService) Compare(owner, repoName, headOwner, headName, base, headBranch string) (*Comparison, error) {
	repo, err := s.openRepo(owner, repoName)
	if err != nil {
		return nil, err
	}
	var headHash plumbing.Hash
	if headOwner != "" {
		headRepo, err := s.openRepo(headOwner, headName)
		if err != nil {
			return nil, fmt.Errorf("open head repository: %w", err)
		}
		ref, err := headRepo.Reference(plumbing.NewBranchReferenceName(headBranch), true)
		if err != nil {
			return nil, fmt.Errorf("head branch %q: %w", headBranch, err)
		}
		headHash = ref.Hash()
		if repo, err = gogit.Open(fallbackStorer{repo.Storer, headRepo.Storer}, nil); err != nil {
			return nil, err
		}
	}
	baseCommit, _, err := resolveRef(repo, base)
	if err != nil {
		return nil, err
	}
	headCommit, _, err := resolveRef(repo, headBranch)
	if headOwner != "" {
		headCommit, err = repo.CommitObject(headHash)
	}
	if err != nil {
		return nil, err
	}

	commits, err := commitRange(repo, baseCommit.Hash, headCommit.Hash)
	if err != nil {
		return nil, err
	}
	diff, err := diffCommits(repo, baseCommit, headCommit)
	if err != nil {
		return nil, err
	}
	mergeability, err := mergeabilityOf(repo, base, headBranch, baseCommit, headCommit)
	if err != nil {
		return nil, err
	}
	highlightDiffsIn(repo, diff.Files)

	out := &Comparison{TotalCommits: len(commits), Diff: diff, Mergeability: mergeability}
	for _, c := range commits[:min(len(commits), compareCommitLimit)] {
		out.Commits = append(out.Commits, summarizeCommit(c))
	}
	return out, nil
}
