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

func belowMovedMessage(pr *model.PullRequest) string {
	return fmt.Sprintf("#%d, below this one, has new commits: reload the page and look at them first", pr.Number)
}

// stackMember is one pull request that a merge lands. pr is a copy based on the branch the merge lands on, so the merge
// rules, closing keywords and default messages read that branch.
type stackMember struct {
	pr      model.PullRequest
	head    plumbing.Hash
	commits []CommitSummary
	refs    []ClosingRef
}

// mergeAsk is how somebody wants a pull request merged.
type mergeAsk struct {
	strategy, message string
	seen              SeenHeads
	actor             CloseActor
	// auto is a merge nobody asks for now, whose content is judged as nobody's.
	auto bool
	by   MergeBy
}

// mergePlan is pr with every member below it in its Stack, Bottom first: they land together or not at all. stack is nil
// for a pull request in none.
type mergePlan struct {
	repo     *model.Repository
	ask      mergeAsk
	settings model.PullSettings
	stack    *model.Stack
	base     string
	tip      plumbing.Hash
	members  []stackMember
	merges   []StackMergeMember
	// bases are the commits that the members' own changes start from.
	bases   []plumbing.Hash
	lfs     []string
	secrets *MergeScan
}

func (p *mergePlan) top() *stackMember { return &p.members[len(p.members)-1] }

func (p *mergePlan) heads() []plumbing.Hash {
	out := make([]plumbing.Hash, len(p.members))
	for i, m := range p.members {
		out[i] = m.head
	}
	return out
}

func (p *mergePlan) refuse(i int, msg string) error {
	if i < len(p.members)-1 {
		msg = fmt.Sprintf("#%d, below this one, can't merge: %s", p.members[i].pr.Number, msg)
	}
	return &MergeRefusal{MergeBlocked, msg}
}

// refused names the member that a refusal is about, and passes any other error on.
func (p *mergePlan) refused(i int, err error) error {
	var refusal *MergeRefusal
	if errors.As(err, &refusal) {
		return p.refuse(i, refusal.Msg)
	}
	return err
}

// plan reads what merging pr onto tip would land. A zero tip is that of the base branch.
func (s *MergeService) plan(ctx context.Context, repo *model.Repository, pr *model.PullRequest, ask mergeAsk, tip plumbing.Hash) (*mergePlan, error) {
	p := &mergePlan{repo: repo, ask: ask, base: pr.BaseBranch, tip: tip}
	pulls := []model.PullRequest{*pr}
	if pr.StackID != nil {
		st, err := s.svc.Stack.ForPull(ctx, repo.ID, pr.Number)
		if err != nil {
			return nil, fmt.Errorf("load stack: %w", err)
		}
		n := st.Index(pr.ID)
		if n < 0 {
			return nil, &MergeRefusal{MergeRaced, MergeRacedMessage}
		}
		p.stack, p.base, pulls = st, st.Members[0].BaseBranch, st.Members[:n+1]
	}
	for i := range pulls {
		if sees, err := s.svc.Pull.VisibleTo(ctx, &pulls[i], &ask.actor.UserID); err != nil {
			return nil, err
		} else if !sees {
			return nil, &MergeRefusal{MergeBlocked, "this pull request can't merge before the one it is stacked on"}
		}
	}
	p.members = make([]stackMember, len(pulls))
	for i, m := range pulls {
		m.BaseBranch = p.base
		p.members[i].pr = m
	}

	var err error
	if p.settings, err = s.svc.Repo.PullSettings(ctx, repo.ID); err != nil {
		return nil, fmt.Errorf("load pull settings: %w", err)
	}
	if !p.settings.AllowsStrategy(ask.strategy) {
		return nil, &MergeRefusal{MergeBlocked, "this repository does not allow " + StrategyDescription(ask.strategy)}
	}
	if p.tip.IsZero() {
		baseCommit, _, err := s.svc.Code.ResolveRef(ctx, FullView(repo), p.base)
		if err != nil {
			return nil, &MergeRefusal{MergeBlocked, "the base branch no longer exists"}
		}
		p.tip = baseCommit.Hash
	}

	p.merges = make([]StackMergeMember, len(pulls))
	for i := range p.members {
		m := &p.members[i]
		headCommit, _, err := s.svc.Code.ResolveRef(ctx, FullView(repo), m.pr.HeadRef())
		if err != nil {
			return nil, p.refuse(i, "its branch no longer exists")
		}
		m.head = headCommit.Hash
		p.merges[i] = StackMergeMember{Branch: m.pr.HeadRef(), Head: m.head, Recorded: plumbing.NewHash(m.pr.StackBaseSHA)}
	}
	if err := ask.seen.refusal(p.members); err != nil {
		return nil, err
	}
	p.bases, err = s.svc.Code.StackBases(ctx, FullView(repo), p.tip, p.merges)
	var failed *StackMergeError
	if errors.As(err, &failed) {
		return nil, p.refuse(failed.Index, failed.Error())
	}
	if err != nil {
		return nil, fmt.Errorf("read stack: %w", err)
	}
	for i := range p.members[1:] {
		p.members[i+1].pr.OwnBase = p.bases[i+1].String()
	}
	return p, nil
}

