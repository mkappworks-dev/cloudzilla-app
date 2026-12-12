package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

var (
	ErrForcePushBlocked      = errors.New("force push blocked by branch protection")
	ErrProtectionCheckFailed = errors.New("internal error checking branch protection")
	ErrInsufficientReviews   = errors.New("insufficient reviews for merge")
	ErrStatusCheckFailed     = errors.New("required status checks have not passed")
	ErrPushRequiresPR        = errors.New("pull request required by branch protection")
	ErrInvalidPattern        = errors.New("invalid branch pattern")
	ErrPushNotAllowed        = errors.New("you are not on the push allowlist of this branch protection rule")
	ErrMergeNotAllowed       = errors.New("you are not on the merge allowlist of this branch protection rule")
	ErrUnsignedCommit        = errors.New("signed commits required by branch protection")
	ErrUnresolvedThreads     = errors.New("unresolved review conversations")
	ErrCodeOwnerReview       = errors.New("code owner approval required")
)

// IsRuleRefusal reports whether err is a branch protection rule turning an action down, as opposed to the lookup
// failing: the first is the user's to fix, the second is ours.
func IsRuleRefusal(err error) bool {
	for _, target := range []error{
		ErrForcePushBlocked, ErrPushRequiresPR, ErrPushNotAllowed, ErrMergeNotAllowed, ErrUnsignedCommit,
		ErrUnresolvedThreads, ErrCodeOwnerReview, ErrInsufficientReviews, ErrStatusCheckFailed,
	} {
		if errors.Is(err, target) {
			return true
		}
	}
	return false
}

// errPullRequestRequired names the rule so the pusher can tell which one
// refused them.
func errPullRequestRequired(rule *model.BranchProtection) error {
	return fmt.Errorf("%w: rule %q", ErrPushRequiresPR, rule.Pattern)
}

// BranchProtectionService manages branch protection rules and enforces them on push.
type BranchProtectionService struct {
	protections    *store.BranchProtectionStore
	pullReviews    *store.PullReviewStore
	commitStatuses *store.CommitStatusStore
	// rules is nil until WithRules; a rule that needs it then fails closed.
	rules *ruleDeps
}

// NewBranchProtectionService creates a BranchProtectionService backed by the given stores.
func NewBranchProtectionService(
	protections *store.BranchProtectionStore,
	pullReviews *store.PullReviewStore,
	commitStatuses *store.CommitStatusStore,
) *BranchProtectionService {
	return &BranchProtectionService{
		protections:    protections,
		pullReviews:    pullReviews,
		commitStatuses: commitStatuses,
	}
}

// Create rejects with ErrInvalidPattern a glob that MatchForBranch would skip, since the rule would never apply.
func (s *BranchProtectionService) Create(ctx context.Context, bp *model.BranchProtection) error {
	if _, err := filepath.Match(bp.Pattern, ""); err != nil {
		return fmt.Errorf("%w: %q is not a valid glob", ErrInvalidPattern, bp.Pattern)
	}
	return s.protections.Create(ctx, bp)
}

func (s *BranchProtectionService) List(ctx context.Context, repoID int64) ([]*model.BranchProtection, error) {
	return s.protections.ListByRepo(ctx, repoID)
}

// ProtectedAmong reports which of branches some rule matches.
func (s *BranchProtectionService) ProtectedAmong(ctx context.Context, repoID int64, branches []string) (map[string]bool, error) {
	rules, err := s.protections.ListByRepo(ctx, repoID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(branches))
	for _, b := range branches {
		out[b] = store.MatchProtection(rules, b) != nil
	}
	return out, nil
}

// Update writes bp's settings to the rule with bp.ID, which must belong to repoID.
func (s *BranchProtectionService) Update(ctx context.Context, repoID int64, bp *model.BranchProtection) error {
	existing, err := s.protections.GetByID(ctx, bp.ID)
	if err != nil {
		return err
	}
	if existing.RepoID != repoID {
		return errors.New("branch protection rule not found")
	}
	return s.protections.Update(ctx, bp)
}

