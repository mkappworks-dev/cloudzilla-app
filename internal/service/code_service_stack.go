package service

import (
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage/memory"
	"github.com/go-git/go-git/v5/storage/transactional"
)

// ConflictError is a merge or replay two sides of which change the same Paths.
type ConflictError struct {
	Paths []string
}

func (e *ConflictError) Error() string {
	return "cannot merge: conflicting changes in both branches"
}

// mergeTrees is mergeTreesNoConflict answering a conflict with a *ConflictError.
func mergeTrees(ctx context.Context, repo *gogit.Repository, mergeBase, base, head *object.Commit) (plumbing.Hash, error) {
	free, err := mergeSlot(ctx, 0)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	defer free()
	merged, conflicts, err := mergeFilesDetailed(ctx, repo, mergeBase, base, head)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	if len(conflicts) > 0 {
		return plumbing.ZeroHash, &ConflictError{Paths: conflicts}
	}
	return buildTree(repo, merged)
}

// mergeSpec is one merge to build on a tip without moving a ref.
type mergeSpec struct {
	strategy string
	// from is where head's own commits start; nil means its merge base with the tip.
	from    *object.Commit
	head    *object.Commit
	author  GitAuthor
	message string
}

// buildMerge returns the commit tip would move to if m were merged into it.
func (s *CodeService) buildMerge(ctx context.Context, repo *gogit.Repository, tip *object.Commit, m mergeSpec) (plumbing.Hash, error) {
	fastForward := checkFastForward(repo, tip, m.head)
	switch m.strategy {
	case "rebase":
		from := m.from
		if from == nil {
			from = tip
		}
		commits, err := commitRange(repo, from.Hash, m.head.Hash)
		if err != nil {
			return plumbing.ZeroHash, err
		}
		if len(commits) == 0 {
			return plumbing.ZeroHash, errors.New("cannot rebase: there is nothing to merge")
		}
		return s.replay(ctx, repo, tip, commits, func(*object.Commit) bool { return true }, nil)
	case "merge", "squash":
	default:
		if !fastForward {
			return plumbing.ZeroHash, errors.New("cannot merge: branches have diverged (fast-forward not possible)")
		}
		return m.head.Hash, nil
	}

	if fastForward && m.strategy == "merge" {
		return m.head.Hash, nil
	}
	tree := m.head.TreeHash
	if !fastForward {
		from := m.from
		var err error
		if from == nil {
			if from, err = findMergeBase(repo, tip, m.head); err != nil {
				return plumbing.ZeroHash, fmt.Errorf("cannot find merge base: %w", err)
			}
		}
		if tree, err = mergeTrees(ctx, repo, from, tip, m.head); err != nil {
			return plumbing.ZeroHash, err
		}
	}
	parents := []plumbing.Hash{tip.Hash}
	if m.strategy == "merge" {
		parents = append(parents, m.head.Hash)
	}
	return s.commits.store(ctx, repo.Storer, &object.Commit{
		Author:       m.author.signature(time.Now()),
		Message:      m.message,
		TreeHash:     tree,
		ParentHashes: parents,
	})
}

