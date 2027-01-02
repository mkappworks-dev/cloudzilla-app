package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func needsRestackMessage(pr *model.PullRequest) string {
	return "needs a restack before it can merge: " + pr.RestackReason
}

// stackMember is one pull request a stack merge will land. pr is a copy based on the branch the Stack lands on, so the
// merge rules, closing keywords and default messages read that branch.
type stackMember struct {
	pr      model.PullRequest
	head    plumbing.Hash
	commits []CommitSummary
	refs    []ClosingRef
}

// mergeStack merges pr and every member below it, Bottom first, or none of them. A custom message is pr's; the others
// get their default.
func (s *MergeService) mergeStack(ctx context.Context, repo *model.Repository, pr *model.PullRequest, strategy, message string, publish PublishConsent, actor CloseActor, author *GitAuthor) (*model.PullRequest, error) {
	owner, repoName := repo.OwnerName, repo.Name
	st, err := s.svc.Stack.ForPull(ctx, repo.ID, pr.Number)
	if err != nil {
		return nil, fmt.Errorf("load stack: %w", err)
	}
	n := st.Index(pr.ID)
	for i := range st.Members[:n+1] {
		if sees, err := s.svc.Pull.VisibleTo(ctx, &st.Members[i], &actor.UserID); err != nil {
			return nil, err
		} else if !sees {
			return nil, &MergeRefusal{MergeBlocked, "this pull request can't merge before the one it is stacked on"}
		}
	}
	refuse := func(i int, msg string) error {
		if i < n {
			msg = fmt.Sprintf("#%d, below this one, can't merge: %s", st.Members[i].Number, msg)
		}
		return &MergeRefusal{MergeBlocked, msg}
	}

	settings, err := s.svc.Repo.PullSettings(ctx, repo.ID)
	if err != nil {
		return nil, fmt.Errorf("load pull settings: %w", err)
	}
	if !settings.AllowsStrategy(strategy) {
		return nil, &MergeRefusal{MergeBlocked, "this repository does not allow " + StrategyDescription(strategy)}
	}
	base := st.Members[0].BaseBranch
	baseCommit, _, err := s.svc.Code.ResolveRef(ctx, FullView(repo), base)
	if err != nil {
		return nil, &MergeRefusal{MergeBlocked, "the base branch no longer exists"}
	}
	baseTip := baseCommit.Hash

	members := make([]stackMember, n+1)
	plan := make([]StackMergeMember, n+1)
	for i := range members {
		m := st.Members[i]
		headCommit, _, err := s.svc.Code.ResolveRef(ctx, FullView(repo), m.HeadBranch)
		if err != nil {
			return nil, refuse(i, "its branch no longer exists")
		}
		plan[i] = StackMergeMember{Branch: m.HeadBranch, Head: headCommit.Hash, Recorded: plumbing.NewHash(m.StackBaseSHA)}
		m.BaseBranch = base
		members[i] = stackMember{pr: m, head: headCommit.Hash}
	}
	bases, err := s.svc.Code.StackBases(ctx, FullView(repo), baseTip, plan)
	var failed *StackMergeError
	if errors.As(err, &failed) {
		return nil, refuse(failed.Index, failed.Error())
	}
	if err != nil {
		return nil, fmt.Errorf("read stack: %w", err)
	}
	for i := range members {
		if i > 0 {
			members[i].pr.OwnBase = bases[i].String()
		}
		reason, err := s.stackMemberRefusal(ctx, repo, &members[i], strategy, actor.UserID)
		if err != nil {
			return nil, err
		}
		if reason != "" {
			return nil, refuse(i, reason)
		}
	}
	auto := author != nil
	if author == nil {
		a, err := s.svc.User.CommitAuthor(ctx, actor.UserID)
		if err != nil {
			return nil, fmt.Errorf("load commit author: %w", err)
		}
		author = &a
	}

	for i := range members {
		m := &members[i]
		from, head := bases[i].String(), m.head.String()
		if m.commits, err = s.svc.Code.PullCommitsUnverified(ctx, FullView(repo), from, head); err != nil {
			return nil, fmt.Errorf("read #%d's commits: %w", m.pr.Number, err)
		}
		if i == n {
			plan[i].Message = message
		}
		if plan[i].Message == "" && strategy == "squash" {
			plan[i].Message = DefaultSquashMessage(m.pr.Title, m.pr.Number, m.commits)
		}
		if base != repo.DefaultBranch {
			continue
		}
		if m.refs, err = s.svc.Code.ClosingRefsInMerge(ctx, FullView(repo), from, m.head); err != nil {
			slog.Warn("merge stack: reading closing references failed; commit messages won't close issues",
				"owner", owner, "repo", repoName, "pull_number", m.pr.Number, "error", err)
		}
		if i == n && (strategy == "merge" || strategy == "squash") {
			for _, ref := range ParseClosingRefs(message) {
				if !slices.Contains(m.refs, ref) {
					m.refs = append(m.refs, ref)
				}
			}
		}
	}

	for i := range members {
		err := s.mergeRuleRefusal(ctx, repo, actor.UserID, Merge{Pull: &members[i].pr, Head: members[i].head, Strategy: strategy, Message: plan[i].Message, Auto: auto})
		var refusal *MergeRefusal
		if errors.As(err, &refusal) {
			return nil, refuse(i, refusal.Msg)
		}
		if err != nil {
			return nil, err
		}
	}

	heads := make([]plumbing.Hash, len(members))
	for i, m := range members {
		heads[i] = m.head
	}
	secrets, err := s.svc.PushScan.ForMerge(ctx, repo, actor.UserID, base, heads...)
	if err != nil {
		return nil, fmt.Errorf("scan for secrets: %w", err)
	}
	for i := range members {
		err := mergeSecretRefusal(secrets.Check(ctx, Merge{Pull: &members[i].pr, Head: members[i].head, Strategy: strategy}))
		var refusal *MergeRefusal
		if errors.As(err, &refusal) {
			return nil, refuse(i, refusal.Msg)
		}
		if err != nil {
			return nil, err
		}
	}

	landed, err := s.svc.Code.MergeStack(ctx, FullView(repo).Merging(actor.UserID, publish), base, baseTip, strategy, *author, plan)
	switch {
	case errors.Is(err, ErrRefMoved):
		return nil, &MergeRefusal{MergeRaced, MergeRacedMessage}
	case errors.Is(err, ErrPublishUnconfirmed):
		return nil, &MergeRefusal{MergeRaced, err.Error()}
	case errors.Is(err, ErrTokenMerge):
		return nil, &MergeRefusal{MergeBlocked, err.Error()}
	case errors.As(err, &failed):
		return nil, refuse(failed.Index, failed.Error())
	case err != nil:
		return nil, fmt.Errorf("merge stack: %w", err)
	}

	secrets.Landed(baseTip, landed[n].Result)

	bg := context.WithoutCancel(ctx)
	merged := make([]*model.PullRequest, 0, len(members))
	numbers := make([]int, 0, len(members))
	for i, m := range members {
		if i > 0 {
			if err := s.svc.Stack.LandedOn(bg, m.pr.ID, base); err != nil {
				return nil, fmt.Errorf("record #%d's base: %w", m.pr.Number, err)
			}
		}
		done, err := s.finishMerge(bg, repo, actor, landing{
			number: m.pr.Number, base: landed[i].Base.String(), head: landed[i].Head.String(), result: landed[i].Result.String(),
			commits: strconv.Itoa(len(m.commits)), refs: m.refs,
		})
		if err != nil {
			return nil, err
		}
		merged = append(merged, done)
		numbers = append(numbers, done.Number)
	}
	tip := landed[n].Result
	if err := s.svc.Stack.Landed(bg, repo, actor, st, n, base, members[n].head, tip); err != nil {
		slog.Error("merge stack: moving the pull requests above failed",
			"owner", owner, "repo", repoName, "pull_number", pr.Number, "error", err)
	}
	s.runPushWorkflows(bg, repo, actor.UserID, base, baseTip.String())
	if slices.ContainsFunc(merged, func(m *model.PullRequest) bool { return m.Private() }) {
		s.svc.Push.DispatchPrivateMerge(bg, repo, actor.Username, base, baseTip, tip)
	}
	s.svc.PushMirror.OnRefsChangedAsync(repo.ID)
	if settings.DeleteBranchOnMerge {
		// After Landed: until then the pull request above is still based on the last of these branches.
		for i, m := range merged {
			if err := s.DeleteHead(bg, repo, m, actor, members[i].head); err != nil {
				slog.Info("merge stack: head branch kept",
					"owner", owner, "repo", repoName, "pull_number", m.Number, "branch", m.HeadBranch, "reason", err)
			}
		}
	}
	top := merged[n]
	top.MergedPulls = numbers
	return top, nil
}