func (s *MergeService) judgeMembers(ctx context.Context, p *mergePlan) error {
	for i := range p.members {
		if p.ask.auto && !autoMergeFollows(&p.members[i].pr) {
			return p.refuse(i, autoMergeNeedsBranch)
		}
		reason, err := s.notReady(ctx, &p.members[i].pr)
		if err != nil {
			return err
		}
		if reason != "" {
			return p.refuse(i, reason)
		}
	}
	// Both below write an administrator's bypass to the audit log, so they come after what can refuse anybody.
	if !p.ask.by.Queued {
		if err := s.checkDirect(ctx, p.repo, p.base, p.ask.actor, p.ask.auto); err != nil {
			return err
		}
	}
	for i := range p.members {
		m := &p.members[i]
		if err := s.svc.BranchProtection.CheckMerge(ctx, p.repo.ID, &m.pr, m.head.String(), p.ask.by); err != nil {
			return p.refuse(i, "merge blocked: "+err.Error())
		}
	}
	return nil
}

// describe fills in the commits, the default messages and the closing references. A custom message is the top one's.
func (s *MergeService) describe(ctx context.Context, p *mergePlan) error {
	strategy, message := p.ask.strategy, p.ask.message
	for i := range p.members {
		m, merge, last := &p.members[i], &p.merges[i], i == len(p.members)-1
		from, head := p.bases[i].String(), m.head.String()
		var err error
		if m.commits, err = s.svc.Code.PullCommitsUnverified(ctx, FullView(p.repo), from, head); err != nil {
			return fmt.Errorf("read #%d's commits: %w", m.pr.Number, err)
		}
		if last {
			merge.Message = message
		}
		switch {
		case merge.Message != "":
		case strategy == "squash":
			merge.Message = DefaultSquashMessage(m.pr.Title, m.pr.Number, m.commits)
		case strategy == "merge" && m.pr.CrossRepo:
			merge.Message = DefaultMergeMessage(m.pr.HeadRepo+":"+m.pr.HeadBranch, p.base)
		}
		if p.base != p.repo.DefaultBranch {
			continue
		}
		if m.refs, err = s.svc.Code.ClosingRefsInMerge(ctx, FullView(p.repo), from, m.head); err != nil {
			slog.Warn("merge: reading closing references failed; commit messages won't close issues",
				"repo_id", p.repo.ID, "pull_number", m.pr.Number, "error", err)
		}
		if last && (strategy == "merge" || strategy == "squash") {
			for _, ref := range ParseClosingRefs(message) {
				if !slices.Contains(m.refs, ref) {
					m.refs = append(m.refs, ref)
				}
			}
		}
	}
	return nil
}

