package handler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

const (
	stackedBaseMessage   = "a stacked pull request is based on this branch"
	stackedUpdateMessage = "this pull request is stacked on another one: restack it instead"
	// needsRestackUpdateMessage holds outside a Stack too: a merge commit in the branch would stop its restack.
	needsRestackUpdateMessage = "this pull request needs a restack, which a merge commit in its branch would block"
)

func needsRestackMessage(pr *model.PullRequest) string {
	return "needs a restack before it can merge: " + pr.RestackReason
}

// stackMember is one pull request a stack merge will land. pr is a copy based on the branch the Stack lands on, so the
// merge rules, closing keywords and default messages read that branch.
type stackMember struct {
	pr      model.PullRequest
	head    plumbing.Hash
	commits []service.CommitSummary
	refs    []service.ClosingRef
}

// mergeStack merges pr and every member below it, Bottom first, or none of them. A custom message is pr's; the others
// get their default.
func (h *Handler) mergeStack(ctx context.Context, repo *model.Repository, pr *model.PullRequest, strategy, message string, publish service.PublishConsent, actor service.CloseActor, author *service.GitAuthor) (*model.PullRequest, error) {
	owner, repoName := repo.OwnerName, repo.Name
	st, err := h.Services.Stack.ForPull(ctx, repo.ID, pr.Number)
	if err != nil {
		return nil, fmt.Errorf("load stack: %w", err)
	}
	n := st.Index(pr.ID)
	for i := range st.Members[:n+1] {
		if sees, err := h.Services.Pull.VisibleTo(ctx, &st.Members[i], &actor.UserID); err != nil {
			return nil, err
		} else if !sees {
			return nil, &mergeRefusal{http.StatusUnprocessableEntity, "this pull request can't merge before the one it is stacked on"}
		}
	}
	refuse := func(i int, msg string) error {
		if i < n {
			msg = fmt.Sprintf("#%d, below this one, can't merge: %s", st.Members[i].Number, msg)
		}
		return &mergeRefusal{http.StatusUnprocessableEntity, msg}
	}

	settings, err := h.Services.Repo.PullSettings(ctx, repo.ID)
	if err != nil {
		return nil, fmt.Errorf("load pull settings: %w", err)
	}
	if !settings.AllowsStrategy(strategy) {
		return nil, &mergeRefusal{http.StatusUnprocessableEntity, "this repository does not allow " + strategyDescription(strategy)}
	}
	base := st.Members[0].BaseBranch
	baseCommit, _, err := h.Services.Code.ResolveRef(ctx, service.FullView(repo), base)
	if err != nil {
		return nil, &mergeRefusal{http.StatusUnprocessableEntity, "the base branch no longer exists"}
	}
	baseTip := baseCommit.Hash

	members := make([]stackMember, n+1)
	plan := make([]service.StackMergeMember, n+1)
	for i := range members {
		m := st.Members[i]
		headCommit, _, err := h.Services.Code.ResolveRef(ctx, service.FullView(repo), m.HeadBranch)
		if err != nil {
			return nil, refuse(i, "its branch no longer exists")
		}
		plan[i] = service.StackMergeMember{Branch: m.HeadBranch, Head: headCommit.Hash, Recorded: plumbing.NewHash(m.StackBaseSHA)}
		m.BaseBranch = base
		members[i] = stackMember{pr: m, head: headCommit.Hash}
	}
	bases, err := h.Services.Code.StackBases(ctx, service.FullView(repo), baseTip, plan)
	var failed *service.StackMergeError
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
		reason, err := h.stackMemberRefusal(ctx, repo, &members[i], strategy, actor.UserID)
		if err != nil {
			return nil, err
		}
		if reason != "" {
			return nil, refuse(i, reason)
		}
	}
	auto := author != nil
	if author == nil {
		a, err := h.Services.User.CommitAuthor(ctx, actor.UserID)
		if err != nil {
			return nil, fmt.Errorf("load commit author: %w", err)
		}
		author = &a
	}

	for i := range members {
		m := &members[i]
		from, head := bases[i].String(), m.head.String()
		if m.commits, err = h.Services.Code.PullCommitsUnverified(ctx, service.FullView(repo), from, head); err != nil {
			return nil, fmt.Errorf("read #%d's commits: %w", m.pr.Number, err)
		}
		if i == n {
			plan[i].Message = message
		}
		if plan[i].Message == "" && strategy == "squash" {
			plan[i].Message = service.DefaultSquashMessage(m.pr.Title, m.pr.Number, m.commits)
		}
		if base != repo.DefaultBranch {
			continue
		}
		if m.refs, err = h.Services.Code.ClosingRefsInMerge(ctx, service.FullView(repo), from, m.head); err != nil {
			slog.Warn("merge stack: reading closing references failed; commit messages won't close issues",
				"owner", owner, "repo", repoName, "pull_number", m.pr.Number, "error", err)
		}
		if i == n && (strategy == "merge" || strategy == "squash") {
			for _, ref := range service.ParseClosingRefs(message) {
				if !slices.Contains(m.refs, ref) {
					m.refs = append(m.refs, ref)
				}
			}
		}
	}

	for i := range members {
		err := h.mergeRuleRefusal(ctx, repo, actor.UserID, service.Merge{Pull: &members[i].pr, Head: members[i].head, Strategy: strategy, Message: plan[i].Message, Auto: auto})
		var refusal *mergeRefusal
		if errors.As(err, &refusal) {
			return nil, refuse(i, refusal.msg)
		}
		if err != nil {
			return nil, err
		}
	}

	heads := make([]plumbing.Hash, len(members))
	for i, m := range members {
		heads[i] = m.head
	}
	secrets, err := h.Services.PushScan.ForMerge(ctx, repo, actor.UserID, base, heads...)
	if err != nil {
		return nil, fmt.Errorf("scan for secrets: %w", err)
	}
	for i := range members {
		err := mergeSecretRefusal(secrets.Check(ctx, service.Merge{Pull: &members[i].pr, Head: members[i].head, Strategy: strategy}))
		var refusal *mergeRefusal
		if errors.As(err, &refusal) {
			return nil, refuse(i, refusal.msg)
		}
		if err != nil {
			return nil, err
		}
	}

	landed, err := h.Services.Code.MergeStack(ctx, service.FullView(repo).Merging(actor.UserID, publish), base, baseTip, strategy, *author, plan)
	switch {
	case errors.Is(err, service.ErrRefMoved):
		return nil, &mergeRefusal{http.StatusConflict, branchMovedMsg}
	case errors.Is(err, service.ErrPublishUnconfirmed):
		return nil, &mergeRefusal{http.StatusConflict, err.Error()}
	case errors.Is(err, service.ErrTokenMerge):
		return nil, &mergeRefusal{http.StatusUnprocessableEntity, err.Error()}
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
			if err := h.Services.Stack.LandedOn(bg, m.pr.ID, base); err != nil {
				return nil, fmt.Errorf("record #%d's base: %w", m.pr.Number, err)
			}
		}
		done, err := h.finishMerge(bg, repo, actor, landing{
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
	if err := h.Services.Stack.Landed(bg, repo, actor, st, n, base, members[n].head, tip); err != nil {
		slog.Error("merge stack: moving the pull requests above failed",
			"owner", owner, "repo", repoName, "pull_number", pr.Number, "error", err)
	}
	h.runPushWorkflows(bg, repo, actor.UserID, base, baseTip.String())
	if slices.ContainsFunc(merged, func(m *model.PullRequest) bool { return m.Private() }) {
		h.Services.Push.DispatchPrivateMerge(bg, repo, actor.Username, base, baseTip, tip)
	}
	h.Services.PushMirror.OnRefsChangedAsync(repo.ID)
	if settings.DeleteBranchOnMerge {
		// After Landed: until then the pull request above is still based on the last of these branches.
		for i, m := range merged {
			if err := h.deletePullHead(bg, repo, m, actor, members[i].head); err != nil {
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
func (h *Handler) stackMemberRefusal(ctx context.Context, repo *model.Repository, m *stackMember, strategy string, userID int64) (string, error) {
	switch {
	case m.pr.State != model.PRStateOpen:
		return "only an open pull request can be merged", nil
	case m.pr.IsDraft:
		return "cannot merge a draft pull request", nil
	case m.pr.NeedsRestack:
		return needsRestackMessage(&m.pr), nil
	}
	ok, reason, err := h.Services.PullReview.CanMerge(ctx, m.pr.ID)
	if err != nil {
		return "", fmt.Errorf("read reviews: %w", err)
	}
	if !ok {
		return "merge blocked: " + reason, nil
	}
	if err := h.Services.BranchProtection.CheckMerge(ctx, repo.ID, &m.pr, m.head.String(), service.MergeBy{UserID: userID, Strategy: strategy}); err != nil {
		return "merge blocked: " + err.Error(), nil
	}
	return "", nil
}

// mergesHead reports whether merging pr would merge the commit sha: its own head, or that of a member below it.
func (h *Handler) mergesHead(ctx context.Context, owner, repoName string, pr *model.PullRequest, sha string) bool {
	isHead := func(ref string) bool {
		c, _, err := h.Services.Code.ResolveRef(ctx, service.FullViewOf(owner, repoName), ref)
		return err == nil && c.Hash.String() == sha
	}
	if isHead(pr.HeadRef()) {
		return true
	}
	st, err := h.Services.Stack.ForPull(ctx, pr.RepoID, pr.Number)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(st.Members[:max(st.Index(pr.ID), 0)], func(m model.PullRequest) bool { return isHead(m.HeadBranch) })
}

// autoMergeAfter tries auto-merge on a pull request that changed and on every armed one stacked above it, from the top
// so one merge lands as many as it can.
func (h *Handler) autoMergeAfter(owner, repoName string, pullID int64) {
	ctx := context.Background()
	if pr, err := h.Services.Pull.GetByID(ctx, pullID); err == nil && pr.StackID != nil {
		if st, err := h.Services.Stack.ForPull(ctx, pr.RepoID, pr.Number); err == nil {
			for _, m := range slices.Backward(st.Members[st.Index(pr.ID)+1:]) {
				h.tryAutoMerge(owner, repoName, m.ID)
			}
		}
	}
	h.tryAutoMerge(owner, repoName, pullID)
}