// stackMemberRefusal is why m can't merge under strategy, empty when it can. The error is a failed lookup.
func (s *MergeService) stackMemberRefusal(ctx context.Context, repo *model.Repository, m *stackMember, strategy string, userID int64) (string, error) {
	switch {
	case m.pr.State != model.PRStateOpen:
		return "only an open pull request can be merged", nil
	case m.pr.IsDraft:
		return "cannot merge a draft pull request", nil
	case m.pr.NeedsRestack:
		return needsRestackMessage(&m.pr), nil
	}
	ok, reason, err := s.svc.PullReview.CanMerge(ctx, m.pr.ID)
	if err != nil {
		return "", fmt.Errorf("read reviews: %w", err)
	}
	if !ok {
		return "merge blocked: " + reason, nil
	}
	if err := s.svc.BranchProtection.CheckMerge(ctx, repo.ID, &m.pr, m.head.String(), MergeBy{UserID: userID, Strategy: strategy}); err != nil {
		return "merge blocked: " + err.Error(), nil
	}
	return "", nil
}

// mergesHead reports whether merging pr would merge the commit sha: its own head, or that of a member below it.
func (s *MergeService) mergesHead(ctx context.Context, owner, repoName string, pr *model.PullRequest, sha string) bool {
	isHead := func(ref string) bool {
		c, _, err := s.svc.Code.ResolveRef(ctx, FullViewOf(owner, repoName), ref)
		return err == nil && c.Hash.String() == sha
	}
	if isHead(pr.HeadRef()) {
		return true
	}
	st, err := s.svc.Stack.ForPull(ctx, pr.RepoID, pr.Number)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(st.Members[:max(st.Index(pr.ID), 0)], func(m model.PullRequest) bool { return isHead(m.HeadBranch) })
}

// AutoAfter tries auto-merge on a pull request that changed and on every armed one stacked above it, from the top
// so one merge lands as many as it can.
func (s *MergeService) AutoAfter(owner, repoName string, pullID int64) {
	ctx := context.Background()
	if pr, err := s.svc.Pull.GetByID(ctx, pullID); err == nil && pr.StackID != nil {
		if st, err := s.svc.Stack.ForPull(ctx, pr.RepoID, pr.Number); err == nil {
			for _, m := range slices.Backward(st.Members[st.Index(pr.ID)+1:]) {
				s.tryAutoMerge(owner, repoName, m.ID)
			}
		}
	}
	s.tryAutoMerge(owner, repoName, pullID)
}

// ChecksChanged tries auto-merge on every armed pull request that merges the commit sha, whose checks have a new result.
func (s *MergeService) ChecksChanged(owner, repoName, sha string) {
	ctx := context.Background()
	open, err := s.svc.Pull.ListOpen(ctx, owner, repoName)
	if err != nil {
		return
	}
	for _, pr := range open {
		if pr.AutoMergeEnabled && s.mergesHead(ctx, owner, repoName, &pr, sha) {
			s.tryAutoMerge(owner, repoName, pr.ID)
		}
	}
}
