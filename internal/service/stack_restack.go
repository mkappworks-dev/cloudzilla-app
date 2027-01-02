package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

var (
	// ErrStackUpToDate refuses a restack that would change nothing.
	ErrStackUpToDate = errors.New("this pull request is already up to date with the one below it")
	// ErrStackBottom refuses to rewrite the Bottom of the stack, whose base is no pull request's branch.
	ErrStackBottom = errors.New("the bottom of a stack can't be restacked; update its branch instead")
)

// RestackRefusedError is a restack the server can't do, which its author must do locally.
type RestackRefusedError struct {
	Reason string
}

func (e *RestackRefusedError) Error() string { return "can't restack: " + e.Reason }

// OutOfDate reports whether member i of st lacks commits of the branch below it. The Bottom is never out of date.
func (s *StackService) OutOfDate(ctx context.Context, repo *model.Repository, st *model.Stack, i int) (bool, error) {
	if i == 0 || s.code == nil {
		return false, nil
	}
	has, err := s.code.Contains(ctx, FullView(repo), st.Members[i].HeadBranch, st.Members[i-1].HeadBranch)
	return !has, err
}

// Restack brings one pull request onto the current tip of its base branch and then restacks every member above it, as
// far as it can.
func (s *StackService) Restack(ctx context.Context, repo *model.Repository, actor CloseActor, number int) error {
	pr, err := s.pulls.GetByNumber(ctx, repo.ID, number)
	if err != nil {
		return err
	}
	var above []model.PullRequest
	bottom := true
	if pr.StackID != nil {
		st, err := s.stacks.Get(ctx, *pr.StackID)
		if err != nil {
			return err
		}
		i := st.Index(pr.ID)
		bottom = i == 0
		above = st.Members[i+1:]
	}
	switch {
	case pr.State != model.PRStateOpen || pr.StackID == nil && !pr.NeedsRestack:
		return ErrNotStacked
	case bottom && !pr.NeedsRestack:
		return ErrStackBottom
	}
	tip := s.branchTip(ctx, repo, pr.BaseBranch)
	if tip.IsZero() {
		return &RestackRefusedError{Reason: "its base branch " + pr.BaseBranch + " no longer exists"}
	}
	res, err := s.restackOne(ctx, repo, actor, pr, tip, tip, bottom, nil)
	if err != nil {
		return err
	}
	if res.Old == res.New && !pr.NeedsRestack {
		return ErrStackUpToDate
	}
	s.cascade(ctx, repo, actor, above, res.Old, res.New, false)
	return nil
}

// RestackRetry is what restacking a pull request that needs it would meet now.
type RestackRetry struct {
	// From is the commit its own commits start after, and Head its branch. Both are empty when a branch is gone.
	From, Head string
	// Fails means the commits themselves are in the way. A branch rule or a read-only repository isn't tried.
	Fails bool
}

func (s *StackService) RetryRestack(ctx context.Context, repo *model.Repository, pr *model.PullRequest) (RestackRetry, error) {
	tip, head := s.branchTip(ctx, repo, pr.BaseBranch), s.branchTip(ctx, repo, pr.HeadBranch)
	if tip.IsZero() || head.IsZero() {
		return RestackRetry{}, nil
	}
	from, err := s.code.TryRestack(ctx, FullView(repo), plumbing.NewHash(pr.StackBaseSHA), tip, head)
	var conflict *ConflictError
	fails := errors.As(err, &conflict) || errors.Is(err, ErrRebaseMergeCommit)
	if err != nil && !fails {
		return RestackRetry{}, err
	}
	return RestackRetry{From: from.String(), Head: head.String(), Fails: fails}, nil
}

func (s *StackService) branchTip(ctx context.Context, repo *model.Repository, branch string) plumbing.Hash {
	return plumbing.NewHash(s.code.RefHash(ctx, FullView(repo), plumbing.NewBranchReferenceName(branch)))
}