// replay copies commits, newest first as commitRange returns them, onto tip and returns the last copy. Authors and
// messages are kept; the committer is the instance, which signs the copy of each commit that signs accepts.
// A conflict is refused with a *ConflictError when resolver is nil, and otherwise settled by it.
func (s *CodeService) replay(ctx context.Context, repo *gogit.Repository, tip *object.Commit, commits []*object.Commit, signs func(*object.Commit) bool, resolver *restackResolver) (plumbing.Hash, error) {
	for _, c := range commits {
		if len(c.ParentHashes) > 1 {
			return plumbing.ZeroHash, ErrRebaseMergeCommit
		}
	}
	for _, c := range slices.Backward(commits) {
		if len(c.ParentHashes) == 0 {
			return plumbing.ZeroHash, errors.New("cannot rebase: the pull request has a root commit")
		}
		parent, err := repo.CommitObject(c.ParentHashes[0])
		if err != nil {
			return plumbing.ZeroHash, err
		}
		message := c.Message
		tree, err := mergeTrees(ctx, repo, parent, tip, c)
		var conflict *ConflictError
		if resolver != nil && errors.As(err, &conflict) {
			tree, message, err = resolver.settle(ctx, repo, parent, tip, c)
			// Only a settled conflict can empty a commit: a clean replay changes files tip left alone.
			if err == nil && tree == tip.TreeHash {
				resolver.drop(c)
				continue
			}
		}
		if err != nil {
			return plumbing.ZeroHash, err
		}
		store := s.commits.store
		if !signs(c) {
			store = s.commits.storeUnsigned
		}
		h, err := store(ctx, repo.Storer, &object.Commit{
			Author:       c.Author,
			Message:      message,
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
	return tip.Hash, nil
}

// stackBoundary is the commit a Child's own commits start after: recorded, the Parent head it was last built on, or its
// merge base with parent when that is nearer. A force-pushed Parent leaves recorded nearer; a Child its author rebased
// leaves the merge base nearer. The result is always an ancestor of child.
func stackBoundary(repo *gogit.Repository, recorded plumbing.Hash, parent, child *object.Commit) (*object.Commit, error) {
	base, err := findMergeBase(repo, parent, child)
	if err != nil {
		return nil, err
	}
	if recorded.IsZero() || recorded == base.Hash {
		return base, nil
	}
	rec, err := repo.CommitObject(recorded)
	if err != nil {
		return base, nil
	}
	inChild, err := isAncestor(repo, rec, child)
	if err != nil {
		return nil, err
	}
	aboveBase, err := isAncestor(repo, base, rec)
	if err != nil {
		return nil, err
	}
	if inChild && aboveBase {
		return rec, nil
	}
	return base, nil
}

// StackBoundary is stackBoundary for branches, resolving parent and child as refs or hashes.
func (s *CodeService) StackBoundary(ctx context.Context, v RefView, recorded, parent, child string) (plumbing.Hash, error) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	p, _, err := v.resolve(ctx, repo, parent)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	c, _, err := v.resolve(ctx, repo, child)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	b, err := stackBoundary(repo, plumbing.NewHash(recorded), p, c)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	return b.Hash, nil
}

// Contains reports whether branch descends from other; both are refs or hashes.
func (s *CodeService) Contains(ctx context.Context, v RefView, branch, other string) (bool, error) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return false, err
	}
	b, _, err := v.resolve(ctx, repo, branch)
	if err != nil {
		return false, err
	}
	o, _, err := v.resolve(ctx, repo, other)
	if err != nil {
		return false, err
	}
	return isAncestor(repo, o, b)
}

// Restack is what RestackBranch did to a branch.
type Restack struct {
	RefUpdate
	Commits int
	// Resolved is how many of the commits took a person's answers to a conflict.
	Resolved int
	// Boundary is the commit the branch's own commits started after.
	Boundary plumbing.Hash
	// SameDiff reports that the branch changes exactly what it changed before.
	SameDiff bool
}

// RestackBranch replays branch's own commits, up to pinned, onto tip and moves the branch, in repository owner/repoName.
// Its own commits are those above stackBoundary(recorded, parent). Old equals New when it already sits on tip. A
// conflict is a *ConflictError, a merge commit ErrRebaseMergeCommit, and a branch that left pinned ErrRefMoved; none of
// them moves the branch. Boundary is set with those errors too.
func (s *CodeService) RestackBranch(ctx context.Context, v RefView, branch string, recorded, parent, tip, pinned plumbing.Hash) (Restack, error) {
	return s.restackBranch(ctx, v, branch, recorded, parent, tip, pinned, nil)
}

func (s *CodeService) restackBranch(ctx context.Context, v RefView, branch string, recorded, parent, tip, pinned plumbing.Hash, resolver *restackResolver) (Restack, error) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return Restack{}, err
	}
	head, err := repo.CommitObject(pinned)
	if err != nil {
		return Restack{}, err
	}
	parentCommit, err := repo.CommitObject(parent)
	if err != nil {
		return Restack{}, err
	}
	tipCommit, err := repo.CommitObject(tip)
	if err != nil {
		return Restack{}, err
	}
	from, err := stackBoundary(repo, recorded, parentCommit, head)
	if err != nil {
		return Restack{}, err
	}
	out := Restack{RefUpdate: RefUpdate{Branch: branch, Old: pinned, New: pinned}, Boundary: from.Hash, SameDiff: true}
	if from.Hash == tip {
		return out, nil
	}
	commits, err := commitRange(repo, from.Hash, pinned)
	if err != nil {
		return out, err
	}
	out.Commits = len(commits)
	signatures := s.verifySignatures(ctx, commits)
	// Signing the copy of an unverified commit would carry it past a rule that requires signed commits.
	next, err := s.replay(ctx, repo, tipCommit, commits, func(c *object.Commit) bool {
		return signatures[c.Hash].Status == SignatureVerified
	}, resolver)
	if err != nil {
		return out, err
	}
	if resolver != nil {
		if err := resolver.finish(tip, next); err != nil {
			return out, err
		}
		out.Commits -= len(resolver.dropped)
		out.Resolved = resolver.answered()
	}
	nextCommit, err := repo.CommitObject(next)
	if err != nil {
		return out, err
	}
	before, err := diffFingerprint(ctx, repo, from, head)
	if err != nil {
		return out, err
	}
	after, err := diffFingerprint(ctx, repo, tipCommit, nextCommit)
	if err != nil {
		return out, err
	}
	if err := s.moveHead(ctx, v, repo, branch, pinned, next); err != nil {
		return out, err
	}
	out.New, out.SameDiff = next, before == after
	return out, nil
}