func (s *MergeService) judgeContent(ctx context.Context, p *mergePlan) error {
	asked := func(i int) Merge {
		return Merge{
			Pull: &p.members[i].pr, Head: p.members[i].head, Strategy: p.ask.strategy, Message: p.merges[i].Message,
			Auto: p.ask.auto, Queued: p.ask.by.Queued,
		}
	}
	userID := p.ask.actor.UserID
	for i := range p.members {
		if err := p.refused(i, s.mergeRuleRefusal(ctx, p.repo, userID, asked(i))); err != nil {
			return err
		}
	}
	for i := range p.members {
		oids, err := s.mergedLFS(ctx, p.repo, &p.members[i].pr, p.tip, p.members[i].head)
		if err != nil {
			return p.refused(i, err)
		}
		p.lfs = append(p.lfs, oids...)
	}
	var err error
	if p.secrets, err = s.svc.PushScan.ForMerge(ctx, p.repo, userID, p.base, p.heads()...); err != nil {
		return fmt.Errorf("scan for secrets: %w", err)
	}
	for i := range p.members {
		if err := p.refused(i, mergeSecretRefusal(p.secrets.Check(ctx, asked(i)))); err != nil {
			return err
		}
	}
	return nil
}

// author is whose name the commits that the merge makes carry.
func (s *MergeService) author(ctx context.Context, ask mergeAsk) (GitAuthor, error) {
	if ask.auto {
		return autoMergeAuthor, nil
	}
	a, err := s.svc.User.CommitAuthor(ctx, ask.actor.UserID)
	if err != nil {
		return a, fmt.Errorf("load commit author: %w", err)
	}
	return a, nil
}

// mergeRefusalOf turns an error of building or landing p into words for a person, and passes a failure on.
func (p *mergePlan) mergeRefusalOf(err error) error {
	var failed *StackMergeError
	switch {
	case err == nil:
		return nil
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err
	case errors.Is(err, errHeadLeft):
		if errors.As(err, &failed) && failed.Index < len(p.members)-1 {
			return &MergeRefusal{MergeRaced, belowMovedMessage(&p.members[failed.Index].pr)}
		}
		return &MergeRefusal{MergeRaced, ErrHeadMoved.Error()}
	case errors.Is(err, ErrRefMoved):
		return &MergeRefusal{MergeRaced, MergeRacedMessage}
	case errors.Is(err, ErrPublishUnconfirmed):
		return &MergeRefusal{MergeRaced, err.Error()}
	case errors.Is(err, ErrTokenMerge):
		return &MergeRefusal{MergeBlocked, err.Error()}
	case errors.As(err, &failed):
		return p.refuse(failed.Index, failed.Error())
	}
	return fmt.Errorf("merge stack: %w", err)
}

// mergeStack merges pr and every member below it, Bottom first, or none of them.
func (s *MergeService) mergeStack(ctx context.Context, repo *model.Repository, pr *model.PullRequest, publish PublishConsent, ask mergeAsk) (*model.PullRequest, error) {
	p, err := s.plan(ctx, repo, pr, ask, plumbing.ZeroHash)
	if err != nil {
		return nil, err
	}
	for _, step := range []func(context.Context, *mergePlan) error{s.judgeMembers, s.describe, s.judgeContent} {
		if err := step(ctx, p); err != nil {
			return nil, err
		}
	}
	author, err := s.author(ctx, ask)
	if err != nil {
		return nil, err
	}
	landed, err := s.svc.Code.MergeStack(ctx, FullView(repo).Merging(ask.actor.UserID, publish), p.base, p.tip, ask.strategy, author, p.merges)
	if err != nil {
		return nil, p.mergeRefusalOf(err)
	}
	return s.finish(context.WithoutCancel(ctx), p, landed)
}