// cascade restacks members in order onto tip, whose branch was at parent before, stopping at the first that can't be:
// what is above it still sits on it. orphaned marks the first member's Parent as gone, so that member is a Bottom.
func (s *StackService) cascade(ctx context.Context, repo *model.Repository, actor CloseActor, members []model.PullRequest, parent, tip plumbing.Hash, orphaned bool) {
	for i := range members {
		res, err := s.restackOne(ctx, repo, actor, &members[i], parent, tip, orphaned && i == 0, nil)
		if err != nil {
			var refused *RestackRefusedError
			if !errors.As(err, &refused) && !errors.Is(err, ErrRefMoved) {
				slog.Error("stack: restack failed", "repo_id", repo.ID, "pull_id", members[i].ID, "error", err)
			}
			return
		}
		parent, tip = res.Old, res.New
	}
}

// restackOne replays pr's own commits onto tip and records the outcome. parent is where its Parent's branch was before.
// Old equals New in the result when pr already sat on tip. resolver, when there is one, settles conflicts.
func (s *StackService) restackOne(ctx context.Context, repo *model.Repository, actor CloseActor, pr *model.PullRequest, parent, tip plumbing.Hash, bottom bool, resolver *restackResolver) (Restack, error) {
	owner, name := repo.OwnerName, repo.Name
	head := s.branchTip(ctx, repo, pr.HeadBranch)
	recorded := plumbing.NewHash(pr.StackBaseSHA)
	if head.IsZero() {
		return Restack{}, s.refuse(ctx, repo, actor, pr, pr.StackBaseSHA, "its branch no longer exists")
	}
	if resolver != nil && head != resolver.pins.Head {
		return Restack{}, ErrRefMoved
	}
	boundary, err := s.code.StackBoundary(ctx, FullViewOf(owner, name), pr.StackBaseSHA, parent.String(), head.String())
	if err != nil {
		return Restack{}, err
	}
	baseSHA := tip.String()
	if bottom {
		baseSHA = ""
	}
	if boundary == tip {
		return Restack{RefUpdate: RefUpdate{Branch: pr.HeadBranch, Old: head, New: head}}, s.stacks.SetRestacked(ctx, pr.ID, baseSHA)
	}
	if err := CheckContentWritable(repo); err != nil {
		return Restack{}, s.refuse(ctx, repo, actor, pr, boundary.String(), "the repository is read-only")
	}
	if pr.HeadBranch == repo.DefaultBranch {
		return Restack{}, s.refuse(ctx, repo, actor, pr, boundary.String(), "its branch is the default branch")
	}
	reason, err := s.protections.RewriteRefusal(ctx, repo, actor.UserID, pr.HeadBranch, boundary.String(), head.String(), tip.String())
	if err != nil {
		return Restack{}, err
	}
	if reason != "" {
		return Restack{}, s.refuse(ctx, repo, actor, pr, boundary.String(), reason)
	}

	res, err := s.code.restackBranch(ctx, FullView(repo), pr.HeadBranch, recorded, parent, tip, head, resolver)
	var conflict *ConflictError
	switch {
	case errors.As(err, &conflict):
		return res, s.refuse(ctx, repo, actor, pr, boundary.String(), "conflict in "+conflict.Paths[0])
	case errors.Is(err, ErrRebaseMergeCommit):
		return res, s.refuse(ctx, repo, actor, pr, boundary.String(), "it contains a merge commit")
	case isPublishRefusal(err):
		return res, s.refuse(ctx, repo, actor, pr, boundary.String(), "it would show commits of the private branch below it")
	case errors.Is(err, ErrRefMoved) && bottom && resolver == nil:
		// Its Parent is gone, so nothing would show it as out of date.
		return res, s.refuse(ctx, repo, actor, pr, boundary.String(), "its branch was pushed to meanwhile")
	case err != nil:
		return res, err
	}

	if err := s.pulls.UpdateHeadSHAByBranch(ctx, repo.ID, pr.HeadBranch, res.New.String()); err != nil {
		slog.Warn("stack: recording a restacked head failed", "pull_id", pr.ID, "error", err)
	}
	pr.HeadSHA = res.New.String()
	kept := false
	if res.SameDiff {
		if err := s.reviews.MoveCommit(ctx, pr.ID, res.Old.String(), res.New.String(), tip.String()); err != nil {
			slog.Warn("stack: moving reviews to the restacked head failed; they read as stale", "pull_id", pr.ID, "error", err)
		} else {
			kept = true
		}
	}
	if err := s.stacks.SetRestacked(ctx, pr.ID, baseSHA); err != nil {
		return res, err
	}
	s.record(ctx, repo, pr, actor, model.PullEventRestacked, model.StackEventDetail{
		From: res.Old.String(), To: res.New.String(), Onto: pr.BaseBranch, Commits: res.Commits, Resolved: res.Resolved, ApprovalsKept: kept,
	}, map[string]any{"before": res.Old.String(), "after": res.New.String()})
	if s.push != nil {
		s.push.AfterWebCommit(ctx, repo, actor, res.RefUpdate)
	}
	return res, nil
}