// TryRestack reports whether RestackBranch would fail on the commits themselves, with its error, and where the branch's
// own commits start. It writes to memory only, so a page can ask on every view.
func (s *CodeService) TryRestack(ctx context.Context, v RefView, recorded, tip, head plumbing.Hash) (plumbing.Hash, error) {
	repo, err := s.openScratch(ctx, v)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	tipCommit, err := repo.CommitObject(tip)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	headCommit, err := repo.CommitObject(head)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	from, err := stackBoundary(repo, recorded, tipCommit, headCommit)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	commits, err := commitRange(repo, from.Hash, head)
	if err != nil {
		return from.Hash, err
	}
	_, err = s.replay(ctx, repo, tipCommit, commits, func(*object.Commit) bool { return false }, nil)
	return from.Hash, err
}

// openScratch opens a repository whose writes stay in memory.
func (s *CodeService) openScratch(ctx context.Context, v RefView) (*gogit.Repository, error) {
	onDisk, err := s.openView(ctx, v)
	if err != nil {
		return nil, err
	}
	return gogit.Open(transactional.NewStorage(onDisk.Storer, memory.NewStorage()), nil)
}

// diffFingerprint identifies the change between two commits by the path, mode and content each touched file had before
// and after. It is stricter than a patch ID: a file that also changed elsewhere counts as a different change.
func diffFingerprint(ctx context.Context, repo *gogit.Repository, from, to *object.Commit) ([sha256.Size]byte, error) {
	var none [sha256.Size]byte
	same := func(_ string, at []mergeFile) bool { return at[0] == at[1] }
	files, err := flattenTogether(ctx, repo, same, from.TreeHash, to.TreeHash)
	if err != nil {
		return none, err
	}
	old, cur := files[0], files[1]
	var lines []string
	for p := range changedPaths(old, cur) {
		a, b := old[p], cur[p]
		lines = append(lines, fmt.Sprintf("%q %s %s %s %s", p, a.mode, a.hash, b.mode, b.hash))
	}
	slices.Sort(lines)
	return sha256.Sum256([]byte(strings.Join(lines, "\n"))), nil
}

// StackMergeMember is one pull request of a Stack to merge, its head pinned.
type StackMergeMember struct {
	Branch string
	Head   plumbing.Hash
	// Recorded is the Parent head the member was last built on; unused for the first.
	Recorded plumbing.Hash
	Message  string
}

// StackMerged is where one member landed: its own commits are Base..Head, and Result is the base's commit after it.
type StackMerged struct {
	Base, Head, Result plumbing.Hash
}

// StackMergeError names the member that couldn't merge.
type StackMergeError struct {
	Index int
	Err   error
}

func (e *StackMergeError) Error() string { return e.Err.Error() }
func (e *StackMergeError) Unwrap() error { return e.Err }

// ErrParentRewritten refuses to merge a Child that holds commits its Parent dropped: they are no member's own, so no
// merge rule would check them.
var ErrParentRewritten = errors.New("the branch below it was rewritten: restack it first")

// StackBases returns, for each member, the commit its own changes start from, as MergeStack will use it. A member whose
// Parent dropped that commit is a *StackMergeError with ErrParentRewritten.
func (s *CodeService) StackBases(ctx context.Context, v RefView, baseTip plumbing.Hash, members []StackMergeMember) ([]plumbing.Hash, error) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return nil, err
	}
	out := make([]plumbing.Hash, len(members))
	out[0] = baseTip
	for i := 1; i < len(members); i++ {
		parent, err := repo.CommitObject(members[i-1].Head)
		if err != nil {
			return nil, err
		}
		child, err := repo.CommitObject(members[i].Head)
		if err != nil {
			return nil, err
		}
		b, err := stackBoundary(repo, members[i].Recorded, parent, child)
		if err != nil {
			return nil, &StackMergeError{Index: i, Err: err}
		}
		kept, err := isAncestor(repo, b, parent)
		if err != nil {
			return nil, err
		}
		if !kept {
			return nil, &StackMergeError{Index: i, Err: ErrParentRewritten}
		}
		out[i] = b.Hash
	}
	return out, nil
}

