package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/mkappworks-dev/cloudzilla-app/internal/gittransport"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// PullDeletion is what somebody reads before they delete a pull request.
type PullDeletion struct {
	Merged bool
	Base   string
	// HeadExists is false for a branch that is gone, or in a repository that is.
	HeadExists bool
	// Above is the member of its Stack that moves to Base, or 0.
	Above int
	// ReadOnly keeps the branch of Above from being rewritten.
	ReadOnly bool
}

func (s *DeletionService) PullDetails(ctx context.Context, repo *model.Repository, pr *model.PullRequest) (*PullDeletion, error) {
	d := &PullDeletion{Merged: pr.State == model.PRStateMerged, Base: pr.BaseBranch, ReadOnly: CheckContentWritable(repo) != nil}
	head := FullView(repo)
	if pr.CrossRepo {
		owner, name, _ := strings.Cut(pr.HeadRepo, "/")
		head = FullViewOf(owner, name)
	}
	d.HeadExists = s.code.RefHash(ctx, head, plumbing.NewBranchReferenceName(pr.HeadBranch)) != ""
	st, err := s.stacks.ForPull(ctx, repo.ID, pr.Number)
	if errors.Is(err, ErrNotStacked) {
		return d, nil
	}
	if err != nil {
		return nil, err
	}
	if i := st.Index(pr.ID); i >= 0 && i+1 < len(st.Members) {
		d.Above = st.Members[i+1].Number
	}
	return d, nil
}

type PullsDeletion struct {
	Merged   int
	Above    []int
	ReadOnly bool
}

func (s *DeletionService) PullsDetails(ctx context.Context, repo *model.Repository, items []model.DeletableConversation) (*PullsDeletion, error) {
	ids := make([]int64, len(items))
	for i, item := range items {
		ids[i] = item.ID
	}
	merged, above, err := s.deletions.PullsLeft(ctx, repo.ID, ids)
	if err != nil {
		return nil, err
	}
	return &PullsDeletion{Merged: merged, Above: above, ReadOnly: CheckContentWritable(repo) != nil}, nil
}

func (s *DeletionService) purgePull(ctx context.Context, repo *model.Repository, actor CloseActor, number int) (item *model.DeletableConversation, left model.DeletionCleanup, err error) {
	pr, err := s.pulls.GetByNumber(ctx, repo.ID, number)
	if err != nil {
		return nil, left, err
	}
	// The ref of an entry is named after its top pull request, which need not be this one.
	if s.queue != nil {
		if err := s.queue.Deleting(ctx, repo, pr.ID); err != nil {
			return nil, left, fmt.Errorf("leave the merge queue: %w", err)
		}
	}
	// Before the lock below, which the restack of the member above takes itself.
	if err := s.stacks.Deleting(ctx, repo, actor, pr); err != nil {
		return nil, left, fmt.Errorf("leave the stack: %w", err)
	}
	// A merge that is moving its base finishes first.
	err = s.refs.whileRefsStay(repo.ID, func() error {
		item, left, err = s.deletions.Purge(ctx, repo.ID, model.ThreadKindPull, number, actor.UserID)
		return err
	})
	return item, left, err
}

// cleanUpPull forgets the commits that nothing but the deleted pull request reached. The ref goes last, so that a repeated
// run finds the same commits.
func (s *DeletionService) cleanUpPull(ctx context.Context, left model.DeletionCleanup) error {
	repo, err := s.repos.GetByID(ctx, left.RepoID)
	if err != nil {
		return err
	}
	git, err := s.code.openRepo(ctx, repo.OwnerName, repo.Name)
	if errors.Is(err, gogit.ErrRepositoryNotExists) {
		return nil
	}
	if err != nil {
		return err
	}
	name := PullHeadRef(left.Number)
	tips := make([]plumbing.Hash, 0, len(left.Commits)+1)
	for _, sha := range left.Commits {
		tips = append(tips, plumbing.NewHash(sha))
	}
	for _, n := range []plumbing.ReferenceName{name, QueueRef(left.Number)} {
		ref, err := git.Reference(n, true)
		switch {
		case err == nil:
			tips = append(tips, ref.Hash())
		case !errors.Is(err, plumbing.ErrReferenceNotFound):
			return err
		}
	}
	commits, blobs, err := s.refs.unheld(ctx, repo, git, tips)
	if err != nil {
		return err
	}
	if len(commits) > 0 {
		if err := s.deletions.ForgetCommits(ctx, repo.ID, commits, blobs); err != nil {
			return err
		}
		s.symbols.Reread(repo.ID)
	}
	if err := git.Storer.RemoveReference(QueueRef(left.Number)); err != nil {
		return err
	}
	return git.Storer.RemoveReference(name)
}

