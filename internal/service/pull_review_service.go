package service

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/jobgrant"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

var ErrReviewNotFound = errors.New("review not found")

var ErrReviewBodyRequired = errors.New("add a summary to comment or request changes")

var ErrVerdictNotOpen = errors.New("a closed or merged pull request can only be commented on")

var ErrOwnPullVerdict = errors.New("you can comment on your own pull request, but not approve it or request changes")

var ErrTeamNotRequestable = errors.New("only a team with write access to the repository can be asked to review")

var ErrDismissReasonRequired = errors.New("a reason is required to dismiss a review")

var ErrReviewNotDismissible = errors.New("only a standing request for changes can be dismissed")

const MaxDismissReason = 500

type PullReviewService struct {
	reviews     *store.PullReviewStore
	pulls       *store.PullStore
	repos       *store.RepoStore
	protections *store.BranchProtectionStore
	threads     threadAutoSubscriber
	notifs      *NotificationService
	webhooks    *WebhookService
	teams       *store.TeamStore
	comments    *CommentService
	code        *CodeService
	access      *RefAccessService
}

func NewPullReviewService(reviews *store.PullReviewStore, pulls *store.PullStore, repos *store.RepoStore, protections *store.BranchProtectionStore) *PullReviewService {
	return &PullReviewService{reviews: reviews, pulls: pulls, repos: repos, protections: protections}
}

func (s *PullReviewService) WithThreadSubscriptions(t threadAutoSubscriber) *PullReviewService {
	s.threads = t
	return s
}

func (s *PullReviewService) WithTeams(t *store.TeamStore) *PullReviewService {
	s.teams = t
	return s
}

func (s *PullReviewService) WithComments(c *CommentService) *PullReviewService {
	s.comments = c
	return s
}

func (s *PullReviewService) WithCode(c *CodeService) *PullReviewService {
	s.code = c
	return s
}

func (s *PullReviewService) WithRefAccess(a *RefAccessService) *PullReviewService {
	s.access = a
	return s
}

func (s *PullReviewService) WithNotifications(n *NotificationService, w *WebhookService) *PullReviewService {
	s.notifs, s.webhooks = n, w
	return s
}

// seenSHA is the head commit the reviewer was shown; empty means the pull request's current head.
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
		if jobgrant.For(ctx, reviewerID) != nil {
			return nil, ErrBotVerdict
		}
		if reviewerID == pr.AuthorID {
			return nil, ErrOwnPullVerdict
		}
		if pr.IsAuthor(reviewerID) {
			return nil, fmt.Errorf("%w: it was imported from an account matched to yours", ErrOwnPullVerdict)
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
	if s.code != nil && r.CommitSHA != "" {
		if r.ReviewedBaseSHA, err = s.code.PullBaseSHA(ctx, FullViewOf(owner, repoName), pr.BaseBranch, r.CommitSHA); err != nil {
			slog.Warn("submit review: base of the reviewed commit not recorded", "pull_id", pr.ID, "error", err)
		}
	}
	// A Comment's summary is optional only when there are pending comments to publish, which Submit checks under lock.
	published, summary, err := s.reviews.Submit(ctx, r)
	if errors.Is(err, store.ErrEmptyReview) {
		return nil, ErrReviewBodyRequired
	} else if err != nil {
		return nil, fmt.Errorf("submit review: %w", err)
	}
	autoSubscribe(ctx, s.threads, reviewerID, repo.ID, model.ThreadKindPull, pr.Number, model.ThreadReasonReview)
	if s.notifs != nil {
		s.notifs.NotifyPRReview(context.WithoutCancel(ctx), *repo, *pr, reviewerID, reviewerName)
	}
	if summary != nil && r.State != summary.ReviewState && s.comments != nil {
		s.comments.processMentions(ctx, *repo, summary, pr.Number, reviewerID, reviewerName)
	}
	if s.webhooks != nil {
		s.webhooks.DispatchPull(repo.ID, pr.ID, "pull_request_review", s.webhooks.ReviewPayload(*repo, *pr, *r, state, published))
	}
	return r, nil
}

func (s *PullReviewService) LastReviewed(ctx context.Context, pullID, userID int64) (c model.ReviewedCommit, at time.Time, reviewed bool, err error) {
	c, at, err = s.reviews.LastReviewed(ctx, pullID, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return c, time.Time{}, false, nil
	}
	return c, at, err == nil, err
}

