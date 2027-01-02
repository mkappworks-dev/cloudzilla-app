package service

import (
	"cmp"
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
	ErrInvalidReviewCount    = errors.New("require_review_count must be 0 or more")
	ErrPushNotAllowed        = errors.New("you are not on the push allowlist of this branch protection rule")
	ErrMergeNotAllowed       = errors.New("you are not on the merge allowlist of this branch protection rule")
	ErrUnsignedCommit        = errors.New("signed commits required by branch protection")
	ErrUnresolvedThreads     = errors.New("unresolved review conversations")
	ErrCodeOwnerReview       = errors.New("code owner approval required")
	ErrMergeQueue            = errors.New("this branch has a merge queue, so add the pull request to it")
	ErrMergeQueueSettings    = errors.New("invalid merge queue")
)

// bypassableRefusal is the rule err refuses by, without the commit, path or name it was refused for. Nil when it is
// none of the rules.
func bypassableRefusal(err error) error {
	for _, target := range []error{
		ErrForcePushBlocked, ErrPushRequiresPR, ErrPushNotAllowed, ErrMergeNotAllowed, ErrUnsignedCommit,
		ErrUnresolvedThreads, ErrCodeOwnerReview, ErrInsufficientReviews, ErrStatusCheckFailed, ErrMergeQueue,
		ErrWorkflowFilePush, ErrTagProtected, ErrFileTooLarge, ErrProtectedPath, ErrCommitMessage, ErrMalformedTree,
		ErrTooMuchToCheck,
	} {
		if errors.Is(err, target) {
			return target
		}
	}
	return nil
}

func IsRuleRefusal(err error) bool {
	var secret *SecretDetectedError
	return bypassableRefusal(err) != nil || errors.As(err, &secret) || isPublishRefusal(err) || isHeadGrantRefusal(err)
}

func errPullRequestRequired(rule *model.BranchProtection) error {
	return fmt.Errorf("%w: rule %q", ErrPushRequiresPR, rule.Pattern)
}

type BranchProtectionService struct {
	protections    *store.BranchProtectionStore
	pullReviews    *store.PullReviewStore
	commitStatuses *store.CommitStatusStore
	// rules is nil until WithRules; a rule that needs it then fails closed.
	rules *ruleDeps
}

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
	if err := checkBranchPattern(bp.Pattern); err != nil {
		return err
	}
	if err := checkReviewCount(bp.RequireReviewCount); err != nil {
		return err
	}
	if err := checkMergeQueue(bp); err != nil {
		return err
	}
	return s.protections.Create(ctx, bp)
}

// checkMergeQueue fills in the numbers of a rule that was made without them and has no queue.
func checkMergeQueue(bp *model.BranchProtection) error {
	if !bp.MergeQueue && bp.MergeQueueBuilds == 0 && bp.MergeQueueTimeoutMinutes == 0 {
		bp.MergeQueueBuilds, bp.MergeQueueTimeoutMinutes = model.DefaultMergeQueueBuilds, model.DefaultMergeQueueTimeoutMinutes
	}
	switch {
	case bp.MergeQueue && len(bp.RequireStatusChecks) == 0:
		return fmt.Errorf("%w: it needs at least one required status check, or it would test nothing", ErrMergeQueueSettings)
	case bp.MergeQueueBuilds < 1 || bp.MergeQueueBuilds > model.MaxMergeQueueBuilds:
		return fmt.Errorf("%w: merge_queue_builds must be from 1 to %d", ErrMergeQueueSettings, model.MaxMergeQueueBuilds)
	case bp.MergeQueueTimeoutMinutes < model.MinMergeQueueTimeoutMinutes || bp.MergeQueueTimeoutMinutes > model.MaxMergeQueueTimeoutMinutes:
		return fmt.Errorf("%w: merge_queue_timeout_minutes must be from %d to %d", ErrMergeQueueSettings, model.MinMergeQueueTimeoutMinutes, model.MaxMergeQueueTimeoutMinutes)
	}
	return nil
}

// QueueRule is the rule that sends merges into branch through its queue, nil when none does.
func (s *BranchProtectionService) QueueRule(ctx context.Context, repoID int64, branch string) (*model.BranchProtection, error) {
	rule, err := s.protections.MatchForBranch(ctx, repoID, branch)
	if err != nil || rule == nil || !rule.MergeQueue {
		return nil, err
	}
	return rule, nil
}

// CheckDirectMerge refuses a merge that goes past the queue of branch with ErrMergeQueue. userID is 0 for auto-merge, which
// never does.
func (s *BranchProtectionService) CheckDirectMerge(ctx context.Context, repoID, userID int64, branch string) error {
	rule, err := s.QueueRule(ctx, repoID, branch)
	if err != nil || rule == nil {
		return err
	}
	return s.bypassed(ctx, repoID, rule, userID, "merge without the queue", branch, ErrMergeQueue)
}

func checkBranchPattern(pattern string) error {
	if _, err := filepath.Match(pattern, ""); err != nil {
		return fmt.Errorf("%w: %q is not a valid glob", ErrInvalidPattern, pattern)
	}
	return nil
}

func checkReviewCount(n int) error {
	if n < 0 {
		return ErrInvalidReviewCount
	}
	return nil
}

func (s *BranchProtectionService) List(ctx context.Context, repoID int64) ([]*model.BranchProtection, error) {
	return s.protections.ListByRepo(ctx, repoID)
}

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