// MergeStack merges members, Bottom first, into base, each on the result of the one below, and then moves base once
// from baseTip. Nothing moves when any of them can't merge, or when base or a member's branch moved.
func (s *CodeService) MergeStack(ctx context.Context, v RefView, base string, baseTip plumbing.Hash, strategy string, author GitAuthor, members []StackMergeMember) ([]StackMerged, error) {
	out, err := s.BuildStack(ctx, v, base, baseTip, strategy, author, members)
	if err != nil {
		return nil, err
	}
	return out, s.landBuilt(ctx, v, base, baseTip, out, members)
}

func (s *CodeService) SameFiles(ctx context.Context, v RefView, a, b plumbing.Hash) (bool, error) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return false, err
	}
	first, err := repo.CommitObject(a)
	if err != nil {
		return false, err
	}
	second, err := repo.CommitObject(b)
	if err != nil {
		return false, err
	}
	return first.TreeHash == second.TreeHash, nil
}

// LandBuilt moves base from baseTip to the last commit of built, or returns ErrRefMoved.
func (s *CodeService) LandBuilt(ctx context.Context, v RefView, base string, baseTip plumbing.Hash, built []StackMerged) error {
	return s.landBuilt(ctx, v, base, baseTip, built, nil)
}

// landBuilt is LandBuilt that also refuses when the branch of one of pinned has left its head.
func (s *CodeService) landBuilt(ctx context.Context, v RefView, base string, baseTip plumbing.Hash, built []StackMerged, pinned []StackMergeMember) error {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return err
	}
	heads := make([]plumbing.Hash, len(built))
	for i, m := range built {
		heads[i] = m.Head
	}
	return s.moveBase(ctx, v, repo, base, heads, baseTip, built[len(built)-1].Result, func() error {
		for i, m := range pinned {
			if _, err := resolveHead(repo, m.Branch, m.Head); err != nil {
				return &StackMergeError{Index: i, Err: err}
			}
		}
		return nil
	})
}

// BuildStack makes the commits of MergeStack on tip, which need not be base's, without moving a ref.
func (s *CodeService) BuildStack(ctx context.Context, v RefView, base string, tip plumbing.Hash, strategy string, author GitAuthor, members []StackMergeMember) ([]StackMerged, error) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return nil, err
	}
	return s.buildStack(ctx, v, repo, base, tip, strategy, author, members)
}

// TryStack returns the error that BuildStack would, writing to memory only.
func (s *CodeService) TryStack(ctx context.Context, v RefView, base string, tip plumbing.Hash, strategy string, author GitAuthor, members []StackMergeMember) error {
	repo, err := s.openScratch(ctx, v)
	if err != nil {
		return err
	}
	_, err = s.buildStack(ctx, v, repo, base, tip, strategy, author, members)
	return err
}

func (s *CodeService) buildStack(ctx context.Context, v RefView, repo *gogit.Repository, base string, onto plumbing.Hash, strategy string, author GitAuthor, members []StackMergeMember) ([]StackMerged, error) {
	bases, err := s.StackBases(ctx, v, onto, members)
	if err != nil {
		return nil, err
	}
	tip, err := repo.CommitObject(onto)
	if err != nil {
		return nil, err
	}
	out := make([]StackMerged, len(members))
	for i, m := range members {
		spec := mergeSpec{strategy: strategy, author: author}
		if spec.head, err = resolveHead(repo, m.Branch, m.Head); err != nil {
			return nil, &StackMergeError{Index: i, Err: err}
		}
		if i > 0 {
			if spec.from, err = repo.CommitObject(bases[i]); err != nil {
				return nil, err
			}
		}
		spec.message = strings.TrimSpace(m.Message)
		if strategy == "merge" {
			spec.message = cmp.Or(spec.message, DefaultMergeMessage(m.Branch, base))
		}
		result, err := s.buildMerge(ctx, repo, tip, spec)
		if err != nil {
			return nil, &StackMergeError{Index: i, Err: err}
		}
		if tip, err = repo.CommitObject(result); err != nil {
			return nil, err
		}
		out[i] = StackMerged{Base: bases[i], Head: m.Head, Result: result}
	}
	return out, nil
}