// refuse marks pr Needs restack and returns the *RestackRefusedError, or the error that kept it from being marked.
func (s *StackService) refuse(ctx context.Context, repo *model.Repository, actor CloseActor, pr *model.PullRequest, baseSHA, reason string) error {
	if err := s.stacks.SetNeedsRestack(ctx, pr.ID, baseSHA, reason); err != nil {
		return err
	}
	if !pr.NeedsRestack || pr.RestackReason != reason {
		s.record(ctx, repo, pr, actor, model.PullEventNeedsRestack,
			model.StackEventDetail{Onto: pr.BaseBranch, Reason: reason}, map[string]any{"reason": reason})
	}
	return &RestackRefusedError{Reason: reason}
}

// Landed takes the merged members 0..n of st out of it, moves the next one's base to base, where they landed, and
// restacks what is above onto tip, the commit base now points at. head is member n's.
func (s *StackService) Landed(ctx context.Context, repo *model.Repository, actor CloseActor, st *model.Stack, n int, base string, head, tip plumbing.Hash) error {
	ids := make([]int64, n+1)
	for i := range ids {
		ids[i] = st.Members[i].ID
	}
	return s.leave(ctx, repo, actor, st, ids, n, base, head, tip, true, "")
}

// Closed takes a closed pull request out of its Stack. Its Child moves to its base and is restacked without its commits,
// unless actor, whom mayPush describes, may not write branches: closing takes less than that.
func (s *StackService) Closed(ctx context.Context, repo *model.Repository, actor CloseActor, mayPush bool, pr *model.PullRequest) error {
	refusal := ""
	if !mayPush {
		refusal = "was closed without permission to push"
	}
	return s.takeOut(ctx, repo, actor, pr, refusal)
}

// Deleting is Closed for a pull request that is about to be deleted, which a read-only repository allows.
func (s *StackService) Deleting(ctx context.Context, repo *model.Repository, actor CloseActor, pr *model.PullRequest) error {
	refusal := ""
	if CheckContentWritable(repo) != nil {
		refusal = "was deleted while the repository was read-only"
	}
	return s.takeOut(ctx, repo, actor, pr, refusal)
}

func (s *StackService) takeOut(ctx context.Context, repo *model.Repository, actor CloseActor, pr *model.PullRequest, refusal string) error {
	if pr.StackID == nil {
		return nil
	}
	st, err := s.stacks.Get(ctx, *pr.StackID)
	if err != nil {
		return err
	}
	i := st.Index(pr.ID)
	if i < 0 {
		return ErrStackChanged
	}
	var head, tip plumbing.Hash
	if s.code != nil {
		head, tip = s.branchTip(ctx, repo, pr.HeadBranch), s.branchTip(ctx, repo, pr.BaseBranch)
	}
	if err := s.leave(ctx, repo, actor, st, []int64{pr.ID}, i, pr.BaseBranch, head, tip, false, refusal); err != nil {
		return err
	}
	s.record(ctx, repo, pr, actor, model.PullEventUnstacked, model.StackEventDetail{}, nil)
	return nil
}

