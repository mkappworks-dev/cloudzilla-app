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

type Comparison struct {
	Commits      []CommitSummary // newest first, at most compareCommitLimit
	TotalCommits int
	Diff         *PRDiffResult
	// DiffTooLarge leaves Diff empty.
	DiffTooLarge bool
	Mergeability Mergeability
}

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
func (s *CodeService) openForCompare(ctx context.Context, v, headView RefView, headBranch string) (*gogit.Repository, plumbing.Hash, error) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return nil, plumbing.ZeroHash, err
	}
	if headView.owner() == "" {
		return repo, plumbing.ZeroHash, nil
	}
	headRepo, err := s.openView(ctx, headView)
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

func compareHead(ctx context.Context, v RefView, repo *gogit.Repository, headBranch string, headHash plumbing.Hash) (*object.Commit, error) {
	if !headHash.IsZero() {
		return repo.CommitObject(headHash)
	}
	c, _, err := v.resolve(ctx, repo, headBranch)
	return c, err
}

const maxAheadCandidates = 20

// A branch sharing no history with base, such as an orphan gh-pages, never counts. Pushes aren't timed per branch, so
// the tip's commit time stands in for the push.
func (s *CodeService) NewestBranchAhead(ctx context.Context, v, headView RefView, base string) (string, error) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return "", err
	}
	headRepo := repo
	if headView.owner() != "" {
		if headRepo, err = s.openView(ctx, headView); err != nil {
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

// headView names no repository unless the head is a fork.
func (s *CodeService) Compare(ctx context.Context, v, headView RefView, base, headBranch string) (*Comparison, error) {
	repo, headHash, err := s.openForCompare(ctx, v, headView, headBranch)
	if err != nil {
		return nil, err
	}
	baseCommit, _, err := v.resolve(ctx, repo, base)
	if err != nil {
		return nil, err
	}
	headCommit, err := compareHead(ctx, v, repo, headBranch, headHash)
	if err != nil {
		return nil, err
	}

	commits, err := commitRange(stopping(ctx, repo), baseCommit.Hash, headCommit.Hash)
	if err != nil {
		return nil, err
	}
	diff, err := diffCommits(ctx, repo, baseCommit, headCommit)
	tooLarge := errors.Is(err, ErrDiffTooLarge)
	if tooLarge {
		diff, err = &PRDiffResult{}, nil
	}
	if err != nil {
		return nil, err
	}
	mergeability, err := mergeabilityOf(ctx, repo, base, headBranch, baseCommit, headCommit)
	if err != nil {
		return nil, err
	}
	highlightDiffsIn(repo, diff.Files)

	out := &Comparison{TotalCommits: len(commits), Diff: diff, DiffTooLarge: tooLarge, Mergeability: mergeability}
	for _, c := range commits[:min(len(commits), compareCommitLimit)] {
		out.Commits = append(out.Commits, summarizeCommit(c))
	}
	return out, nil
}
