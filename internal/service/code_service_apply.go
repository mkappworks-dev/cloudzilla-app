package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage/transactional"

	"github.com/mkappworks-dev/cloudzilla-app/internal/gitref"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

var (
	ErrMergeNotRecorded = errors.New("this merge wasn't recorded; revert its commit instead")
	ErrPullNotMerged    = errors.New("only a merged pull request can be reverted")
	ErrRootCommit       = errors.New("the first commit of a history can't be reverted or cherry-picked")
	ErrNotOnBranch      = errors.New("the branch doesn't hold this change, so there is nothing to revert there")
	ErrOnBranch         = errors.New("the branch already holds this commit")
	ErrNothingToApply   = errors.New("the branch already has this change")
	ErrNothingToRevert  = errors.New("the branch no longer has this change")
)

// Change is a revert or a cherry-pick, worked out and not written yet.
type Change struct {
	// Target is the branch the change is for.
	Target string
	// Title is what a pull request with this change is called, and Body what it says.
	Title, Body string
	// Merge reports a merge commit, which is taken against its first parent.
	Merge bool

	message  string
	from, to *object.Commit
	tip      plumbing.Hash
	picked   *object.Commit
}

// Pick reports a cherry-pick, which keeps the author and the message of its commit.
func (c *Change) Pick() bool { return c.picked != nil }

// RevertOfPull undoes a merged pull request on the branch it was merged into. Unless named, nothing in the change tells
// of the pull request.
func (s *CodeService) RevertOfPull(ctx context.Context, v RefView, pr *model.PullRequest, named bool) (*Change, error) {
	if pr.State != model.PRStateMerged {
		return nil, ErrPullNotMerged
	}
	if pr.MergedCommitSHA == "" || pr.MergedHeadSHA == "" || pr.MergedBaseSHA == "" {
		return nil, ErrMergeNotRecorded
	}
	repo, err := s.openView(ctx, v)
	if err != nil {
		return nil, err
	}
	tip, err := branchCommit(repo, pr.BaseBranch)
	if err != nil {
		return nil, err
	}
	merged, err := repo.CommitObject(plumbing.NewHash(pr.MergedCommitSHA))
	if errors.Is(err, plumbing.ErrObjectNotFound) {
		return nil, ErrMergeNotRecorded
	}
	if err != nil {
		return nil, err
	}
	if held, err := isAncestor(repo, merged, tip); err != nil {
		return nil, err
	} else if !held {
		return nil, ErrNotOnBranch
	}
	before, err := beforeMerge(repo, merged, plumbing.NewHash(pr.MergedBaseSHA), plumbing.NewHash(pr.MergedHeadSHA))
	if errors.Is(err, plumbing.ErrObjectNotFound) {
		return nil, ErrMergeNotRecorded
	}
	if err != nil {
		return nil, err
	}
	c := &Change{Target: pr.BaseBranch, from: merged, to: before, tip: tip.Hash}
	if named {
		c.Title, c.Body = revertTitle(pr.Title), fmt.Sprintf("Reverts #%d", pr.Number)
		c.message = fmt.Sprintf("%s\n\nThis reverts pull request #%d.\n", c.Title, pr.Number)
		return c, nil
	}
	c.nameRevert(merged)
	return c, nil
}

// beforeMerge is the commit the base branch was at before the merge that left it at merged. recordedBase is where the
// pull request's own commits start, which for a Stack member may be a commit the base never held.
func beforeMerge(repo *gogit.Repository, merged *object.Commit, recordedBase, head plumbing.Hash) (*object.Commit, error) {
	switch {
	case merged.Hash == head:
		return repo.CommitObject(recordedBase)
	case len(merged.ParentHashes) == 0:
		return nil, ErrRootCommit
	case len(merged.ParentHashes) > 1:
		return repo.CommitObject(merged.ParentHashes[0])
	}
	own, err := commitRange(repo, recordedBase, head)
	if err != nil {
		return nil, err
	}
	at := merged
	for i, c := range own {
		if !isCopyOf(at, c) {
			if i == 0 {
				break
			}
			// Some of it is a rebase, so taking it for a squash would undo only its last commit.
			return nil, ErrMergeNotRecorded
		}
		if len(at.ParentHashes) != 1 {
			return nil, ErrMergeNotRecorded
		}
		if at, err = repo.CommitObject(at.ParentHashes[0]); err != nil {
			return nil, err
		}
	}
	if at != merged {
		return at, nil
	}
	return repo.CommitObject(merged.ParentHashes[0])
}

// isCopyOf reports whether a rebase may have made at from c: it keeps the author, the author's date and the message.
func isCopyOf(at, c *object.Commit) bool {
	return at.Message == c.Message && at.Author.Name == c.Author.Name && at.Author.Email == c.Author.Email &&
		at.Author.When.Unix() == c.Author.When.Unix()
}