// leave removes ids, the last of which is member n, and moves member n+1 onto base. head is where member n's branch
// is, tip where base is. A refusal says why the member above may not be rewritten, and is empty when it may.
func (s *StackService) leave(ctx context.Context, repo *model.Repository, actor CloseActor, st *model.Stack, ids []int64, n int, base string, head, tip plumbing.Hash, merged bool, refusal string) error {
	above := st.Members[n+1:]
	var childID int64
	if len(above) > 0 {
		childID = above[0].ID
	}
	dissolved, err := s.stacks.Leave(ctx, st.ID, ids, childID, base)
	if err != nil {
		return err
	}
	if len(above) > 0 {
		child := &above[0]
		from := child.BaseBranch
		child.BaseBranch = base
		s.record(ctx, repo, child, actor, model.PullEventBaseChanged, model.StackEventDetail{
			Parent: namedOn(child, &st.Members[n]), ParentMerged: merged, From: from, To: base,
		}, map[string]any{"before": from, "after": base})
	}
	if dissolved {
		for i := range st.Members {
			if m := &st.Members[i]; !slices.Contains(ids, m.ID) {
				s.record(ctx, repo, m, actor, model.PullEventUnstacked, model.StackEventDetail{}, nil)
			}
		}
	}
	if len(above) == 0 || s.code == nil {
		return nil
	}
	if head.IsZero() {
		head = plumbing.NewHash(above[0].StackBaseSHA)
	}
	if head.IsZero() || tip.IsZero() {
		slog.Warn("stack: a branch is gone; the pull request above was moved but not restacked",
			"repo_id", repo.ID, "pull_id", above[0].ID, "base", base)
		return nil
	}
	if refusal != "" {
		closed := "the pull request below it"
		if number := namedOn(&above[0], &st.Members[n]); number != 0 {
			closed = fmt.Sprintf("#%d", number)
		}
		err := s.refuse(ctx, repo, actor, &above[0], above[0].StackBaseSHA, closed+" "+refusal)
		var refused *RestackRefusedError
		if errors.As(err, &refused) {
			return nil
		}
		return err
	}
	s.cascade(ctx, repo, actor, above, head, tip, merged || n == 0)
	return nil
}

// HeadPushed brings the record of a pull request up to date after a push to branch, its head: one its author restacked
// locally no longer needs a restack.
func (s *StackService) HeadPushed(ctx context.Context, repo *model.Repository, branch string) error {
	pulls, err := s.pulls.ListOpenByHeadBranch(ctx, repo.ID, branch)
	if err != nil {
		return err
	}
	for _, p := range pulls {
		pr, err := s.pulls.GetByID(ctx, p.ID)
		if err != nil {
			return err
		}
		bottom := pr.StackPosition <= 1
		if pr.StackBaseSHA == "" && !pr.NeedsRestack {
			continue
		}
		// Read once: a push can move the base between two reads, and a read during the move finds no commit.
		tip := s.branchTip(ctx, repo, pr.BaseBranch)
		if tip.IsZero() {
			return fmt.Errorf("base branch %q of pull request %d has no commit", pr.BaseBranch, pr.ID)
		}
		on, err := s.code.Contains(ctx, FullView(repo), pr.HeadBranch, tip.String())
		if err != nil {
			return err
		}
		if !on && bottom && pr.StackBaseSHA == "" {
			on = true
		} else if !on && bottom {
			// The base may have moved on since the author fetched it: dropping the old Parent's commits is enough.
			old, err := s.code.Contains(ctx, FullView(repo), pr.HeadBranch, pr.StackBaseSHA)
			if err != nil {
				return err
			}
			on = !old
		}
		if !on {
			continue
		}
		base := ""
		if !bottom {
			base = tip.String()
		}
		if err := s.stacks.SetRestacked(ctx, pr.ID, base); err != nil {
			return err
		}
	}
	return nil
}

// IsMemberBase reports whether branch is the base of an open pull request in a Stack, which deleting it would strand.
func (s *StackService) IsMemberBase(ctx context.Context, repoID int64, branch string) (bool, error) {
	return s.stacks.HasMemberOn(ctx, repoID, branch)
}

// LandedOn records base as the branch a member above the Bottom merged into.
func (s *StackService) LandedOn(ctx context.Context, pullID int64, base string) error {
	return s.stacks.SetBase(ctx, pullID, base)
}