// Get returns the rule with id when it belongs to repoID.
func (s *BranchProtectionService) Get(ctx context.Context, id, repoID int64) (*model.BranchProtection, error) {
	bp, err := s.protections.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if bp.RepoID != repoID {
		return nil, errors.New("branch protection rule not found")
	}
	return bp, nil
}

func (s *BranchProtectionService) Delete(ctx context.Context, id, repoID int64) error {
	return s.protections.Delete(ctx, id, repoID)
}

// CheckPush enforces branch protection rules for a push operation by userID (0 for a deploy key).
// isForcePush should be true when the push is non-fast-forward.
func (s *BranchProtectionService) CheckPush(ctx context.Context, repoID, userID int64, branchName string, isForcePush bool) error {
	return s.checkPush(ctx, repoID, userID, branchName, func() bool { return isForcePush }, nil)
}

// checkPush is CheckPush, calling isForcePush only if a rule blocks force pushes: for a receive-pack command, it walks
// history. unsigned, when set, reports the first new commit a rule that requires signatures would refuse.
func (s *BranchProtectionService) checkPush(ctx context.Context, repoID, userID int64, branchName string, isForcePush func() bool, unsigned func(ctx context.Context) error) error {
	rule, err := s.protections.MatchForBranch(ctx, repoID, branchName)
	if err != nil || rule == nil {
		return err
	}
	refusal, err := s.pushRefusal(ctx, rule, userID, isForcePush, unsigned)
	if err != nil {
		return err
	}
	return s.bypassed(ctx, repoID, rule, userID, "push", branchName, refusal)
}

// pushRefusal is the first rule a push breaks, nil if none; the error is a failed lookup.
func (s *BranchProtectionService) pushRefusal(ctx context.Context, rule *model.BranchProtection, userID int64, isForcePush func() bool, unsigned func(ctx context.Context) error) (refusal, err error) {
	if rule.RequirePullRequest {
		return errPullRequestRequired(rule), nil
	}
	allowed, err := s.allowed(ctx, rule, model.AllowancePush, userID)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return fmt.Errorf("%w: rule %q", ErrPushNotAllowed, rule.Pattern), nil
	}
	if rule.BlockForcePush && isForcePush() {
		return ErrForcePushBlocked, nil
	}
	if rule.RequireSignedCommits && unsigned != nil {
		if err := unsigned(ctx); err != nil {
			if IsRuleRefusal(err) {
				return err, nil
			}
			return nil, err
		}
	}
	return nil, nil
}

// CheckWebCommit refuses a commit made from the browser to a branch whose rule requires a pull request, lists pushers
// userID isn't on, or requires signatures the server can't give. Such a commit is always a fast-forward, so
// block_force_push has nothing to say about it.
func (s *BranchProtectionService) CheckWebCommit(ctx context.Context, repoID, userID int64, branchName string) error {
	rule, err := s.protections.MatchForBranch(ctx, repoID, branchName)
	if err != nil || rule == nil {
		return err
	}
	refusal, err := s.pushRefusal(ctx, rule, userID, func() bool { return false }, s.serverSigns("browser commits"))
	if err != nil {
		return err
	}
	return s.bypassed(ctx, repoID, rule, userID, "web commit", branchName, refusal)
}

// CheckDelete is CheckPush for deleting a branch outside receive-pack:
// deleting and pushing again is a force push in two steps.
func (s *BranchProtectionService) CheckDelete(ctx context.Context, repoID, userID int64, branchName string) error {
	return s.CheckPush(ctx, repoID, userID, branchName, true)
}

// CheckPushCommand is CheckPush for one receive-pack command by userID. gitRepo must already hold the pushed commits.
// go-git reports the error's text to the pusher, so any error but a rule's refusal is logged and returned as
// ErrProtectionCheckFailed.
func (s *BranchProtectionService) CheckPushCommand(ctx context.Context, repoID, userID int64, gitRepo *gogit.Repository, cmd *packp.Command) error {
	branch, ok := strings.CutPrefix(cmd.Name.String(), "refs/heads/")
	if !ok {
		return nil
	}
	err := s.checkPush(ctx, repoID, userID, branch, func() bool { return !isFastForward(gitRepo, cmd) },
		func(ctx context.Context) error { return s.unsignedInPush(ctx, gitRepo, cmd) })
	if err != nil && !IsRuleRefusal(err) {
		slog.Error("BranchProtectionService.CheckPushCommand: rule lookup failed", "repo_id", repoID, "ref", cmd.Name.String(), "error", err)
		return ErrProtectionCheckFailed
	}
	return err
}