// RevertOfCommit undoes sha on target, which must hold it.
func (s *CodeService) RevertOfCommit(ctx context.Context, v RefView, sha, target string) (*Change, error) {
	repo, c, tip, err := s.changeSides(ctx, v, sha, target)
	if err != nil {
		return nil, err
	}
	if held, err := isAncestor(repo, c, tip); err != nil {
		return nil, err
	} else if !held {
		return nil, ErrNotOnBranch
	}
	parent, err := firstParent(repo, c)
	if err != nil {
		return nil, err
	}
	out := revertOf(c, parent)
	out.Target, out.tip = target, tip.Hash
	return out, nil
}

func revertOf(c, parent *object.Commit) *Change {
	out := &Change{Merge: len(c.ParentHashes) > 1, from: c, to: parent}
	out.nameRevert(c)
	return out
}

// PickOf brings sha to target, which must not hold it yet.
func (s *CodeService) PickOf(ctx context.Context, v RefView, sha, target string) (*Change, error) {
	repo, c, tip, err := s.changeSides(ctx, v, sha, target)
	if err != nil {
		return nil, err
	}
	if held, err := isAncestor(repo, c, tip); err != nil {
		return nil, err
	} else if held {
		return nil, ErrOnBranch
	}
	parent, err := firstParent(repo, c)
	if err != nil {
		return nil, err
	}
	out := pickOf(c, parent)
	out.Target, out.tip = target, tip.Hash
	return out, nil
}

func pickOf(c, parent *object.Commit) *Change {
	return &Change{
		Merge: len(c.ParentHashes) > 1, from: parent, to: c, picked: c,
		Title: changeSubject(c), Body: "Cherry-picks commit " + c.Hash.String(),
		message: withTrailer(c.Message, "(cherry picked from commit "+c.Hash.String()+")"),
	}
}

// DescribeChange is a revert or a cherry-pick of sha with no target yet: enough to offer it, not to apply it.
func (s *CodeService) DescribeChange(ctx context.Context, v RefView, sha string, pick bool) (*Change, error) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return nil, err
	}
	c, err := v.commitAt(ctx, repo, sha)
	if err != nil {
		return nil, err
	}
	parent, err := firstParent(repo, c)
	if err != nil {
		return nil, err
	}
	if pick {
		return pickOf(c, parent), nil
	}
	return revertOf(c, parent), nil
}

// Commit is the commit a revert undoes or a pick copies, and Parent the one it is compared with.
func (c *Change) Commit() *object.Commit {
	if c.Pick() {
		return c.to
	}
	return c.from
}

func (c *Change) Parent() *object.Commit {
	if c.Pick() {
		return c.from
	}
	return c.to
}

// GitCommand does the same in a clone.
func (c *Change) GitCommand() string {
	commit, parent := c.Commit(), c.Parent()
	sha := commit.Hash.String()[:12]
	command := "git revert "
	if c.Pick() {
		command = "git cherry-pick -x "
	}
	switch {
	case len(commit.ParentHashes) == 0 || commit.ParentHashes[0] != parent.Hash:
		// Several commits at once: git revert refuses a range with a merge commit in it.
		return "git diff --binary " + sha + " " + parent.Hash.String()[:12] + " | git apply --3way"
	case len(commit.ParentHashes) > 1:
		return command + "-m 1 " + sha
	}
	return command + sha
}

func (s *CodeService) changeSides(ctx context.Context, v RefView, sha, target string) (repo *gogit.Repository, c, tip *object.Commit, err error) {
	if repo, err = s.openView(ctx, v); err != nil {
		return nil, nil, nil, err
	}
	if c, err = v.commitAt(ctx, repo, sha); err != nil {
		return nil, nil, nil, err
	}
	tip, err = branchCommit(repo, target)
	return repo, c, tip, err
}

// branchCommit answers ErrRefNotFound for a branch the view hides too.
func branchCommit(repo *gogit.Repository, branch string) (*object.Commit, error) {
	ref, err := repo.Reference(plumbing.NewBranchReferenceName(branch), true)
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return nil, fmt.Errorf("%w: %s", ErrRefNotFound, branch)
	}
	if err != nil {
		return nil, err
	}
	return repo.CommitObject(ref.Hash())
}

func firstParent(repo *gogit.Repository, c *object.Commit) (*object.Commit, error) {
	if len(c.ParentHashes) == 0 {
		return nil, ErrRootCommit
	}
	return repo.CommitObject(c.ParentHashes[0])
}

func (c *Change) nameRevert(reverted *object.Commit) {
	c.Title = revertTitle(changeSubject(reverted))
	c.Body = "Reverts commit " + reverted.Hash.String()
	c.message = fmt.Sprintf("%s\n\nThis reverts commit %s.\n", c.Title, reverted.Hash)
}

func changeSubject(c *object.Commit) string {
	subject, _, _ := strings.Cut(strings.TrimSpace(c.Message), "\n")
	return shorten(cmp.Or(strings.TrimSpace(subject), c.Hash.String()[:7]), MaxTitleLen)
}

