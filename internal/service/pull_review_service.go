package service

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

var ErrReviewNotFound = errors.New("review not found")

var ErrReviewBodyRequired = errors.New("a summary is required to comment or request changes")

var ErrVerdictNotOpen = errors.New("a closed or merged pull request can only be commented on")

var ErrOwnPullVerdict = errors.New("you can comment on your own pull request, but not approve it or request changes")

var ErrDismissReasonRequired = errors.New("a reason is required to dismiss a review")

var ErrReviewNotDismissible = errors.New("only a standing request for changes can be dismissed")

// MaxDismissReason keeps a pasted essay out of the timeline and the audit log.
const MaxDismissReason = 500

// PullReviewService manages PR review submission and approval state.
type PullReviewService struct {
	reviews     *store.PullReviewStore
	pulls       *store.PullStore
	repos       *store.RepoStore
	protections *store.BranchProtectionStore
	threads     threadAutoSubscriber
	notifs      *NotificationService
	webhooks    *WebhookService
}

// `protections` may be nil in test fixtures; Counts will then return (0, 0, nil).
func NewPullReviewService(reviews *store.PullReviewStore, pulls *store.PullStore, repos *store.RepoStore, protections *store.BranchProtectionStore) *PullReviewService {
	return &PullReviewService{reviews: reviews, pulls: pulls, repos: repos, protections: protections}
}

// WithThreadSubscriptions makes participation subscribe the user to the thread.
func (s *PullReviewService) WithThreadSubscriptions(t threadAutoSubscriber) *PullReviewService {
	s.threads = t
	return s
}

// WithNotifications sends the author's pr_review notification and the pull_request_review webhook on submit, and a
// requested reviewer's review_requested notification.
func (s *PullReviewService) WithNotifications(n *NotificationService, w *WebhookService) *PullReviewService {
	s.notifs, s.webhooks = n, w
	return s
}

// SubmitReview records the review against seenSHA, the head commit the reviewer was shown; empty means the pull
// request's current head.
func (s *PullReviewService) SubmitReview(ctx context.Context, owner, repoName string, pullNumber int, reviewerID int64, reviewerName, state, body, seenSHA string) (*model.PullReview, error) {
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
	if err != nil {
		return nil, fmt.Errorf("repo not found: %w", err)
	}
	pr, err := s.pulls.GetByNumber(ctx, repo.ID, pullNumber)
	if err != nil {
		return nil, fmt.Errorf("pull request not found: %w", err)
	}
	switch model.PRReviewState(state) {
	case model.PRReviewApproved, model.PRReviewChangesRequested:
		if reviewerID == pr.AuthorID {
			return nil, ErrOwnPullVerdict
		}
		if pr.State != model.PRStateOpen {
			return nil, ErrVerdictNotOpen
		}
	case model.PRReviewCommented:
	default:
		return nil, fmt.Errorf("review state must be approved, changes_requested or commented")
	}
	if state == string(model.PRReviewChangesRequested) && strings.TrimSpace(body) == "" {
		return nil, ErrReviewBodyRequired
	}
	r := &model.PullReview{
		PullID:     pr.ID,
		RepoID:     repo.ID,
		AuthorID:   reviewerID,
		AuthorName: reviewerName,
		State:      model.PRReviewState(state),
		Body:       body,
		CommitSHA:  cmp.Or(seenSHA, pr.HeadSHA),
	}
	// A Comment's summary is optional only when there are pending comments to publish, which Submit checks under lock.
	published, err := s.reviews.Submit(ctx, r)
	if errors.Is(err, store.ErrEmptyReview) {
		return nil, ErrReviewBodyRequired
	} else if err != nil {
		return nil, fmt.Errorf("submit review: %w", err)
	}
	autoSubscribe(ctx, s.threads, reviewerID, repo.ID, model.ThreadKindPull, pr.Number, model.ThreadReasonReview)
	if s.notifs != nil {
		s.notifs.NotifyPRReview(context.WithoutCancel(ctx), *repo, *pr, reviewerID, reviewerName)
	}
	if s.webhooks != nil {
		s.webhooks.Dispatch(repo.ID, "pull_request_review", s.webhooks.ReviewPayload(*repo, *pr, *r, state, published))
	}
	return r, nil
}

// PendingCount is how many comments the user holds in their pending review of the pull request.
func (s *PullReviewService) PendingCount(ctx context.Context, pullID, userID int64) (int, error) {
	return s.reviews.CountPending(ctx, pullID, userID)
}

// DiscardPending deletes the user's pending review with its comments and the threads left empty. Nothing pending is
// not an error.
func (s *PullReviewService) DiscardPending(ctx context.Context, owner, repoName string, pullNumber int, userID int64) error {
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
	if err != nil {
		return fmt.Errorf("repo not found: %w", err)
	}
	pr, err := s.pulls.GetByNumber(ctx, repo.ID, pullNumber)
	if err != nil {
		return fmt.Errorf("pull request not found: %w", err)
	}
	return s.reviews.DiscardPending(ctx, pr.ID, userID)
}

