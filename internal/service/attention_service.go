package service

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

type AttentionKind string

const (
	AttentionIssueAssigned     AttentionKind = "issue_assigned"
	AttentionPRAssigned        AttentionKind = "pr_assigned"
	AttentionPRReviewRequested AttentionKind = "pr_review_requested"
	AttentionMention           AttentionKind = "mention"
)

type AttentionItem struct {
	Kind         AttentionKind
	IsPull       bool
	RefID        int64
	RepoName     string // "owner/name"
	Title        string
	Number       int
	UpdatedAt    time.Time
	WaitingSince time.Time
	URL          string
	Actor        string // author username; empty when lookup fails
}

type AttentionService struct {
	issues     *store.IssueStore
	pulls      *store.PullStore
	pullReview *store.PullReviewStore
	mention    *store.MentionStore
}

func NewAttentionService(issues *store.IssueStore) *AttentionService {
	return &AttentionService{issues: issues}
}

func (s *AttentionService) WithPullDeps(pulls *store.PullStore, pullReview *store.PullReviewStore, mention *store.MentionStore) *AttentionService {
	s.pulls = pulls
	s.pullReview = pullReview
	s.mention = mention
	return s
}

func (s *AttentionService) ForUser(ctx context.Context, userID int64) ([]AttentionItem, error) {
	var out []AttentionItem

	// An issue/PR can match several sources (assigned, review-requested,
	// mentioned); seen* dedups so each surfaces once, keyed by the first match.
	seenIssue := map[int64]bool{}
	seenPull := map[int64]bool{}

	appendIssue := func(i store.IssueListItem, kind AttentionKind, url string, waitingSince time.Time) {
		if i.AuthorID == userID || seenIssue[i.ID] {
			return
		}
		seenIssue[i.ID] = true
		out = append(out, AttentionItem{
			Kind:         kind,
			RefID:        i.ID,
			RepoName:     i.RepoFullName,
			Title:        i.Title,
			Number:       i.Number,
			UpdatedAt:    i.UpdatedAt,
			WaitingSince: waitingSince,
			URL:          url,
			Actor:        i.AuthorName,
		})
	}

	appendPull := func(p store.PullListItem, kind AttentionKind, url string, waitingSince time.Time) {
		if p.AuthorID == userID || seenPull[p.ID] {
			return
		}
		seenPull[p.ID] = true
		out = append(out, AttentionItem{
			Kind:         kind,
			IsPull:       true,
			RefID:        p.ID,
			RepoName:     p.RepoFullName,
			Title:        p.Title,
			Number:       p.Number,
			UpdatedAt:    p.UpdatedAt,
			WaitingSince: waitingSince,
			URL:          url,
			Actor:        p.AuthorName,
		})
	}

	issueAssignedAt, err := s.issues.AssignedAtForUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	issues, err := s.issues.ListOpenAssignedToUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	for _, i := range issues {
		ws := issueAssignedAt[i.ID]
		appendIssue(i, AttentionIssueAssigned, fmt.Sprintf("/%s/issues/%d", i.RepoFullName, i.Number), ws)
	}

	if s.pulls == nil || s.pullReview == nil || s.mention == nil {
		sortByWaiting(out)
		if len(out) > 20 {
			out = out[:20]
		}
		return out, nil
	}

	pullAssignedAt, err := s.pulls.AssignedAtForUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	assignedPulls, err := s.pulls.ListForUser(ctx, userID, "assigned", "open")
	if err != nil {
		return nil, err
	}
	for _, p := range assignedPulls {
		ws := pullAssignedAt[p.ID]
		appendPull(p, AttentionPRAssigned, fmt.Sprintf("/%s/pulls/%d", p.RepoFullName, p.Number), ws)
	}

	reviewTimes, err := s.pullReview.ListReviewRequestsForReviewer(ctx, userID)
	if err != nil {
		return nil, err
	}
	if len(reviewTimes) > 0 {
		reviewPullIDs := make([]int64, 0, len(reviewTimes))
		for id := range reviewTimes {
			reviewPullIDs = append(reviewPullIDs, id)
		}
		prs, err := s.pulls.ListByIDs(ctx, userID, reviewPullIDs, "open")
		if err != nil {
			return nil, err
		}
		for _, p := range prs {
			ws := reviewTimes[p.ID]
			appendPull(p, AttentionPRReviewRequested, fmt.Sprintf("/%s/pulls/%d", p.RepoFullName, p.Number), ws)
		}
	}

	mentionPullTimes, err := s.mention.ListPullIDsMentioningWithTime(ctx, userID)
	if err != nil {
		return nil, err
	}
	if len(mentionPullTimes) > 0 {
		mentionPullIDs := make([]int64, 0, len(mentionPullTimes))
		for id := range mentionPullTimes {
			mentionPullIDs = append(mentionPullIDs, id)
		}
		prs, err := s.pulls.ListByIDs(ctx, userID, mentionPullIDs, "open")
		if err != nil {
			return nil, err
		}
		for _, p := range prs {
			ws := mentionPullTimes[p.ID]
			appendPull(p, AttentionMention, fmt.Sprintf("/%s/pulls/%d", p.RepoFullName, p.Number), ws)
		}
	}

	mentionIssueTimes, err := s.mention.ListIssueIDsMentioningWithTime(ctx, userID)
	if err != nil {
		return nil, err
	}
	if len(mentionIssueTimes) > 0 {
		mentionIssueIDs := make([]int64, 0, len(mentionIssueTimes))
		for id := range mentionIssueTimes {
			mentionIssueIDs = append(mentionIssueIDs, id)
		}
		is, err := s.issues.ListByIDs(ctx, userID, mentionIssueIDs, "open")
		if err != nil {
			return nil, err
		}
		for _, i := range is {
			ws := mentionIssueTimes[i.ID]
			appendIssue(i, AttentionMention, fmt.Sprintf("/%s/issues/%d", i.RepoFullName, i.Number), ws)
		}
	}

	sortByWaiting(out)
	return out, nil
}

// CountForUser counts the deduplicated attention set, so the badge always
// matches the number of rows ForUser renders.
func (s *AttentionService) CountForUser(ctx context.Context, userID int64) (int, error) {
	items, err := s.ForUser(ctx, userID)
	if err != nil {
		return 0, err
	}
	return len(items), nil
}

// The oldest waiting item is the most overdue, so it goes first.
func sortByWaiting(items []AttentionItem) {
	sort.Slice(items, func(i, j int) bool { return items[i].WaitingSince.Before(items[j].WaitingSince) })
}