func (s *BranchProtectionService) Update(ctx context.Context, repoID int64, bp *model.BranchProtection) error {
	existing, err := s.protections.GetByID(ctx, bp.ID)
	if err != nil {
		return err
	}
	if existing.RepoID != repoID {
		return errors.New("branch protection rule not found")
	}
	if err := checkBranchPattern(bp.Pattern); err != nil {
		return err
	}
	if err := checkReviewCount(bp.RequireReviewCount); err != nil {
		return err
	}
	if err := checkMergeQueue(bp); err != nil {
		return err
	}
	return s.protections.Update(ctx, bp)
}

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

// userID is 0 for a deploy key.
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

// Such a commit is always a fast-forward, so block_force_push has nothing to say about it.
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

// RewriteRefusal is why the server must not replay from..head of branch onto tip for userID, empty when it may. Admin bypass doesn't apply:
// a rewrite is a side effect of merging or closing another pull request, which nobody chose for this branch.
func (s *BranchProtectionService) RewriteRefusal(ctx context.Context, repo *model.Repository, userID int64, branch, from, head, tip string) (string, error) {
	rule, err := s.protections.MatchForBranch(ctx, repo.ID, branch)
	if err != nil || rule == nil {
		return "", err
	}
	if rule.BlockForcePush {
		return fmt.Sprintf("the branch protection rule %q blocks force pushes", rule.Pattern), nil
	}
	signed := func(ctx context.Context) error {
		if err := s.serverSigns("restacked commits")(ctx); err != nil {
			return err
		}
		commits, err := s.rules.code.pullCommitObjects(ctx, FullView(repo), from, head)
		if err != nil {
			return fmt.Errorf("read restacked commits: %w", err)
		}
		incoming, err := s.rules.code.pullCommitObjects(ctx, FullView(repo), head, tip)
		if err != nil {
			return fmt.Errorf("read the new base's commits: %w", err)
		}
		if bad := s.unverified(ctx, append(commits, incoming...)); len(bad) > 0 {
			return fmt.Errorf("%w: commit %s is not verified", ErrUnsignedCommit, bad[0].Hash)
		}
		return nil
	}
	refusal, err := s.pushRefusal(ctx, rule, userID, func() bool { return true }, signed)
	if err != nil || refusal == nil {
		return "", err
	}
	return refusal.Error(), nil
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
	if err := checkWorkflowFiles(ctx, gitRepo, userID, cmd); errors.Is(err, ErrWorkflowFilePush) {
		return err
	} else if err != nil {
		slog.Error("BranchProtectionService.CheckPushCommand: workflow files check failed", "repo_id", repoID, "ref", cmd.Name.String(), "error", err)
		return ErrProtectionCheckFailed
	}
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

type MergeBy struct {
	UserID int64
	// Strategy is "merge", "squash", "rebase" or anything else for a fast-forward.
	Strategy string
	// Queued is a merge by the queue, which goes past no rule, whoever added the pull request.
	Queued bool
	// Auto is a merge that nobody asks for now, so nobody chooses to go past a rule either.
	Auto bool
	// TestedAt is the commit whose checks count, empty for the head.
	TestedAt string
	// Untested leaves the checks out.
	Untested bool
}

func (s *BranchProtectionService) CheckMerge(ctx context.Context, repoID int64, pr *model.PullRequest, headSHA string, by MergeBy) error {
	rule, err := s.protections.MatchForBranch(ctx, repoID, pr.BaseBranch)
	if err != nil || rule == nil {
		return err
	}
	refusal, err := s.mergeRefusal(ctx, repoID, rule, pr, headSHA, by)
	if err != nil {
		return err
	}
	if by.Queued || by.Auto {
		return refusal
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

	if tested := cmp.Or(by.TestedAt, headSHA); tested != "" && !by.Untested {
		checks, err := s.RequiredChecks(ctx, repoID, rule, tested)
		if err != nil {
			return nil, err
		}
		if !checks.AllPassed() {
			return ErrStatusCheckFailed, nil
		}
	}

	blocks, err := s.mergeBlocks(ctx, repoID, rule, pr, headSHA, by.Strategy)
	if err != nil || len(blocks) == 0 {
		return nil, err
	}
	return blocks[0].Err, nil
}

// RequiredChecks is how the checks that a rule requires stand on one commit.
type RequiredChecks struct {
	Total, Passed int
	// The names, in the rule's order.
	Failed, Missing []string
}

func (c RequiredChecks) AllPassed() bool { return c.Passed == c.Total }

func (s *BranchProtectionService) RequiredChecks(ctx context.Context, repoID int64, rule *model.BranchProtection, sha string) (RequiredChecks, error) {
	if len(rule.RequireStatusChecks) == 0 {
		return RequiredChecks{}, nil
	}
	statuses, err := s.commitStatuses.ListBySHA(ctx, repoID, sha)
	if err != nil {
		return RequiredChecks{Total: len(rule.RequireStatusChecks)}, err
	}
	return requiredChecks(rule, statuses), nil
}

func requiredChecks(rule *model.BranchProtection, statuses []model.CommitStatus) RequiredChecks {
	out := RequiredChecks{Total: len(rule.RequireStatusChecks)}
	states := make(map[string]model.CommitStatusState, len(statuses))
	for _, cs := range statuses {
		states[cs.Context] = cs.State
	}
	for _, name := range rule.RequireStatusChecks {
		switch states[name] {
		case model.CommitStatusSuccess:
			out.Passed++
		case model.CommitStatusFailure, model.CommitStatusError:
			out.Failed = append(out.Failed, name)
		default:
			out.Missing = append(out.Missing, name)
		}
	}
	return out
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