func shorten(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	return clip(s, limit-len("…")) + "…"
}

// revertTitle cuts the title inside the quotes: ParseClosingRefs finds what it must skip by the closing one.
func revertTitle(title string) string {
	format := func(word, title string) string {
		return word + ` "` + shorten(title, MaxTitleLen-len(word)-3) + `"`
	}
	if inner, ok := strings.CutPrefix(title, `Revert "`); ok && strings.HasSuffix(inner, `"`) {
		return format("Reapply", strings.TrimSuffix(inner, `"`))
	}
	return format("Revert", title)
}

// ApplyChange writes c as one commit on a new branch from the tip of its target. author is credited with a revert. A
// conflict is a *ConflictError; no refusal leaves a branch.
func (s *CodeService) ApplyChange(ctx context.Context, v RefView, c *Change, newBranch string, author GitAuthor, checks ...RefCheck) (RefUpdate, error) {
	scratch, err := s.openScratch(ctx, v)
	if err != nil {
		return RefUpdate{}, err
	}
	tip, err := scratch.CommitObject(c.tip)
	if err != nil {
		return RefUpdate{}, err
	}
	tree, err := changedTree(ctx, scratch, c.from, tip, c.to)
	if err != nil {
		return RefUpdate{}, err
	}
	if tree == tip.TreeHash {
		if c.Pick() {
			return RefUpdate{}, ErrNothingToApply
		}
		return RefUpdate{}, ErrNothingToRevert
	}
	commit := &object.Commit{
		Author: author.signature(time.Now()), Message: c.message, TreeHash: tree, ParentHashes: []plumbing.Hash{tip.Hash},
	}
	store := s.commits.store
	if c.Pick() {
		commit.Author = c.picked.Author
		// Signing the copy of an unverified commit would carry it past a rule that requires signed commits.
		if s.verifySignatures(ctx, []*object.Commit{c.picked})[c.picked.Hash].Status != SignatureVerified {
			store = s.commits.storeUnsigned
		}
	}
	hash, err := store(ctx, scratch.Storer, commit)
	if err != nil {
		return RefUpdate{}, err
	}
	if err := scratch.Storer.(transactional.Storage).Commit(); err != nil {
		return RefUpdate{}, fmt.Errorf("store the change: %w", err)
	}
	repo, err := s.openView(ctx, v)
	if err != nil {
		return RefUpdate{}, err
	}
	if c.Pick() {
		v.picked = c.picked.Hash
	}
	return s.newBranchAt(ctx, v, repo, newBranch, hash, checks...)
}

// changedTree is tip's tree with the change between from and to applied. Files both sides changed are merged line by line.
func changedTree(ctx context.Context, repo *gogit.Repository, from, tip, to *object.Commit) (plumbing.Hash, error) {
	tree, err := mergeTrees(ctx, repo, from, tip, to)
	var all *ConflictError
	if !errors.As(err, &all) {
		return tree, err
	}
	conflicts, err := conflictsBetween(ctx, repo, from, tip, to)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	if conflicts.Unresolvable.Cause != "" {
		return plumbing.ZeroHash, all
	}
	var left []string
	var settled []ConflictResolution
	for _, f := range conflicts.Files {
		if auto := automaticResolution(f); f.MergedAutomatically && len(auto.Content) <= maxResolvableBytes {
			settled = append(settled, auto)
		} else {
			left = append(left, f.Path)
		}
	}
	if len(left) > 0 {
		return plumbing.ZeroHash, &ConflictError{Paths: left}
	}
	tree, err = resolvedTree(ctx, repo, from, tip, to, conflicts.Files, settled)
	var clash *pathClashError
	if errors.As(err, &clash) {
		return plumbing.ZeroHash, &ConflictError{Paths: slices.Clone(clash.paths)}
	}
	return tree, err
}

func (s *CodeService) newBranchAt(ctx context.Context, v RefView, repo *gogit.Repository, name string, at plumbing.Hash, checks ...RefCheck) (RefUpdate, error) {
	ref := plumbing.NewBranchReferenceName(name)
	var refused error
	err := s.moveRef(ctx, v, repo, ref, at, func() error {
		if refused = runChecks(repo, plumbing.ZeroHash, at, checks); refused != nil {
			return refused
		}
		return gitref.Move(repo.Storer, ref, plumbing.ZeroHash, at)
	})
	if refused != nil {
		return RefUpdate{}, refused
	}
	if err != nil {
		// Move reports a branch that already exists as ErrMoved.
		if errors.Is(err, gitref.ErrMoved) {
			return RefUpdate{}, fmt.Errorf("%w: %s", ErrBranchExists, name)
		}
		return RefUpdate{}, fmt.Errorf("create branch: %w", err)
	}
	return RefUpdate{Branch: name, New: at}, nil
}