// unheld returns the commits tips reach that no branch, tag or pull request holds, whoever may see it, and the files they
// brought that no branch or tag has now: a squash leaves the same files on its base.
func (s *RefAccessService) unheld(ctx context.Context, repo *model.Repository, git *gogit.Repository, tips []plumbing.Hash) (commits []string, blobs [][]byte, err error) {
	added, unread, err := gittransport.AddedCommits(git.Storer, tips)
	if err != nil {
		return nil, nil, err
	}
	for tip, err := range unread {
		slog.Warn("deletion: the history of a commit can't be read", "repo_id", repo.ID, "sha", tip, "error", err)
	}
	lists, err := s.lists.IDsByRepo(ctx, repo.ID)
	if err != nil {
		return nil, nil, err
	}
	held := RefView{repo: repo, limits: &refLimits{svc: s, lists: lists, unqueued: true}}.commitCheck(ctx, git)
	lost := map[plumbing.Hash]bool{}
	for _, c := range added {
		if ok, err := held(c.Hash); err != nil {
			return nil, nil, err
		} else if ok {
			continue
		}
		commits = append(commits, c.Hash.String())
		files, err := filesBrought(ctx, git, c)
		if err != nil {
			return nil, nil, fmt.Errorf("files of %s: %w", c.Hash, err)
		}
		for _, f := range files {
			lost[f] = true
		}
	}
	if len(lost) == 0 {
		return commits, nil, nil
	}
	if err := keepCurrentFiles(ctx, git, lost); err != nil {
		return nil, nil, fmt.Errorf("files on branches and tags: %w", err)
	}
	for f := range lost {
		blobs = append(blobs, f[:])
	}
	return commits, blobs, nil
}

func keepCurrentFiles(ctx context.Context, git *gogit.Repository, lost map[plumbing.Hash]bool) error {
	refs, err := git.References()
	if err != nil {
		return err
	}
	defer refs.Close()
	seen := map[plumbing.Hash]bool{}
	return refs.ForEach(func(ref *plumbing.Reference) error {
		if ref.Type() != plumbing.HashReference || !ref.Name().IsBranch() && !ref.Name().IsTag() {
			return nil
		}
		tip, ok := peelToCommit(git.Storer, ref.Hash())
		if !ok {
			// A tag may name something that isn't a commit.
			return nil
		}
		c, err := git.CommitObject(tip)
		if err != nil {
			return err
		}
		return dropFilesIn(ctx, git, c.TreeHash, seen, lost)
	})
}

func dropFilesIn(ctx context.Context, git *gogit.Repository, tree plumbing.Hash, seen, lost map[plumbing.Hash]bool) error {
	for todo := []plumbing.Hash{tree}; len(todo) > 0 && len(lost) > 0; {
		h := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if seen[h] {
			continue
		}
		seen[h] = true
		if err := ctx.Err(); err != nil {
			return err
		}
		t, err := git.TreeObject(h)
		if err != nil {
			return err
		}
		for _, e := range t.Entries {
			if e.Mode == filemode.Dir {
				todo = append(todo, e.Hash)
			} else {
				delete(lost, e.Hash)
			}
		}
	}
	return ctx.Err()
}

func filesBrought(ctx context.Context, git *gogit.Repository, c *object.Commit) ([]plumbing.Hash, error) {
	var before plumbing.Hash
	if c.NumParents() > 0 {
		parent, err := c.Parent(0)
		if err != nil {
			return nil, err
		}
		before = parent.TreeHash
	}
	var files []plumbing.Hash
	type pair struct{ before, after plumbing.Hash }
	seen := map[pair]bool{}
	err := newWalkBudget(ctx, git.Storer).walkChanges(before, c.TreeHash, func(old, now object.TreeEntry) (bool, error) {
		if now.Mode != filemode.Dir && !now.Hash.IsZero() {
			files = append(files, now.Hash)
		}
		at := pair{subtreeHash(old), subtreeHash(now)}
		done := seen[at]
		seen[at] = true
		return !done, nil
	})
	return files, err
}