func (s *PullReviewService) PendingCount(ctx context.Context, pullID, userID int64) (int, error) {
	return s.reviews.CountPending(ctx, pullID, userID)
}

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

// The caller checks that byName may manage the repo.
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

func (s *PullReviewService) ChangesRequestedBy(ctx context.Context, pullID int64) ([]model.PullReview, error) {
	all, err := s.reviews.ListByPull(ctx, pullID)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(all, func(r model.PullReview) bool {
		return r.State != model.PRReviewChangesRequested || !r.Counts
	}), nil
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
		if sees, err := s.access.SeesPull(ctx, pr, &u.ID); err != nil {
			return err
		} else if !sees {
			return ErrPullNotInvited
		}
	}
	for _, u := range reviewers {
		added, err := s.reviews.RequestReview(ctx, pr.ID, repo.ID, u.ID, u.Username)
		if err != nil {
			return fmt.Errorf("request review for user %d: %w", u.ID, err)
		}
		own := pr.IsAuthor(u.ID)
		if !own {
			autoSubscribe(ctx, s.threads, u.ID, repo.ID, model.ThreadKindPull, pr.Number, model.ThreadReasonReviewRequest)
		}
		if added && !own && s.notifs != nil {
			s.notifs.NotifyReviewRequested(context.WithoutCancel(ctx), *repo, *pr, actorID, actorName, u.ID)
		}
		if added {
			s.dispatchReviewRequest("review_requested", repo, pr, &u, nil)
		}
	}
	return nil
}

func (s *PullReviewService) dispatchReviewRequest(action string, repo *model.Repository, pr *model.PullRequest, reviewer *model.User, team *model.Team) {
	if s.webhooks != nil {
		s.webhooks.DispatchPull(repo.ID, pr.ID, "pull_request", s.webhooks.ReviewRequestPayload(action, *repo, *pr, reviewer, team))
	}
}

