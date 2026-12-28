package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

var ErrCommentNotFound = errors.New("comment not found")

var ErrResolveReply = errors.New("only a conversation can be resolved, not a reply")

var ErrResolveNeedsConversation = errors.New("only a reply can resolve a conversation as it is posted")

var ErrReviewSummaryKept = errors.New("a review summary can be edited but not deleted")

type CommentService struct {
	comments *store.CommentStore
	mentions *store.MentionStore
	issues   *store.IssueStore
	pulls    *store.PullStore
	users    *UserService
	notifs   *NotificationService
	threads  threadAutoSubscriber
	teams    *TeamService

	contributions *ContributionService
}

func NewCommentService(
	comments *store.CommentStore,
	mentions *store.MentionStore,
	issues *store.IssueStore,
	pulls *store.PullStore,
	users *UserService,
	notifs *NotificationService,
) *CommentService {
	return &CommentService{
		comments: comments,
		mentions: mentions,
		issues:   issues,
		pulls:    pulls,
		users:    users,
		notifs:   notifs,
	}
}

func (s *CommentService) WithContributions(c *ContributionService) *CommentService {
	s.contributions = c
	return s
}

func (s *CommentService) WithTeamMentions(teams *TeamService) *CommentService {
	s.teams = teams
	return s
}

func (s *CommentService) WithThreadSubscriptions(t threadAutoSubscriber) *CommentService {
	s.threads = t
	return s
}

func (s *CommentService) CreateForIssue(ctx context.Context, repo model.Repository, issueID int64, issueNumber int, authorID int64, authorName, body string) (*model.Comment, error) {
	if err := s.contributions.CheckComment(ctx, &repo, authorID, model.CommentSubject{Kind: model.OnIssue, ID: issueID}); err != nil {
		return nil, err
	}
	c := &model.Comment{
		RepoID:     repo.ID,
		IssueID:    &issueID,
		AuthorID:   authorID,
		AuthorName: authorName,
		Body:       body,
	}
	if err := s.comments.Create(ctx, c); err != nil {
		return nil, err
	}
	autoSubscribe(ctx, s.threads, authorID, repo.ID, model.ThreadKindIssue, issueNumber, model.ThreadReasonComment)
	s.processMentions(ctx, repo, c, issueNumber, authorID, authorName)
	return c, nil
}

func (s *CommentService) CreateForPull(ctx context.Context, repo model.Repository, pullID int64, pullNumber int, authorID int64, authorName, body string) (*model.Comment, error) {
	return s.createForPull(ctx, repo, pullID, pullNumber, nil, false, authorID, authorName, body)
}

func (s *CommentService) ReplyForPull(ctx context.Context, repo model.Repository, pullID int64, pullNumber int, toID int64, resolve bool, authorID int64, authorName, body string) (*model.Comment, error) {
	first, err := s.PullConversation(ctx, pullID, toID)
	if err != nil {
		return nil, err
	}
	c, err := s.createForPull(ctx, repo, pullID, pullNumber, &first.ID, resolve, authorID, authorName, body)
	if errors.Is(err, store.ErrCommentParentGone) {
		return nil, ErrCommentNotFound
	}
	return c, err
}

func (s *CommentService) createForPull(ctx context.Context, repo model.Repository, pullID int64, pullNumber int, parentID *int64, resolve bool, authorID int64, authorName, body string) (*model.Comment, error) {
	if err := s.contributions.CheckComment(ctx, &repo, authorID, model.CommentSubject{Kind: model.OnPull, ID: pullID}); err != nil {
		return nil, err
	}
	c := &model.Comment{
		RepoID:     repo.ID,
		PullID:     &pullID,
		ParentID:   parentID,
		AuthorID:   authorID,
		AuthorName: authorName,
		Body:       body,
	}
	create := s.comments.Create
	if resolve {
		create = s.comments.CreateResolving
	}
	if err := create(ctx, c); err != nil {
		return nil, err
	}
	autoSubscribe(ctx, s.threads, authorID, repo.ID, model.ThreadKindPull, pullNumber, model.ThreadReasonComment)
	s.processMentions(ctx, repo, c, pullNumber, authorID, authorName)
	return c, nil
}

func (s *CommentService) PullConversation(ctx context.Context, pullID, id int64) (*model.Comment, error) {
	c, err := s.comments.GetConversation(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrCommentNotFound
	}
	if err != nil {
		return nil, err
	}
	if c.PullID == nil || *c.PullID != pullID {
		return nil, ErrCommentNotFound
	}
	return c, nil
}

func (s *CommentService) Resolve(ctx context.Context, id, byID int64, byName string) error {
	return s.comments.Resolve(ctx, id, byID, byName)
}

func (s *CommentService) Unresolve(ctx context.Context, id int64) error {
	return s.comments.Unresolve(ctx, id)
}