// isFastForward reports whether cmd provably keeps every commit its branch
// had. Deleting and pushing again is a force push in two steps, so a delete is
// not a fast-forward; failing closed, neither is anything it can't read as
// commits.
func isFastForward(gitRepo *gogit.Repository, cmd *packp.Command) bool {
	if cmd.Action() == packp.Delete {
		return false
	}
	newCommit, err := gitRepo.CommitObject(cmd.New)
	if err != nil {
		return false
	}
	if cmd.Action() == packp.Create {
		return true
	}
	oldCommit, err := gitRepo.CommitObject(cmd.Old)
	if err != nil {
		return false
	}
	ok, err := isAncestor(gitRepo, oldCommit, newCommit)
	return err == nil && ok
}

// MergeBy is who merges a pull request, and how.
type MergeBy struct {
	UserID int64
	// Strategy is "merge", "squash", "rebase" or anything else for a fast-forward.
	Strategy string
}

// CheckMerge enforces branch protection rules before a PR merge.
// pr.HeadBranch is used to look up the latest commit status; pr.BaseBranch is the protected target.
// headSHA is the current HEAD commit of the PR's head branch.
func (s *BranchProtectionService) CheckMerge(ctx context.Context, repoID int64, pr *model.PullRequest, headSHA string, by MergeBy) error {
	rule, err := s.protections.MatchForBranch(ctx, repoID, pr.BaseBranch)
	if err != nil || rule == nil {
		return err
	}
	refusal, err := s.mergeRefusal(ctx, repoID, rule, pr, headSHA, by)
	if err != nil {
		return err
	}
	return s.bypassed(ctx, repoID, rule, by.UserID, "merge", pr.BaseBranch, refusal)
}

// mergeRefusal is the first rule a merge breaks, nil if none; the error is a failed lookup.
func (s *BranchProtectionService) mergeRefusal(ctx context.Context, repoID int64, rule *model.BranchProtection, pr *model.PullRequest, headSHA string, by MergeBy) (refusal, err error) {
	allowed, err := s.allowed(ctx, rule, model.AllowanceMerge, by.UserID)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return fmt.Errorf("%w: rule %q", ErrMergeNotAllowed, rule.Pattern), nil
	}

	if rule.RequireReviewCount > 0 {
		approvals, err := s.pullReviews.CountApprovals(ctx, pr.ID, approvalCommit(rule, headSHA))
		if err != nil {
			return nil, err
		}
		if approvals < rule.RequireReviewCount {
			return ErrInsufficientReviews, nil
		}
	}

	if len(rule.RequireStatusChecks) > 0 && headSHA != "" {
		statuses, err := s.commitStatuses.ListBySHA(ctx, repoID, headSHA)
		if err != nil {
			return nil, err
		}
		statusMap := make(map[string]model.CommitStatusState, len(statuses))
		for _, cs := range statuses {
			statusMap[cs.Context] = cs.State
		}
		for _, required := range rule.RequireStatusChecks {
			state, ok := statusMap[required]
			if !ok || state != model.CommitStatusSuccess {
				return ErrStatusCheckFailed, nil
			}
		}
	}

	blocks, err := s.mergeBlocks(ctx, repoID, rule, pr, headSHA, by.Strategy)
	if err != nil || len(blocks) == 0 {
		return nil, err
	}
	return blocks[0].Err, nil
}

// approvalCommit is the commit an approval must name to count under rule: any ("") unless the rule ignores stale
// approvals. An unknown head then counts none, so a merge never passes on approvals it can't date.
func approvalCommit(rule *model.BranchProtection, headSHA string) string {
	if !rule.IgnoreStaleApprovals {
		return ""
	}
	if headSHA == "" {
		return store.NoCommit
	}
	return headSHA
}