// resolvable checks that userID may have the server restack pr with their answers, and returns the commits to pin.
// members is its Stack, or nil.
func (s *StackService) resolvable(ctx context.Context, repo *model.Repository, userID int64, pr *model.PullRequest, members []model.PullRequest) (RestackPins, error) {
	var none RestackPins
	if pr.State != model.PRStateOpen || !pr.NeedsRestack || pr.CrossRepo {
		return none, ErrNoRestackNeeded
	}
	for _, m := range members {
		if m.ID == pr.ID {
			break
		}
		if m.NeedsRestack {
			name := "a pull request below it"
			if sees, err := s.access.SeesPull(ctx, &m, &userID); err != nil {
				return none, err
			} else if sees {
				name = fmt.Sprintf("#%d", m.Number)
			}
			return none, &RestackRefusedError{Reason: "resolve " + name + " first, which also needs a restack"}
		}
	}
	tip, head := s.branchTip(ctx, repo, pr.BaseBranch), s.branchTip(ctx, repo, pr.HeadBranch)
	switch {
	case tip.IsZero():
		return none, &RestackRefusedError{Reason: "its base branch " + pr.BaseBranch + " no longer exists"}
	case head.IsZero():
		return none, &RestackRefusedError{Reason: "its branch no longer exists"}
	case pr.HeadBranch == repo.DefaultBranch:
		return none, &RestackRefusedError{Reason: "its branch is the default branch"}
	}
	if err := CheckContentWritable(repo); err != nil {
		return none, &RestackRefusedError{Reason: "the repository is read-only"}
	}
	from, err := s.code.StackBoundary(ctx, FullView(repo), pr.StackBaseSHA, tip.String(), head.String())
	if err != nil {
		return none, err
	}
	reason, err := s.protections.RewriteRefusal(ctx, repo, userID, pr.HeadBranch, from.String(), head.String(), tip.String())
	if err != nil {
		return none, err
	}
	if reason != "" {
		return none, &RestackRefusedError{Reason: reason}
	}
	return RestackPins{Base: tip, From: from, Head: head}, nil
}

func (s *StackService) membersOf(ctx context.Context, pr *model.PullRequest) ([]model.PullRequest, error) {
	if pr.StackID == nil {
		return nil, nil
	}
	st, err := s.stacks.Get(ctx, *pr.StackID)
	if err != nil {
		return nil, err
	}
	return st.Members, nil
}

// PreviewResolve replays pr with answers and moves nothing. Without answers it pins the branches as they are now;
// otherwise ErrRefMoved says one has left its pin.
func (s *StackService) PreviewResolve(ctx context.Context, repo *model.Repository, userID int64, pr *model.PullRequest, answers *RestackAnswers) (RestackPreview, error) {
	members, err := s.membersOf(ctx, pr)
	if err != nil {
		return RestackPreview{}, err
	}
	pins, err := s.resolvable(ctx, repo, userID, pr, members)
	if err != nil {
		return RestackPreview{}, err
	}
	if answers == nil {
		answers = &RestackAnswers{Pins: pins}
	}
	if answers.Pins != pins {
		return RestackPreview{}, ErrRefMoved
	}
	resolver, err := newRestackResolver(pins, *answers)
	if err != nil {
		return RestackPreview{}, err
	}
	preview, err := s.code.previewRestack(ctx, FullView(repo), resolver)
	if errors.Is(err, ErrRebaseMergeCommit) {
		err = &RestackRefusedError{Reason: "it contains a merge commit"}
	}
	return preview, err
}

// ResolveRestack restacks pr with answers to every conflict, then the members above it as Restack does. Nothing moves
// on an error.
func (s *StackService) ResolveRestack(ctx context.Context, repo *model.Repository, actor CloseActor, pr *model.PullRequest, answers RestackAnswers) (Restack, error) {
	members, err := s.membersOf(ctx, pr)
	if err != nil {
		return Restack{}, err
	}
	pins, err := s.resolvable(ctx, repo, actor.UserID, pr, members)
	if err != nil {
		return Restack{}, err
	}
	if answers.Pins != pins {
		return Restack{}, ErrRefMoved
	}
	resolver, err := newRestackResolver(pins, answers)
	if err != nil {
		return Restack{}, err
	}
	i := slices.IndexFunc(members, func(m model.PullRequest) bool { return m.ID == pr.ID })
	res, err := s.restackOne(ctx, repo, actor, pr, pins.Base, pins.Base, i <= 0, resolver)
	if err != nil {
		return res, err
	}
	s.cascade(ctx, repo, actor, members[i+1:], res.Old, res.New, false)
	return res, nil
}