func (s *PullReviewService) WithdrawReviewer(ctx context.Context, owner, repoName string, pullNumber int, reviewer model.User) error {
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
	if err != nil {
		return fmt.Errorf("repo not found: %w", err)
	}
	pr, err := s.pulls.GetByNumber(ctx, repo.ID, pullNumber)
	if err != nil {
		return fmt.Errorf("pull request not found: %w", err)
	}
	removed, err := s.reviews.RemoveReviewRequest(ctx, pr.ID, reviewer.ID)
	if removed {
		s.dispatchReviewRequest("review_request_removed", repo, pr, &reviewer, nil)
	}
	return err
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

// The rule is that of base, the branch a stacked pull request lands on; empty is the pull request's own base.
func (s *PullReviewService) Counts(ctx context.Context, pullID int64, base string) (required, approved, stale int, err error) {
	if s.pulls == nil {
		return 0, 0, 0, nil
	}
	pr, err := s.pulls.GetByID(ctx, pullID)
	if err != nil || pr == nil {
		return 0, 0, 0, err
	}
	var rule *model.BranchProtection
	if s.protections != nil {
		if rule, err = s.protections.MatchForBranch(ctx, pr.RepoID, cmp.Or(base, pr.BaseBranch)); err != nil {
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

// The team must hold write or admin on repo: a reader can't submit a review, so asking its team would never be
// answered.
func (s *PullReviewService) requestableTeam(ctx context.Context, repo *model.Repository, slug string) (*model.TeamRepoGrant, error) {
	if s.teams == nil || repo.OrgID == 0 {
		return nil, ErrTeamNotRequestable
	}
	grants, err := s.teams.ListGrantsByRepo(ctx, repo.ID)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(grants, func(g model.TeamRepoGrant) bool {
		return strings.EqualFold(g.TeamSlug, slug) && (g.Role == model.RoleWriter || g.Role == model.RoleAdmin)
	})
	if i < 0 {
		return nil, ErrTeamNotRequestable
	}
	return &grants[i], nil
}

// Every team is checked before any is stored.
func (s *PullReviewService) RequestTeams(ctx context.Context, owner, repoName string, pullNumber int, actorID int64, actorName string, slugs []string) error {
	if len(slugs) == 0 {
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
	grants := make([]*model.TeamRepoGrant, 0, len(slugs))
	members := make([][]model.TeamMember, 0, len(slugs))
	for _, slug := range slugs {
		g, err := s.requestableTeam(ctx, repo, slug)
		if err != nil {
			return err
		}
		seen, err := s.membersWhoSee(ctx, pr, g.TeamID)
		if err != nil {
			return err
		}
		if pr.Lists.Hidden() && len(seen) == 0 {
			return ErrPullNotInvited
		}
		grants = append(grants, g)
		members = append(members, seen)
	}
	for i, g := range grants {
		added, err := s.reviews.RequestTeam(ctx, pr.ID, g.TeamID, actorID)
		if err != nil {
			return err
		}
		if !added {
			continue
		}
		s.dispatchReviewRequest("review_requested", repo, pr, nil, &model.Team{ID: g.TeamID, Slug: g.TeamSlug, Name: g.TeamName})
		for _, m := range members[i] {
			if pr.IsAuthor(m.UserID) {
				continue
			}
			autoSubscribe(ctx, s.threads, m.UserID, repo.ID, model.ThreadKindPull, pr.Number, model.ThreadReasonReviewRequest)
			if s.notifs != nil {
				s.notifs.NotifyReviewRequested(context.WithoutCancel(ctx), *repo, *pr, actorID, actorName, m.UserID)
			}
		}
	}
	return nil
}

func (s *PullReviewService) membersWhoSee(ctx context.Context, pr *model.PullRequest, teamID int64) ([]model.TeamMember, error) {
	members, err := s.teams.ListMembers(ctx, teamID)
	if err != nil {
		return nil, fmt.Errorf("list team members: %w", err)
	}
	seen := members[:0]
	for _, m := range members {
		sees, err := s.access.SeesPull(ctx, pr, &m.UserID)
		if err != nil {
			return nil, err
		}
		if sees {
			seen = append(seen, m)
		}
	}
	return seen, nil
}

// A team that can't review the repository is skipped: a CODEOWNERS line must not fail the pull request.
func (s *PullReviewService) RequestOwnerTeams(ctx context.Context, owner, repoName string, pullNumber int, actorID int64, actorName string, owners []string) {
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
	if err != nil {
		return
	}
	for _, slug := range TeamSlugsOf(repo, owners) {
		err := s.RequestTeams(ctx, owner, repoName, pullNumber, actorID, actorName, []string{slug})
		if err != nil && !errors.Is(err, ErrTeamNotRequestable) && !errors.Is(err, ErrPullNotInvited) {
			slog.Warn("request CODEOWNERS team failed", "owner", owner, "repo", repoName, "team", slug, "error", err)
		}
	}
}

func (s *PullReviewService) WithdrawTeam(ctx context.Context, owner, repoName string, pullNumber int, slug string) error {
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
	if err != nil {
		return fmt.Errorf("repo not found: %w", err)
	}
	pr, err := s.pulls.GetByNumber(ctx, repo.ID, pullNumber)
	if err != nil {
		return fmt.Errorf("pull request not found: %w", err)
	}
	if s.teams == nil || repo.OrgID == 0 {
		return ErrTeamNotRequestable
	}
	team, err := s.teams.GetBySlug(ctx, repo.OrgID, slug)
	if err != nil {
		return ErrTeamNotRequestable
	}
	removed, err := s.reviews.RemoveTeamRequest(ctx, pr.ID, team.ID)
	if removed {
		s.dispatchReviewRequest("review_request_removed", repo, pr, nil, team)
	}
	return err
}

func (s *PullReviewService) ListTeamRequests(ctx context.Context, pullID int64) ([]model.PullTeamReview, error) {
	return s.reviews.ListTeamRequests(ctx, pullID)
}

// RequestableTeams are those with a member who sees pr.
func (s *PullReviewService) RequestableTeams(ctx context.Context, repo *model.Repository, pr *model.PullRequest) ([]model.TeamRepoGrant, error) {
	if s.teams == nil || repo.OrgID == 0 {
		return nil, nil
	}
	grants, err := s.teams.ListGrantsByRepo(ctx, repo.ID)
	if err != nil {
		return nil, err
	}
	grants = slices.DeleteFunc(grants, func(g model.TeamRepoGrant) bool {
		return g.Role != model.RoleWriter && g.Role != model.RoleAdmin
	})
	if !pr.Lists.Hidden() {
		return grants, nil
	}
	invited := grants[:0]
	for _, g := range grants {
		seen, err := s.membersWhoSee(ctx, pr, g.TeamID)
		if err != nil {
			return nil, err
		}
		if len(seen) > 0 {
			invited = append(invited, g)
		}
	}
	return invited, nil
}
