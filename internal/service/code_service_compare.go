package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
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

// openForCompare opens the base repository. For a fork head it also returns the head branch's tip, with the base's
// store widened to read the fork's objects where they are: a comparison must not copy them into the base.
func (s *CodeService) openForCompare(ctx context.Context, owner, repoName, headOwner, headName, headBranch string) (*gogit.Repository, plumbing.Hash, error) {
	repo, err := s.openRepo(ctx, owner, repoName)
	if err != nil {
		return nil, plumbing.ZeroHash, err
	}
	if headOwner == "" {
		return repo, plumbing.ZeroHash, nil
	}
	headRepo, err := s.openRepo(ctx, headOwner, headName)
	if err != nil {
		return nil, plumbing.ZeroHash, fmt.Errorf("open head repository: %w", err)
	}
	ref, err := headRepo.Reference(plumbing.NewBranchReferenceName(headBranch), true)
	if err != nil {
		return nil, plumbing.ZeroHash, fmt.Errorf("head branch %q: %w", headBranch, ErrRefNotFound)
	}
	widened, err := gogit.Open(fallbackStorer{repo.Storer, headRepo.Storer}, nil)
	if err != nil {
		return nil, plumbing.ZeroHash, err
	}
	return widened, ref.Hash(), nil
}

// compareHead resolves the head commit: headHash when the head is a fork's branch, else headBranch in repo.
func compareHead(repo *gogit.Repository, headBranch string, headHash plumbing.Hash) (*object.Commit, error) {
	if !headHash.IsZero() {
		return repo.CommitObject(headHash)
	}
	c, _, err := resolveRef(repo, headBranch)
	return c, err
}

// maxAheadCandidates bounds how many branches NewestBranchAhead walks history for on one page load.
const maxAheadCandidates = 20

// NewestBranchAhead names the head repository's newest branch with commits base lacks, or "" when none of the newest
// maxAheadCandidates has any. A branch sharing no history with base, such as an orphan gh-pages, never counts. headOwner and headName are as for Compare. Pushes aren't timed per branch, so the
// tip's commit time stands in for the push.
func (s *CodeService) NewestBranchAhead(ctx context.Context, owner, repoName, headOwner, headName, base string) (string, error) {
	repo, err := s.openRepo(ctx, owner, repoName)
	if err != nil {
		return "", err
	}
	headRepo := repo
	if headOwner != "" {
		if headRepo, err = s.openRepo(ctx, headOwner, headName); err != nil {
			return "", fmt.Errorf("open head repository: %w", err)
		}
		if repo, err = gogit.Open(fallbackStorer{repo.Storer, headRepo.Storer}, nil); err != nil {
			return "", err
		}
	}
	baseCommit, err := branchHeadCommit(repo, base)
	if err != nil {
		return "", err
	}

	type tip struct {
		name   string
		commit *object.Commit
	}
	var tips []tip
	refs, err := headRepo.Branches()
	if err != nil {
		return "", err
	}
	err = refs.ForEach(func(ref *plumbing.Reference) error {
		// A tip that can't be read is only left out: one bad branch shouldn't cost the page its suggestion.
		if c, err := repo.CommitObject(ref.Hash()); err == nil && c.Hash != baseCommit.Hash {
			tips = append(tips, tip{ref.Name().Short(), c})
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	slices.SortFunc(tips, func(a, b tip) int {
		return cmp.Or(b.commit.Committer.When.Compare(a.commit.Committer.When), cmp.Compare(a.name, b.name))
	})
	// Tips come newest first, so one walk down from base recognises every merged one. A tip it misses may still be
	// merged when commit dates run backwards, so only the merge base settles that.
	fromBase := newPaintWalk(repo)
	fromBase.start(baseCommit, fromA)
	for _, t := range tips[:min(len(tips), maxAheadCandidates)] {
		if err := fromBase.downTo(ctx, t.commit.Committer.When); err != nil {
			return "", err
		}
		if fromBase.nodes[t.commit.Hash] != nil {
			continue
		}
		mergeBase, err := findMergeBase(repo, t.commit, baseCommit)
		if errors.Is(err, ErrNoCommonAncestor) {
			continue
		}
		if err != nil {
			return "", err
		}
		if mergeBase.Hash != t.commit.Hash {
			return t.name, nil
		}
	}
	return "", nil
}

func branchHeadCommit(repo *gogit.Repository, branch string) (*object.Commit, error) {
	ref, err := repo.Reference(plumbing.NewBranchReferenceName(branch), true)
	if err != nil {
		return nil, fmt.Errorf("branch %q: %w", branch, ErrRefNotFound)
	}
	return repo.CommitObject(ref.Hash())
}

// Compare previews a pull request from headBranch into base. headOwner and headName are empty unless the head is a
// fork, whose objects are read where they are: a preview must not copy them into the base repository.
func (s *CodeService) Compare(ctx context.Context, owner, repoName, headOwner, headName, base, headBranch string) (*Comparison, error) {
	repo, headHash, err := s.openForCompare(ctx, owner, repoName, headOwner, headName, headBranch)
	if err != nil {
		return nil, err
	}
	baseCommit, _, err := resolveRef(repo, base)
	if err != nil {
		return nil, err
	}
	headCommit, err := compareHead(repo, headBranch, headHash)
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