// finish does everything a merge entails once the base branch holds the commits of p. It can run again after a stop
// half-way: members that are merged already are left alone.
func (s *MergeService) finish(ctx context.Context, p *mergePlan, landed []StackMerged) (*model.PullRequest, error) {
	repo, actor := p.repo, p.ask.actor
	n := len(p.members) - 1
	top, tip := p.members[n].pr.Number, landed[n].Result
	p.secrets.Landed(p.tip, tip)
	// Linked only now, so a refused merge leaves nothing of the fork's in the base.
	if err := s.svc.LFS.Link(ctx, repo.ID, p.lfs); err != nil {
		slog.Error("merge: linking lfs objects failed; the branch names objects the repository can't serve",
			"repo_id", repo.ID, "pull_number", top, "error", err)
	}
	merged := make([]*model.PullRequest, 0, len(p.members))
	numbers := make([]int, 0, len(p.members))
	for i, m := range p.members {
		done := &m.pr
		if m.pr.State != model.PRStateMerged {
			if i > 0 {
				if err := s.svc.Stack.LandedOn(ctx, m.pr.ID, p.base); err != nil {
					return nil, fmt.Errorf("record #%d's base: %w", m.pr.Number, err)
				}
			}
			var err error
			if done, err = s.finishMerge(ctx, repo, actor, landing{
				number: m.pr.Number, base: landed[i].Base.String(), head: landed[i].Head.String(), result: landed[i].Result.String(),
				commits: strconv.Itoa(len(m.commits)), refs: m.refs,
			}); err != nil {
				return nil, err
			}
		}
		merged = append(merged, done)
		numbers = append(numbers, done.Number)
	}
	if p.stack != nil {
		if err := s.svc.Stack.Landed(ctx, repo, actor, p.stack, n, p.base, p.members[n].head, tip); err != nil {
			slog.Error("merge stack: moving the pull requests above failed", "repo_id", repo.ID, "pull_number", top, "error", err)
		}
	}
	s.runPushWorkflows(ctx, repo, actor.UserID, p.base, p.tip, tip)
	if slices.ContainsFunc(merged, func(m *model.PullRequest) bool { return m.Private() }) {
		s.svc.Push.DispatchPrivateMerge(ctx, repo, actor.Username, p.base, p.tip, tip)
	}
	s.svc.PushMirror.OnRefsChangedAsync(repo.ID)
	if p.settings.DeleteBranchOnMerge {
		// After Landed: until then the pull request above is still based on the last of these branches.
		for i, m := range merged {
			if m.CrossRepo {
				continue
			}
			if err := s.DeleteHead(ctx, repo, m, actor, p.members[i].head); err != nil {
				slog.Info("merge: head branch kept", "repo_id", repo.ID, "pull_number", m.Number, "branch", m.HeadBranch, "reason", err)
			}
		}
	}
	last := merged[n]
	if p.stack != nil {
		last.MergedPulls = numbers
	}
	return last, nil
}

// notReady is why pr can't merge whatever its branch rule says, empty when it can. The error is a failed lookup.
func (s *MergeService) notReady(ctx context.Context, pr *model.PullRequest) (string, error) {
	switch {
	case pr.State != model.PRStateOpen:
		return "only an open pull request can be merged", nil
	case pr.IsDraft:
		return "cannot merge a draft pull request", nil
	case pr.NeedsRestack:
		return needsRestackMessage(pr), nil
	}
	ok, reason, err := s.svc.PullReview.CanMerge(ctx, pr.ID)
	if err != nil {
		return "", fmt.Errorf("read reviews: %w", err)
	}
	if !ok {
		return "merge blocked: " + reason, nil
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
	if pr, err := s.svc.Pull.GetByID(ctx, pullID); err == nil {
		s.svc.MergeQueue.Wake(pr.RepoID)
	}
}

// ChecksChanged tries auto-merge on every armed pull request that merges the commit sha, whose checks have a new result.
// After a failure it tries only where a rule names the checks that count, because nothing else would stop the merge.
func (s *MergeService) ChecksChanged(owner, repoName, sha string, failed bool) {
	ctx := context.Background()
	open, err := s.svc.Pull.ListOpen(ctx, owner, repoName)
	if err != nil {
		return
	}
	for _, listed := range open {
		if !listed.AutoMergeEnabled {
			continue
		}
		// The list doesn't say that a head is in a fork.
		pr, err := s.svc.Pull.GetByID(ctx, listed.ID)
		if err != nil || !s.mergesHead(ctx, owner, repoName, pr, sha) || failed && !s.hasRequiredChecks(ctx, pr) {
			continue
		}
		s.tryAutoMerge(owner, repoName, pr.ID)
	}
}

func (s *MergeService) hasRequiredChecks(ctx context.Context, pr *model.PullRequest) bool {
	base, err := s.landsOn(ctx, pr)
	if err != nil {
		return false
	}
	rule, err := s.svc.BranchProtection.protections.MatchForBranch(ctx, pr.RepoID, base)
	return err == nil && rule != nil && len(rule.RequireStatusChecks) > 0
}