// Dismiss clears the request for changes that blocks pr's merge. The caller checks that byName may manage the repo.
func (s *PullReviewService) Dismiss(ctx context.Context, owner, repoName string, pullNumber int, reviewID int64, byName, reason string) (*model.PullReview, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, ErrDismissReasonRequired
	}
	if len([]rune(reason)) > MaxDismissReason {
		return nil, fmt.Errorf("the reason can be at most %d characters", MaxDismissReason)
	}
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
	if err != nil {
		return nil, fmt.Errorf("repo not found: %w", err)
	}
	pr, err := s.pulls.GetByNumber(ctx, repo.ID, pullNumber)
	if err != nil {
		return nil, fmt.Errorf("pull request not found: %w", err)
	}
	if pr.State != model.PRStateOpen {
		return nil, errors.New("only an open pull request has reviews to dismiss")
	}
	if _, err := s.reviews.GetInPull(ctx, pr.ID, reviewID); errors.Is(err, sql.ErrNoRows) {
		return nil, ErrReviewNotFound
	} else if err != nil {
		return nil, fmt.Errorf("load review: %w", err)
	}
	done, err := s.reviews.Dismiss(ctx, pr.ID, reviewID, byName, reason)
	if err != nil {
		return nil, err
	}
	if !done {
		return nil, ErrReviewNotDismissible
	}
	return s.reviews.GetInPull(ctx, pr.ID, reviewID)
}

// ChangesRequestedBy lists the standing requests for changes on a pull request, oldest first.
func (s *PullReviewService) ChangesRequestedBy(ctx context.Context, pullID int64) ([]model.PullReview, error) {
	all, err := s.reviews.ListByPull(ctx, pullID)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(all, func(r model.PullReview) bool { return r.State != model.PRReviewChangesRequested }), nil
}

func (s *PullReviewService) ListReviewersByPullIDs(ctx context.Context, pullIDs []int64) (map[int64][]model.PullReview, error) {
	return s.reviews.ListByPullIDs(ctx, pullIDs)
}

func (s *PullReviewService) CanMerge(ctx context.Context, pullID int64) (bool, string, error) {
	blocked, err := s.reviews.HasChangesRequested(ctx, pullID)
	if err != nil {
		return true, "", err
	}
	if blocked {
		return false, "changes requested by reviewer", nil
	}
	return true, "", nil
}

// RequestReviewers asks each of reviewers for a review on behalf of actorID and actorName. A reviewer newly requested
// is subscribed to the pull request and notified, unless they asked themselves.
func (s *PullReviewService) RequestReviewers(ctx context.Context, owner, repoName string, pullNumber int, actorID int64, actorName string, reviewers []model.User) error {
	if len(reviewers) == 0 {
		return nil
	}
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
	if err != nil {
		return fmt.Errorf("repo not found: %w", err)
	}
	pr, err := s.pulls.GetByNumber(ctx, repo.ID, pullNumber)
	if err != nil {
		return fmt.Errorf("pull request not found: %w", err)
	}
	for _, u := range reviewers {
		added, err := s.reviews.RequestReview(ctx, pr.ID, repo.ID, u.ID, u.Username)
		if err != nil {
			return fmt.Errorf("request review for user %d: %w", u.ID, err)
		}
		autoSubscribe(ctx, s.threads, u.ID, repo.ID, model.ThreadKindPull, pr.Number, model.ThreadReasonReviewRequest)
		if added && s.notifs != nil {
			s.notifs.NotifyReviewRequested(context.WithoutCancel(ctx), *repo, *pr, actorID, actorName, u.ID)
		}
	}
	return nil
}

// A review that has already been submitted is left untouched.
func (s *PullReviewService) WithdrawReviewer(ctx context.Context, owner, repoName string, pullNumber int, reviewer model.User) error {
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
	if err != nil {
		return fmt.Errorf("repo not found: %w", err)
	}
	pr, err := s.pulls.GetByNumber(ctx, repo.ID, pullNumber)
	if err != nil {
		return fmt.Errorf("pull request not found: %w", err)
	}
	return s.reviews.RemoveReviewRequest(ctx, pr.ID, reviewer.ID)
}

func (s *PullReviewService) ListByPull(ctx context.Context, owner, repoName string, pullNumber int) ([]model.PullReview, error) {
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
	if err != nil {
		return nil, fmt.Errorf("repo not found: %w", err)
	}
	pr, err := s.pulls.GetByNumber(ctx, repo.ID, pullNumber)
	if err != nil {
		return nil, fmt.Errorf("pull request not found: %w", err)
	}
	return s.reviews.ListByPull(ctx, pr.ID)
}

// Counts reports the approvals the base branch's rule requires, the approvals that count toward it, and those that
// don't because the rule ignores stale approvals and they predate the head commit. All are 0 when no rule requires
// approvals or required deps are unavailable.
func (s *PullReviewService) Counts(ctx context.Context, pullID int64) (required, approved, stale int, err error) {
	if s.pulls == nil {
		return 0, 0, 0, nil
	}
	pr, err := s.pulls.GetByID(ctx, pullID)
	if err != nil || pr == nil {
		return 0, 0, 0, err
	}
	var rule *model.BranchProtection
	if s.protections != nil {
		if rule, err = s.protections.MatchForBranch(ctx, pr.RepoID, pr.BaseBranch); err != nil {
			return 0, 0, 0, err
		}
	}
	if rule == nil || rule.RequireReviewCount == 0 {
		return 0, 0, 0, nil
	}
	required = rule.RequireReviewCount
	// The count CheckMerge enforces, so the page never shows a merge it would refuse.
	if approved, err = s.reviews.CountApprovals(ctx, pullID, approvalCommit(rule, pr.HeadSHA)); err != nil {
		return required, 0, 0, fmt.Errorf("count approvals for pull %d: %w", pullID, err)
	}
	if rule.IgnoreStaleApprovals {
		all, err := s.reviews.CountApprovals(ctx, pullID, "")
		if err != nil {
			return required, approved, 0, fmt.Errorf("count approvals for pull %d: %w", pullID, err)
		}
		stale = all - approved
	}
	return required, approved, stale, nil
}