func (s *CommentService) GetByID(ctx context.Context, id int64) (*model.Comment, error) {
	return s.comments.GetByID(ctx, id)
}

func (s *CommentService) Update(ctx context.Context, id, callerID int64, body string) (*model.Comment, error) {
	c, err := s.comments.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("comment not found: %w", err)
	}
	if c.AuthorID != callerID {
		return nil, fmt.Errorf("forbidden")
	}
	return s.comments.Update(ctx, id, body)
}

func (s *CommentService) ListByIssue(ctx context.Context, issueID int64) ([]model.Comment, error) {
	return s.comments.ListByIssue(ctx, issueID)
}

func (s *CommentService) ListByPull(ctx context.Context, pullID int64) ([]model.Comment, error) {
	return s.comments.ListByPull(ctx, pullID)
}

func (s *CommentService) Delete(ctx context.Context, id int64) (conversationGone bool, err error) {
	c, err := s.comments.GetByID(ctx, id)
	if err == nil {
		if c.IsReviewSummary() {
			return false, ErrReviewSummaryKept
		}
		conversationGone, err = s.comments.Delete(ctx, id)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrCommentNotFound
	}
	return conversationGone, err
}

func (s *CommentService) ListConversationsByPull(ctx context.Context, pullID int64) ([]model.Comment, error) {
	return s.comments.ListConversationsByPull(ctx, pullID)
}

func (s *CommentService) CountConversations(ctx context.Context, pullID, viewerID int64) (model.ConversationCounts, error) {
	return s.comments.CountConversations(ctx, pullID, viewerID)
}

func (s *CommentService) ListConversation(ctx context.Context, id int64) ([]model.Comment, error) {
	return s.comments.ListConversation(ctx, id)
}

func (s *CommentService) CountByPullIDs(ctx context.Context, pullIDs []int64) (map[int64]int, error) {
	return s.comments.CountByPullIDs(ctx, pullIDs)
}

func (s *CommentService) CountByIssueIDs(ctx context.Context, issueIDs []int64) (map[int64]int, error) {
	return s.comments.CountByIssueIDs(ctx, issueIDs)
}

// Errors are dropped: mentions are best-effort.
func (s *CommentService) processMentions(ctx context.Context, repo model.Repository, c *model.Comment, subjectNumber int, actorID int64, actorName string) {
	usernames, teams := parseMentions(c.Body)
	if len(usernames) == 0 && len(teams) == 0 {
		return
	}
	kind, subjectURL := model.ThreadKindIssue, fmt.Sprintf("/%s/%s/issues/%d", repo.OwnerName, repo.Name, subjectNumber)
	if c.IssueID == nil {
		kind, subjectURL = model.ThreadKindPull, fmt.Sprintf("/%s/%s/pulls/%d/conversation", repo.OwnerName, repo.Name, subjectNumber)
	}
	title := s.subjectTitle(ctx, c)
	seen := map[int64]bool{actorID: true}
	var userIDs []int64
	notify := func(userID int64) {
		if seen[userID] {
			return
		}
		seen[userID] = true
		if !s.notifs.canSeeSubject(ctx, &repo, &model.Notification{UserID: userID, Type: model.NotifMention, RepoID: repo.ID, SubjectKind: kind, SubjectID: int64(subjectNumber)}) {
			return
		}
		s.notifs.NotifyMention(ctx, repo, actorID, actorName, userID, kind, subjectNumber, subjectURL, title)
		userIDs = append(userIDs, userID)
	}
	for _, t := range teams {
		members, err := s.teamMembers(ctx, t, actorID)
		if err != nil {
			// Not a team the author can see: read it as a mention of the user.
			usernames = append(usernames, t.Org)
			continue
		}
		for _, m := range members {
			notify(m.UserID)
		}
	}
	users, err := s.users.GetManyByNamedUsers(ctx, usernames)
	if err != nil {
		slog.Warn("resolve mentions", "comment_id", c.ID, "error", err)
	}
	for _, username := range usernames {
		if u, ok := users[username]; ok {
			notify(u.ID)
		}
	}
	_ = s.mentions.CreateBatch(ctx, c.ID, userIDs)
}

func (s *CommentService) teamMembers(ctx context.Context, t TeamMention, actorID int64) ([]model.TeamMember, error) {
	if s.teams == nil {
		return nil, ErrTeamNotFound
	}
	return s.teams.MentionedMembers(ctx, t, actorID)
}

// A failed lookup leaves the title empty, and the inbox then names the thread by kind and number.
func (s *CommentService) subjectTitle(ctx context.Context, c *model.Comment) string {
	switch {
	case c.IssueID != nil:
		if issue, err := s.issues.GetByID(ctx, *c.IssueID); err == nil && issue != nil {
			return issue.Title
		}
	case c.PullID != nil:
		if pr, err := s.pulls.GetByID(ctx, *c.PullID); err == nil && pr != nil {
			return pr.Title
		}
	}
	return ""
}
